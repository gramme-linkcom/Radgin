package main

import (
	"archive/zip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"radgin/i18n"
	"sort"
	"strconv"
	"strings"

	"radgin/core"
)

// ---------------------------------------------------------------- model files: PyTorch (.pt/.pth) and ONNX
//
// Only the structure is read (names, shapes, types), never the weights:
// for .pt the small pickle inside the zip, for .onnx the protobuf over a
// mapped file, skipping the raw tensor bytes.

// ---------------------------------------------------------------- a small pickle machine

type pkGlobal struct{ mod, name string }

type pkCall struct {
	fn   any
	args []any
}

type pkStorage struct {
	dtype string
	numel int64
}

type pkTensor struct {
	dtype string
	shape []int64
}

type pkDict struct {
	keys []any
	vals []any
}

type pkMark struct{}

var errPickle = i18n.Err(i18n.N("pickle を読めません"))

// storageDType: torch.FloatStorage → float32.
func storageDType(g any) string {
	n := ""
	if gl, ok := g.(pkGlobal); ok {
		n = gl.name
	}
	m := map[string]string{"FloatStorage": "float32", "DoubleStorage": "float64", "HalfStorage": "float16", "BFloat16Storage": "bfloat16",
		"LongStorage": "int64", "IntStorage": "int32", "ShortStorage": "int16", "CharStorage": "int8", "ByteStorage": "uint8", "BoolStorage": "bool",
		"ComplexFloatStorage": "complex64", "ComplexDoubleStorage": "complex128"}
	if d, ok := m[n]; ok {
		return d
	}
	return strings.TrimSuffix(n, "Storage")
}

