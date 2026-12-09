package main

import (
	"archive/zip"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// a pickle like torch.save({"fc.weight": tensor(2x3), "fc.bias": tensor(2), "epoch": 7})
func fakePickle() []byte {
	var b []byte
	str := func(s string) {
		b = append(b, 'X')
		b = binary.LittleEndian.AppendUint32(b, uint32(len(s)))
		b = append(b, s...)
	}
	glob := func(m, n string) { b = append(b, 'c'); b = append(b, m+"\n"+n+"\n"...) }
	tensor := func(key string, dims ...byte) {
		glob("torch._utils", "_rebuild_tensor_v2")
		b = append(b, '(')
		// the storage: BINPERSID of ('storage', FloatStorage, key, 'cpu', numel)
		b = append(b, '(')
		str("storage")
		glob("torch", "FloatStorage")
		str(key)
		str("cpu")
		b = append(b, 'K', 6, 't', 'Q')
		b = append(b, 'K', 0) // offset
		b = append(b, '(')
		for _, d := range dims {
			b = append(b, 'K', d)
		}
		b = append(b, 't')
		b = append(b, '(', 't') // stride (empty is fine here)
		b = append(b, 0x89)     // requires_grad False
		glob("collections", "OrderedDict")
		b = append(b, ')', 'R')
		b = append(b, 't', 'R')
	}
	b = append(b, 0x80, 2, '}', '(')
	str("fc.weight")
	tensor("0", 2, 3)
	str("fc.bias")
	tensor("1", 2)
	str("epoch")
	b = append(b, 'K', 7)
	b = append(b, 'u', '.')
	return b
}

func TestReadPT(t *testing.T) {
	p := filepath.Join(t.TempDir(), "m.pt")
	f, _ := os.Create(p)
	z := zip.NewWriter(f)
	w, _ := z.Create("archive/data.pkl")
	w.Write(fakePickle())
	z.Close()
	f.Close()
	tens, other, err := readPT(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(tens) != 2 || tens[0].name != "fc.weight" || shapeText(tens[0].shape) != shapeText([]int64{2, 3}) || tens[0].dtype != "float32" || tens[1].params != 2 {
		t.Fatalf("%+v", tens)
	}
	if len(other) != 1 || other[0] != "epoch = 7" {
		t.Fatalf("other: %v", other)
	}
}

func pbVarint(b []byte, num int, v uint64) []byte {
	b = binary.AppendUvarint(b, uint64(num)<<3)
	return binary.AppendUvarint(b, v)
}

func pbBytes(b []byte, num int, s []byte) []byte {
	b = binary.AppendUvarint(b, uint64(num)<<3|2)
	b = binary.AppendUvarint(b, uint64(len(s)))
	return append(b, s...)
}

func TestReadONNX(t *testing.T) {
	var init []byte
	init = pbVarint(init, 1, 64)
	init = pbVarint(init, 1, 3)
	init = pbVarint(init, 2, 1)
	init = pbBytes(init, 8, []byte("conv.w"))
	init = pbBytes(init, 9, make([]byte, 64*3*4))
	var dim []byte
	dim = pbBytes(dim, 2, []byte("N"))
	var shape []byte
	shape = pbBytes(shape, 1, dim)
	var tt []byte
	tt = pbVarint(tt, 1, 1)
	tt = pbBytes(tt, 2, shape)
	var typ []byte
	typ = pbBytes(typ, 1, tt)
	var vi []byte
	vi = pbBytes(vi, 1, []byte("x"))
	vi = pbBytes(vi, 2, typ)
	var node []byte
	node = pbBytes(node, 4, []byte("Conv"))
	var g []byte
	g = pbBytes(g, 1, node)
	g = pbBytes(g, 1, node)
	g = pbBytes(g, 5, init)
	g = pbBytes(g, 11, vi)
	var m []byte
	m = pbVarint(m, 1, 8)
	m = pbBytes(m, 2, []byte("pytorch"))
	m = pbBytes(m, 7, g)
	p := filepath.Join(t.TempDir(), "m.onnx")
	os.WriteFile(p, m, 0o644)
	tens, info, err := readONNX(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(tens) != 1 || tens[0].name != "conv.w" || tens[0].params != 192 {
		t.Fatalf("%+v", tens)
	}
	all := strings.Join(info, "|")
	if !strings.Contains(all, "入力 x: float32[N]") || !strings.Contains(all, "Conv×2") {
		t.Fatalf("info: %s", all)
	}
}