func toInt(v any) (int64, bool) {
	switch x := v.(type) {
	case int64:
		return x, true
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

// unpickle runs the pickle program in b far enough to see the objects.
func unpickle(b []byte) (any, error) {
	var stack []any
	memo := map[int64]any{}
	pos := 0
	need := func(n int) ([]byte, error) {
		if pos+n > len(b) {
			return nil, errPickle
		}
		s := b[pos : pos+n]
		pos += n
		return s, nil
	}
	pop := func() any {
		if len(stack) == 0 {
			return nil
		}
		v := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		return v
	}
	popMark := func() []any {
		for i := len(stack) - 1; i >= 0; i-- {
			if _, ok := stack[i].(pkMark); ok {
				items := append([]any(nil), stack[i+1:]...)
				stack = stack[:i]
				return items
			}
		}
		items := stack
		stack = nil
		return items
	}
	call := func(fn any, args []any) any {
		g, _ := fn.(pkGlobal)
		switch {
		case g.name == "_rebuild_tensor_v2" || g.name == "_rebuild_tensor" || g.name == "_rebuild_parameter" && len(args) > 0:
			if g.name == "_rebuild_parameter" {
				return args[0]
			}
			if len(args) >= 3 {
				t := pkTensor{}
				if st, ok := args[0].(pkStorage); ok {
					t.dtype = st.dtype
				}
				if sz, ok := args[2].([]any); ok {
					for _, d := range sz {
						n, _ := toInt(d)
						t.shape = append(t.shape, n)
					}
				}
				return t
			}
		case g.name == "OrderedDict" || g.name == "dict":
			return &pkDict{}
		}
		return pkCall{fn, args}
	}
	for pos < len(b) {
		op := b[pos]
		pos++
		switch op {
		case 0x80: // PROTO
			pos++
		case 0x95: // FRAME
			pos += 8
		case '.': // STOP
			return pop(), nil
		case '(': // MARK
			stack = append(stack, pkMark{})
		case '}': // EMPTY_DICT
			stack = append(stack, &pkDict{})
		case ']', ')': // EMPTY_LIST, EMPTY_TUPLE
			stack = append(stack, []any{})
		case 'N':
			stack = append(stack, nil)
		case 0x88, 0x89: // NEWTRUE, NEWFALSE
			stack = append(stack, op == 0x88)
		case 'K': // BININT1
			s, err := need(1)
			if err != nil {
				return nil, err
			}
			stack = append(stack, int64(s[0]))
		case 'M': // BININT2
			s, err := need(2)
			if err != nil {
				return nil, err
			}
			stack = append(stack, int64(binary.LittleEndian.Uint16(s)))
		case 'J': // BININT
			s, err := need(4)
			if err != nil {
				return nil, err
			}
			stack = append(stack, int64(int32(binary.LittleEndian.Uint32(s))))
		case 0x8a: // LONG1
			s, err := need(1)
			if err != nil {
				return nil, err
			}
			d, err := need(int(s[0]))
			if err != nil {
				return nil, err
			}
			// little-endian two's complement
			be := make([]byte, len(d))
			for i := range d {
				be[len(d)-1-i] = d[i]
			}
			n := new(big.Int).SetBytes(be)
			if len(d) > 0 && d[len(d)-1]&0x80 != 0 {
				n.Sub(n, new(big.Int).Lsh(big.NewInt(1), uint(8*len(d))))
			}
			stack = append(stack, n.Int64())
		case 'G': // BINFLOAT
			s, err := need(8)
			if err != nil {
				return nil, err
			}
			stack = append(stack, math.Float64frombits(binary.BigEndian.Uint64(s)))
		case 'X', 'B', 0x8d: // BINUNICODE, BINBYTES (4-byte length), BINUNICODE8 (8)
			ln := 4
			if op == 0x8d {
				ln = 8
			}
			s, err := need(ln)
			if err != nil {
				return nil, err
			}
			n := int(binary.LittleEndian.Uint32(s))
			if ln == 8 {
				n = int(binary.LittleEndian.Uint64(s))
			}
			d, err := need(n)
			if err != nil {
				return nil, err
			}
			stack = append(stack, string(d))
		case 0x8c, 'C': // SHORT_BINUNICODE, SHORT_BINBYTES
			s, err := need(1)
			if err != nil {
				return nil, err
			}
			d, err := need(int(s[0]))
			if err != nil {
				return nil, err
			}
			stack = append(stack, string(d))
		case 'q': // BINPUT
			s, err := need(1)
			if err != nil {
				return nil, err
			}
			if len(stack) > 0 {
				memo[int64(s[0])] = stack[len(stack)-1]
			}
		case 'r': // LONG_BINPUT
			s, err := need(4)
			if err != nil {
				return nil, err
			}
			if len(stack) > 0 {
				memo[int64(binary.LittleEndian.Uint32(s))] = stack[len(stack)-1]
			}
		case 0x94: // MEMOIZE
			if len(stack) > 0 {
				memo[int64(len(memo))] = stack[len(stack)-1]
			}
		case 'h': // BINGET
			s, err := need(1)
			if err != nil {
				return nil, err
			}
			stack = append(stack, memo[int64(s[0])])
		case 'j': // LONG_BINGET
			s, err := need(4)
			if err != nil {
				return nil, err
			}
			stack = append(stack, memo[int64(binary.LittleEndian.Uint32(s))])
		case 'c': // GLOBAL "module\nname\n"
			i := strings.IndexByte(string(b[pos:]), '\n')
			if i < 0 {
				return nil, errPickle
			}
			mod := string(b[pos : pos+i])
			pos += i + 1
			j := strings.IndexByte(string(b[pos:]), '\n')
			if j < 0 {
				return nil, errPickle
			}
			name := string(b[pos : pos+j])
			pos += j + 1
			stack = append(stack, pkGlobal{mod, name})
		case 0x93: // STACK_GLOBAL
			name, _ := pop().(string)
			mod, _ := pop().(string)
			stack = append(stack, pkGlobal{mod, name})
		case 't': // TUPLE
			stack = append(stack, popMark())
		case 0x85, 0x86, 0x87: // TUPLE1..3
			n := int(op - 0x84)
			if len(stack) < n {
				return nil, errPickle
			}
			t := append([]any(nil), stack[len(stack)-n:]...)
			stack = append(stack[:len(stack)-n], t)
		case 'R', 0x81: // REDUCE, NEWOBJ
			args, _ := pop().([]any)
			fn := pop()
			stack = append(stack, call(fn, args))
		case 'Q': // BINPERSID
			pid, _ := pop().([]any)
			st := pkStorage{}
			if len(pid) >= 5 {
				st.dtype = storageDType(pid[1])
				st.numel, _ = toInt(pid[4])
			}
			stack = append(stack, st)
		case 'b': // BUILD
			state := pop()
			if len(stack) > 0 {
				if d, ok := state.(*pkDict); ok {
					if c, ok := stack[len(stack)-1].(pkCall); ok {
						// an object: its state (often its attributes) is what we show
						_ = c
						stack[len(stack)-1] = d
					}
				}
			}
		case 's': // SETITEM
			v := pop()
			k := pop()
			if d, ok := stackTop(stack).(*pkDict); ok {
				d.keys, d.vals = append(d.keys, k), append(d.vals, v)
			}
		case 'u': // SETITEMS
			items := popMark()
			if d, ok := stackTop(stack).(*pkDict); ok {
				for i := 0; i+1 < len(items); i += 2 {
					d.keys, d.vals = append(d.keys, items[i]), append(d.vals, items[i+1])
				}
			}
		case 'a': // APPEND
			v := pop()
			if l, ok := stackTop(stack).([]any); ok {
				stack[len(stack)-1] = append(l, v)
			}
		case 'e': // APPENDS
			items := popMark()
			if l, ok := stackTop(stack).([]any); ok {
				stack[len(stack)-1] = append(l, items...)
			}
		case '0': // POP
			pop()
		case '2': // DUP
			stack = append(stack, stackTop(stack))
		default:
			return nil, fmt.Errorf(tr("pickle の命令 0x%02x に未対応です"), op)
		}
	}
	return nil, errPickle
}

func stackTop(s []any) any {
	if len(s) == 0 {
		return nil
	}
	return s[len(s)-1]
}

var dtypeBytes = map[string]int64{"float32": 4, "float64": 8, "float16": 2, "bfloat16": 2, "int64": 8, "int32": 4, "int16": 2, "int8": 1, "uint8": 1, "bool": 1, "complex64": 8, "complex128": 16}

func tensorOf(name, dtype string, shape []int64) stTensor {
	n := int64(1)
	for _, d := range shape {
		n *= d
	}
	return stTensor{name: name, dtype: dtype, shape: shape, params: n, bytes: n * dtypeBytes[dtype]}
}

// collectTensors walks the unpickled object, naming tensors by their path
// ("model.layer1.weight").
func collectTensors(v any, path string, out *[]stTensor, other *[]string) {
	switch x := v.(type) {
	case pkTensor:
		*out = append(*out, tensorOf(path, x.dtype, x.shape))
	case *pkDict:
		for i, k := range x.keys {
			ks := fmt.Sprint(k)
			if s, ok := k.(string); ok {
				ks = s
			}
			p := ks
			if path != "" {
				p = path + "." + ks
			}
			collectTensors(x.vals[i], p, out, other)
		}
	case []any:
		for i, e := range x {
			collectTensors(e, path+"."+strconv.Itoa(i), out, other)
		}
	case int64, float64, string, bool:
		if path != "" && len(*other) < 30 {
			s := fmt.Sprint(x)
			if len(s) > 60 {
				s = s[:60] + "…"
			}
			*other = append(*other, path+" = "+s)
		}
	}
}

// readPT reads a PyTorch checkpoint (the zip form, torch ≥ 1.6).
func readPT(path string) ([]stTensor, []string, error) {
	z, err := zip.OpenReader(path)
	if err != nil {
		return nil, nil, errors.New(tr("PyTorch の zip 形式ではありません（古い torch.save の形式や TorchScript には未対応です）"))
	}
	defer z.Close()
	var pkl *zip.File
	for _, f := range z.File {
		if strings.HasSuffix(f.Name, "/data.pkl") || f.Name == "data.pkl" {
			pkl = f
			break
		}
	}
	if pkl == nil {
		return nil, nil, errors.New(tr("data.pkl が見つかりません"))
	}
	if pkl.UncompressedSize64 > 256<<20 {
		return nil, nil, errors.New(tr("data.pkl が大きすぎます"))
	}
	rc, err := pkl.Open()
	if err != nil {
		return nil, nil, err
	}
	b, err := io.ReadAll(rc)
	rc.Close()
	if err != nil {
		return nil, nil, err
	}
	obj, err := unpickle(b)
	if err != nil {
		return nil, nil, err
	}
	var tens []stTensor
	var other []string
	collectTensors(obj, "", &tens, &other)
	return tens, other, nil
}

// ---------------------------------------------------------------- protobuf (ONNX)

type pbField struct {
	num  int
	wire int
	v    uint64 // varint / fixed
	b    []byte // length-delimited
}

func pbFields(b []byte, f func(pbField) bool) error {
	for len(b) > 0 {
		key, n := binary.Uvarint(b)
		if n <= 0 {
			return errors.New(tr("protobuf を読めません"))
		}
		b = b[n:]
		fl := pbField{num: int(key >> 3), wire: int(key & 7)}
		switch fl.wire {
		case 0:
			v, n := binary.Uvarint(b)
			if n <= 0 {
				return errors.New(tr("protobuf を読めません"))
			}
			fl.v, b = v, b[n:]
		case 1:
			if len(b) < 8 {
				return errors.New(tr("protobuf を読めません"))
			}
			fl.v, b = binary.LittleEndian.Uint64(b), b[8:]
		case 5:
			if len(b) < 4 {
				return errors.New(tr("protobuf を読めません"))
			}
			fl.v, b = uint64(binary.LittleEndian.Uint32(b)), b[4:]
		case 2:
			l, n := binary.Uvarint(b)
			if n <= 0 || uint64(len(b)-n) < l {
				return errors.New(tr("protobuf を読めません"))
			}
			fl.b, b = b[n:n+int(l)], b[n+int(l):]
		default:
			return errors.New(tr("protobuf を読めません"))
		}
		if !f(fl) {
			return nil
		}
	}
	return nil
}

var onnxTypes = map[uint64]string{1: "float32", 2: "uint8", 3: "int8", 4: "uint16", 5: "int16", 6: "int32", 7: "int64", 8: "string", 9: "bool", 10: "float16", 11: "float64", 12: "uint32", 13: "uint64", 14: "complex64", 15: "complex128", 16: "bfloat16"}

// onnxValue reads a ValueInfoProto: "name: float32[N, 3, 224, 224]".
func onnxValue(b []byte) string {
	name, elem := "", ""
	var dims []string
	pbFields(b, func(f pbField) bool {
		switch f.num {
		case 1:
			name = string(f.b)
		case 2: // TypeProto
			pbFields(f.b, func(t pbField) bool {
				if t.num == 1 { // tensor_type
					pbFields(t.b, func(tt pbField) bool {
						switch tt.num {
						case 1:
							elem = onnxTypes[tt.v]
						case 2: // shape
							pbFields(tt.b, func(s pbField) bool {
								if s.num == 1 {
									d := "?"
									pbFields(s.b, func(dd pbField) bool {
										if dd.num == 1 {
											d = strconv.FormatInt(int64(dd.v), 10)
										} else if dd.num == 2 {
											d = string(dd.b)
										}
										return true
									})
									dims = append(dims, d)
								}
								return true
							})
						}
						return true
					})
				}
				return true
			})
		}
		return true
	})
	return name + ": " + elem + "[" + strings.Join(dims, ", ") + "]"
}

// readONNX reads an ONNX model's graph.
func readONNX(path string) ([]stTensor, []string, error) {
	data, err := core.MapFileRO(path)
	if err != nil {
		return nil, nil, err
	}
	defer core.UnmapFile(data)
	var tens []stTensor
	var info, ins, outs []string
	ops := map[string]int{}
	producer, ir := "", uint64(0)
	var opset []string
	nodes := 0
	err = pbFields(data, func(f pbField) bool {
		switch f.num {
		case 1:
			ir = f.v
		case 2:
			producer = string(f.b)
		case 3:
			producer += " " + string(f.b)
		case 8: // OperatorSetIdProto
			dom, ver := "", uint64(0)
			pbFields(f.b, func(o pbField) bool {
				if o.num == 1 {
					dom = string(o.b)
				} else if o.num == 2 {
					ver = o.v
				}
				return true
			})
			if dom == "" {
				dom = "ai.onnx"
			}
			opset = append(opset, dom+" "+strconv.FormatUint(ver, 10))
		case 7: // GraphProto
			pbFields(f.b, func(g pbField) bool {
				switch g.num {
				case 1: // NodeProto
					nodes++
					pbFields(g.b, func(n pbField) bool {
						if n.num == 4 {
							ops[string(n.b)]++
						}
						return true
					})
				case 5: // initializer TensorProto
					var dims []int64
					name, dt := "", ""
					pbFields(g.b, func(t pbField) bool {
						switch t.num {
						case 1:
							if t.wire == 2 { // packed
								b := t.b
								for len(b) > 0 {
									v, n := binary.Uvarint(b)
									if n <= 0 {
										break
									}
									dims, b = append(dims, int64(v)), b[n:]
								}
							} else {
								dims = append(dims, int64(t.v))
							}
						case 2:
							dt = onnxTypes[t.v]
						case 8:
							name = string(t.b)
						}
						return true
					})
					tens = append(tens, tensorOf(name, dt, dims))
				case 11:
					ins = append(ins, onnxValue(g.b))
				case 12:
					outs = append(outs, onnxValue(g.b))
				}
				return true
			})
		}
		return true
	})
	if err != nil {
		return nil, nil, err
	}
	if producer != "" {
		info = append(info, tr("作成: ")+strings.TrimSpace(producer)+fmt.Sprintf("　IR %d　opset %s", ir, strings.Join(opset, ", ")))
	}
	// graph inputs that are weights are not real inputs
	init := map[string]bool{}
	for _, t := range tens {
		init[t.name] = true
	}
	for _, s := range ins {
		if !init[strings.SplitN(s, ":", 2)[0]] {
			info = append(info, tr("入力 ")+s)
		}
	}
	for _, s := range outs {
		info = append(info, tr("出力 ")+s)
	}
	type kv struct {
		k string
		n int
	}
	var list []kv
	for k, n := range ops {
		list = append(list, kv{k, n})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].n > list[j].n || list[i].n == list[j].n && list[i].k < list[j].k })
	var parts []string
	for i, x := range list {
		if i == 12 {
			parts = append(parts, "…")
			break
		}
		parts = append(parts, fmt.Sprintf("%s×%d", x.k, x.n))
	}
	info = append(info, fmt.Sprintf(tr("ノード %d 個: %s"), nodes, strings.Join(parts, " ")))
	return tens, info, nil
}

// modelSummary is the first line: how many tensors, parameters, bytes.
func modelSummary(kind string, tens []stTensor) string {
	var p, b int64
	for _, t := range tens {
		p += t.params
		b += t.bytes
	}
	return fmt.Sprintf(tr("%s　テンソル %d 個　パラメータ %s　%s"), kind, len(tens), humanCount(p), humanBytes(b))
}

// isZip: does the file start like a zip?
func isZip(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var b [4]byte
	n, _ := f.Read(b[:])
	return n == 4 && string(b[:]) == "PK\x03\x04"
}

// readModel fills the tensor list for safetensors, PyTorch and ONNX files.
func (d *dataView) readModel() {
	var tens []stTensor
	var info []string
	var err error
	kind := ""
	switch strings.ToLower(filepath.Ext(d.path)) {
	case ".safetensors":
		d.readST()
		return
	case ".onnx":
		kind = "ONNX"
		tens, info, err = readONNX(d.path)
	default:
		kind = "PyTorch"
		tens, info, err = readPT(d.path)
	}
	if err != nil {
		d.err = err.Error()
		return
	}
	if len(info) > 8 {
		info = append(info[:8], fmt.Sprintf(tr("…ほか %d 行"), len(info)-8))
	}
	d.tens = tens
	d.sum = append([]string{modelSummary(kind, tens)}, info...)
}
