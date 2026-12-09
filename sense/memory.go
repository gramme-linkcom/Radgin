package sense

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ---------------------------------------------------------------- the memory of arrays
//
// For dp = [[0] * (W + 1) for _ in range(N + 1)], make([]int64, n),
// vec![vec![0i64; m]; n], new long[n][m], new int[n, m] or
// new Array(n).fill(0), the hover tells how much memory the variable takes,
// worked out from the sizes written in the code: numbers, and the constants
// the file defines (N = 2 * 10**5 + 5, const N = 200005 ...). A size known
// only when the program runs is shown as written. The sizes are those of
// AtCoder's judge (64-bit Linux): CPython, Go, Rust, the JVM with compressed
// references, .NET and V8.

// MemInfo is what the hover shows for one variable.
type MemInfo struct {
	Title string // "dp = [[0] * (W + 1) for _ in range(N + 1)]", shortened
	Note  string // "メモリ: 約 …（…）", and a warning line or two
}

// Memory estimates the variable whose name is at pos.
func Memory(sp *Spec, src []rune, pos int) (info MemInfo, ok bool) {
	if sp == nil {
		return MemInfo{}, false
	}
	if guard {
		defer func() {
			if recover() != nil {
				info, ok = MemInfo{}, false
			}
		}()
	}
	m := &memScan{sp: sp, t: lex(sp, src, false).toks, java: sp.Name == "Java"}
	i := -1
	for k, x := range m.t {
		if x.pos > pos {
			break
		}
		if x.k == tIdent && pos < x.pos+len([]rune(x.s)) {
			i = k
		}
	}
	if i < 0 {
		return MemInfo{}, false
	}
	name := m.t[i].s
	typ, val, ok := m.def(name, i)
	if !ok {
		return MemInfo{}, false
	}
	v, ok := m.value(val, typ, name, 0)
	if !ok || v.elem == "" {
		return MemInfo{}, false
	}
	title := name
	if n := len(val); n > 0 {
		last := val[n-1]
		title += " = " + strings.Join(strings.Fields(string(src[val[0].pos:min(last.pos+len([]rune(last.s)), len(src))])), " ")
	}
	if r := []rune(title); len(r) > 70 {
		title = string(r[:69]) + "…"
	}
	return MemInfo{Title: title, Note: v.line()}, true
}

type memScan struct {
	sp   *Spec
	t    []tok
	java bool // Java, not C#: the two share a family
}

// mem is how much a value takes: its total (when every size is known), the
// innermost element and the lengths around it, outermost first.
type mem struct {
	bytes float64
	known bool
	elem  string   // "int64 8 B"
	dims  []string // "200005", "(n + 1)"
	note  string
}

func leaf(name string, size float64) mem {
	return mem{bytes: size, known: true, elem: name + " " + fmtBytes(size)}
}

// times is n of v, each in a slot of slot bytes, after head bytes.
func (v mem) times(n count, slot, head float64) mem {
	return mem{bytes: head + n.v*(slot+v.bytes), known: v.known && n.ok, elem: v.elem,
		dims: append([]string{n.text}, v.dims...), note: v.note}
}

// shared is n slots all holding the one v.
func (v mem) shared(n count, slot, head float64, note string) mem {
	r := mem{bytes: head + n.v*slot + v.bytes, known: v.known && n.ok, elem: v.elem,
		dims: append([]string{n.text + "（同じもの）"}, v.dims...), note: note}
	return r
}

func (v mem) line() string {
	how := v.elem
	for _, d := range v.dims {
		how += " × " + d
	}
	var s string
	if v.known {
		s = "メモリ: 約 " + fmtBytes(v.bytes) + "（" + how + "）"
		if v.bytes > 1024*1024*1024 {
			s += "\n⚠ AtCoder の上限 1024 MB を超えます"
		}
	} else {
		s = "メモリ: " + how + "（大きさが実行時に決まるので合計は出せません）"
	}
	if v.note != "" {
		s += "\n" + v.note
	}
	return s
}

func fmtBytes(b float64) string {
	switch {
	case b < 1024:
		return fmt.Sprintf("%.0f B", b)
	case b < 1024*1024:
		return fmt.Sprintf("%.1f KB", b/1024)
	case b < 1024*1024*1024:
		return fmt.Sprintf("%.1f MB", b/1024/1024)
	}
	return fmt.Sprintf("%.2f GB", b/1024/1024/1024)
}

// ---------------------------------------------------------------- finding the value

// def finds where name gets its value: the last place before token at, else
// the first after. It returns the type written there and the value.
func (m *memScan) def(name string, at int) (typ, val []tok, ok bool) {
	t := m.t
	found := false
	d := 0 // inside ( or [: an argument, not a definition
	for i := 0; i < len(t); i++ {
		x := t[i]
		switch {
		case x.is("(") || x.is("["):
			d++
		case x.is(")") || x.is("]"):
			d = max(d-1, 0)
		}
		if x.k != tIdent || x.s != name || d > 0 || found && i > at {
			continue
		}
		if i > 0 && t[i-1].is(".") && !(i > 1 && (t[i-2].is("self") || t[i-2].is("this"))) {
			continue
		}
		j := i + 1
		var ty, v []tok
		hit := false
		switch {
		case j < len(t) && (t[j].is("=") || t[j].is(":=")):
			v, hit = t[j+1:m.end(j+1)], true
		case j < len(t) && t[j].is(":") && m.sp.fam != famJS || j < len(t) && t[j].is(":") && i > 0 && (t[i-1].is("let") || t[i-1].is("const") || t[i-1].is("var")):
			k := skipType(t, j+1)
			if k < len(t) && t[k].is("=") {
				ty, v, hit = t[j+1:k], t[k+1:m.end(k+1)], true
			} else if m.sp.fam == famRust && i > 0 && (t[i-1].is("let") || t[i-1].is("mut")) {
				ty, hit = t[j+1:k], true // let v: [i64; N]; — the type tells
			}
		case i > 0 && t[i-1].is("var") && m.sp.fam == famGo: // var a [N]int
			k := skipType(t, j)
			ty, hit = t[j:k], true
			if k < len(t) && t[k].is("=") {
				v = t[k+1 : m.end(k+1)]
			}
		}
		if !hit || len(v) == 0 && len(ty) == 0 {
			continue
		}
		if i <= at || !found {
			typ, val, ok = ty, v, true
			found = true
		}
	}
	return typ, val, ok
}

// end is where the statement starting at k ends.
func (m *memScan) end(k int) int {
	t := m.t
	for k < len(t) && t[k].k == tNL {
		k++
	}
	d := 0
	for ; k < len(t); k++ {
		x := t[k]
		switch {
		case isOpen(x):
			d++
		case isClose(x):
			if d == 0 {
				return k
			}
			d--
		case d > 0:
		case x.is(";") || x.is(","):
			return k
		case x.k == tNL:
			// a line ending in an operator, or followed by .method(), goes on
			p := t[k-1]
			next := k + 1
			for next < len(t) && t[next].k == tNL {
				next++
			}
			if m.sp.fam == famPy || !(p.k == tPunct && !isClose(p)) && !(next < len(t) && (t[next].is(".") || t[next].is("?."))) {
				return k
			}
		}
	}
	return k
}

// ---------------------------------------------------------------- the values

// value estimates val (with the written type typ) for the variable name.
func (m *memScan) value(val, typ []tok, name string, depth int) (mem, bool) {
	if depth > 6 {
		return mem{}, false
	}
	val = trimParens(val)
	switch m.sp.fam {
	case famPy:
		return m.py(val, name, depth)
	case famGo:
		if len(val) == 0 {
			return m.goType(typ, depth)
		}
		return m.goVal(val, name, depth)
	case famRust:
		return m.rust(val, typ, depth)
	case famC:
		return m.jvm(val, name, depth)
	case famJS:
		return m.js(val, name, depth)
	}
	return mem{}, false
}

func trimParens(v []tok) []tok {
	for len(v) >= 2 && v[0].is("(") && match(v, 0) == len(v)-1 {
		v = v[1 : len(v)-1]
	}
	return v
}

// split cuts t at its top-level sep tokens.
func split(t []tok, sep string) [][]tok {
	var out [][]tok
	d, s := 0, 0
	for i, x := range t {
		switch {
		case isOpen(x):
			d++
		case isClose(x):
			d--
		case d == 0 && x.is(sep):
			out = append(out, t[s:i])
			s = i + 1
		}
	}
	if s < len(t) {
		out = append(out, t[s:])
	}
	return out
}

// call reads "name(args)" or "a.b.name(args)" filling all of t: the dotted
// name and the arguments.
func call(t []tok) (string, [][]tok, bool) {
	i := 0
	var name []string
	for i < len(t) && (t[i].k == tIdent || t[i].k == tKw) {
		name = append(name, t[i].s)
		i++
		if i < len(t) && (t[i].is(".") || t[i].is("::")) {
			i++
			continue
		}
		break
	}
	if len(name) == 0 || i >= len(t) || !t[i].is("(") || match(t, i) != len(t)-1 {
		return "", nil, false
	}
	return strings.Join(name, "."), split(t[i+1:len(t)-1], ","), true
}

func hasKw(t []tok, s string) int {
	d := 0
	for i, x := range t {
		switch {
		case isOpen(x):
			d++
		case isClose(x):
			d--
		case d == 0 && (x.k == tKw || x.k == tIdent) && x.s == s:
			return i
		}
	}
	return -1
}

// ---- Python

func (m *memScan) py(v []tok, name string, depth int) (mem, bool) {
	ref := mem{known: true, elem: "参照 8 B"} // a slot pointing at a shared object
	if len(v) == 0 {
		return mem{}, false
	}
	if v[0].is("[") {
		e := match(v, 0)
		inner := v[1:e]
		rest := v[e+1:]
		if f := hasKw(inner, "for"); f >= 0 { // [E for _ in range(n) ...]
			el, ok := m.pyElem(inner[:f], depth)
			if !ok {
				return mem{}, false
			}
			counts, ok := m.pyLoops(inner[f:])
			if !ok {
				return mem{}, false
			}
			r := el
			n := counts[len(counts)-1]
			for _, c := range counts[:len(counts)-1] {
				n = count{v: n.v * c.v, ok: n.ok && c.ok, text: c.text + " × " + n.text}
			}
			r = r.times(n, 8, 56)
			return r, len(rest) == 0
		}
		if len(rest) >= 2 && rest[0].is("*") { // [x] * n
			parts := split(inner, ",")
			n := m.count(rest[1:], depth)
			if len(parts) != 1 {
				return mem{}, false
			}
			if el, ok := m.py(trimParens(parts[0]), "", depth+1); ok && el.elem != "" {
				return el.shared(n, 8, 56, "⚠ 全部の行が同じリストです（[[…] for _ in range(…)] で作りましょう）"), true
			}
			return ref.times(n, 8, 56), true
		}
		if len(inner) == 0 && len(rest) == 0 {
			return mem{bytes: 56, known: true, elem: "空のリスト 56 B"}, true
		}
		return mem{}, false
	}
	if k := len(v) - 1; v[k].is("]") && len(v) > 2 { // n * [x]
		o := 0
		for o < len(v) && !(v[o].is("[") && match(v, o) == k) {
			o++
		}
		if o >= 2 && v[o-1].is("*") {
			return m.py(append(append(append([]tok{}, v[o:]...), v[o-1]), v[:o-1]...), name, depth)
		}
	}
	if s := v[0]; s.k == tStr && len(v) >= 3 && v[1].is("*") { // "." * n
		return leaf("文字", 1).times(m.count(v[2:], depth), 0, 49), true
	}
	f, args, ok := call(v)
	if !ok {
		// array('q', [0]) * n
		if k := hasPunctTop(v, "*"); k > 0 {
			if f, args, ok := call(v[:k]); ok && strings.HasSuffix(f, "array") && len(args) >= 1 {
				if sz := typecode(args[0]); sz > 0 {
					return leaf(strings.Trim(render(args[0]), "'\""), sz).times(m.count(v[k+1:], depth), 0, 64), true
				}
			}
		}
		return mem{}, false
	}
	short := f[strings.LastIndex(f, ".")+1:]
	np := strings.HasPrefix(f, "np.") || strings.HasPrefix(f, "numpy.")
	switch {
	case f == "bytearray" || f == "bytes":
		if len(args) == 1 {
			return leaf("バイト", 1).times(m.count(args[0], depth), 0, 57), true
		}
	case f == "list" && len(args) == 1:
		if g, a, ok := call(args[0]); ok && g == "range" {
			n, ok := m.rangeLen(a, depth)
			if ok {
				return leaf("int", 28).times(n, 8, 56), true
			}
		}
	case strings.HasSuffix(f, "array") && !np && len(args) == 2: // array('q', [0] * n)
		if sz := typecode(args[0]); sz > 0 {
			if el, ok := m.py(trimParens(args[1]), "", depth+1); ok && len(el.dims) == 1 {
				return leaf(strings.Trim(render(args[0]), "'\""), sz).times(m.count(firstDimToks(args[1]), depth), 0, 64), true
			}
		}
	case np && (short == "zeros" || short == "ones" || short == "empty" || short == "full" || short == "arange"):
		if len(args) == 0 {
			return mem{}, false
		}
		dtype, size := "float64", 8.0
		if short == "arange" {
			dtype = "int64"
		}
		for _, a := range args[1:] {
			if len(a) >= 2 && a[0].s == "dtype" && a[1].is("=") {
				dtype, size = npType(render(a[2:]))
			}
		}
		if size == 0 {
			return mem{}, false
		}
		r := leaf(dtype, size)
		shape := trimParens(args[0])
		dims := [][]tok{shape}
		if len(args[0]) > 0 && (args[0][0].is("(") || args[0][0].is("[")) {
			dims = split(args[0][1:len(args[0])-1], ",")
		}
		if short == "arange" {
			n, ok := m.rangeLen(args, depth)
			if !ok {
				return mem{}, false
			}
			return r.times(n, 0, 112), true
		}
		for i := len(dims) - 1; i >= 0; i-- {
			head := 0.0
			if i == 0 {
				head = 112
			}
			r = r.times(m.count(dims[i], depth), 0, head)
		}
		return r, true
	}
	return mem{}, false
}

// firstDimToks: of "[0] * n", the n.
func firstDimToks(v []tok) []tok {
	v = trimParens(v)
	if k := hasPunctTop(v, "*"); k > 0 {
		return v[k+1:]
	}
	return nil
}

func hasPunctTop(t []tok, s string) int {
	d := 0
	for i, x := range t {
		switch {
		case isOpen(x):
			d++
		case isClose(x):
			d--
		case d == 0 && x.is(s):
			return i
		}
	}
	return -1
}

// pyElem is one element of a comprehension.
func (m *memScan) pyElem(e []tok, depth int) (mem, bool) {
	e = trimParens(e)
	if len(e) == 0 {
		return mem{}, false
	}
	if len(e) == 1 || len(e) == 2 && e[0].is("-") {
		x := e[len(e)-1]
		switch {
		case x.k == tNum || x.k == tStr || x.is("True") || x.is("False") || x.is("None"):
			return mem{known: true, elem: "参照 8 B"}, true // a constant: shared
		case x.k == tIdent:
			return leaf("int", 28), true // the loop's number, most likely
		}
	}
	return m.py(e, "", depth+1)
}

// pyLoops reads "for _ in range(n) for _ in range(m)" into its lengths.
func (m *memScan) pyLoops(t []tok) ([]count, bool) {
	var out []count
	for i := 0; i < len(t); {
		if !t[i].is("for") {
			return out, len(out) > 0 // an "if": the length is unknown, keep the rest
		}
		in := i
		for in < len(t) && !t[in].is("in") {
			in++
		}
		k := in + 1
		end := k
		for end < len(t) && !t[end].is("for") && !t[end].is("if") {
			end++
		}
		g, a, ok := call(t[k:end])
		if !ok || g != "range" {
			return nil, false
		}
		n, ok := m.rangeLen(a, 0)
		if !ok {
			return nil, false
		}
		out = append(out, n)
		i = end
		if i < len(t) && t[i].is("if") {
			return nil, false
		}
	}
	return out, len(out) > 0
}

// rangeLen is the length of range(a), range(a, b) or range(a, b, s).
func (m *memScan) rangeLen(a [][]tok, depth int) (count, bool) {
	switch len(a) {
	case 1:
		return m.count(a[0], depth), true
	case 2, 3:
		lo, hi := m.count(a[0], depth), m.count(a[1], depth)
		n := count{v: hi.v - lo.v, ok: lo.ok && hi.ok, text: "(" + hi.text + " - " + lo.text + ")"}
		if len(a) == 3 {
			s := m.count(a[2], depth)
			if s.ok && s.v > 0 {
				n.v = math.Ceil(n.v / s.v)
			}
			n.ok = n.ok && s.ok
			n.text += " / " + s.text
		}
		if n.ok {
			n.text = fmtNum(n.v)
		}
		return n, true
	}
	return count{}, false
}

func typecode(t []tok) float64 {
	switch strings.Trim(render(t), "'\"") {
	case "b", "B":
		return 1
	case "h", "H", "u":
		return 2
	case "i", "I", "f":
		return 4
	case "l", "L", "q", "Q", "d":
		return 8
	}
	return 0
}

func npType(s string) (string, float64) {
	s = strings.Trim(strings.TrimPrefix(strings.TrimPrefix(s, "np."), "numpy."), "'\"")
	switch s {
	case "int", "int64", "int_", "uint64", "float", "float64", "double", "longlong":
		if s == "int" {
			s = "int64"
		} else if s == "float" {
			s = "float64"
		}
		return s, 8
	case "int32", "uint32", "float32", "intc":
		return s, 4
	case "int16", "uint16", "float16":
		return s, 2
	case "int8", "uint8", "bool", "bool_":
		return s, 1
	case "complex128":
		return s, 16
	}
	return s, 0
}

// ---- Go

var goSizes = map[string]float64{"int": 8, "uint": 8, "int64": 8, "uint64": 8, "uintptr": 8, "float64": 8,
	"complex64": 8, "int32": 4, "uint32": 4, "rune": 4, "float32": 4, "int16": 2, "uint16": 2,
	"int8": 1, "uint8": 1, "byte": 1, "bool": 1, "string": 16, "complex128": 16}

func (m *memScan) goType(t []tok, depth int) (mem, bool) {
	switch {
	case len(t) == 1 && goSizes[t[0].s] > 0:
		return leaf(t[0].s, goSizes[t[0].s]), true
	case len(t) >= 2 && t[0].is("[") && t[1].is("]"):
		return leaf("スライス", 24), true
	case len(t) >= 1 && (t[0].is("map") || t[0].is("chan") || t[0].is("*") || t[0].is("func")):
		return leaf("参照", 8), true
	case len(t) >= 3 && t[0].is("["):
		e := match(t, 0)
		in, ok := m.goType(t[e+1:], depth)
		if !ok {
			return mem{}, false
		}
		return in.times(m.count(t[1:e], depth), 0, 0), true
	}
	return mem{}, false
}

func (m *memScan) goVal(v []tok, name string, depth int) (mem, bool) {
	if f, args, ok := call(v); ok && f == "make" && len(args) >= 2 {
		ty := args[0]
		if len(ty) < 3 || !ty[0].is("[") || !ty[1].is("]") {
			return mem{}, false
		}
		n := m.count(args[len(args)-1], depth) // the capacity, when given
		el := ty[2:]
		if len(el) >= 2 && el[0].is("[") && el[1].is("]") {
			// a slice of slices: the rows are made later, dp[i] = make(...)
			if row, ok := m.rows(name, depth); ok {
				return row.times(n, 24, 24), true
			}
		}
		e, ok := m.goType(el, depth)
		if !ok {
			return mem{}, false
		}
		return e.times(n, 0, 24), true
	}
	if len(v) > 2 && v[0].is("[") { // [N]int{} and the like
		k := len(v) - 1
		if v[k].is("}") {
			o := k
			for o > 0 && !(v[o].is("{") && match(v, o) == k) {
				o--
			}
			return m.goType(v[:o], depth)
		}
	}
	return mem{}, false
}

// rows estimates the rows given to name[i] later in the file.
func (m *memScan) rows(name string, depth int) (mem, bool) {
	t := m.t
	for i := 0; i+1 < len(t); i++ {
		if t[i].k != tIdent || t[i].s != name || !t[i+1].is("[") || i > 0 && t[i-1].is(".") {
			continue
		}
		e := match(t, i+1)
		if e+1 < len(t) && (t[e+1].is("=") || t[e+1].is(":=")) {
			v := t[e+2 : m.end(e+2)]
			if r, ok := m.value(v, nil, "", depth+1); ok && r.elem != "" {
				return r, true
			}
		}
	}
	return mem{}, false
}

// ---- Rust

var rustSizes = map[string]float64{"i8": 1, "u8": 1, "bool": 1, "i16": 2, "u16": 2, "i32": 4, "u32": 4,
	"f32": 4, "char": 4, "i64": 8, "u64": 8, "f64": 8, "isize": 8, "usize": 8, "i128": 16, "u128": 16, "String": 24}

func (m *memScan) rust(v, typ []tok, depth int) (mem, bool) {
	elemT := "" // the innermost type written in the annotation
	for _, x := range typ {
		if rustSizes[x.s] > 0 {
			elemT = x.s
		}
	}
	if len(v) == 0 { // let a: [i64; N];
		return m.rustArrayType(typ, depth)
	}
	var lit func(x []tok) (mem, bool)
	lit = func(x []tok) (mem, bool) {
		x = trimParens(x)
		if len(x) >= 3 && x[0].s == "vec" && x[1].is("!") && x[2].is("[") {
			parts := split(x[3:match(x, 2)], ";")
			if len(parts) == 0 {
				return mem{bytes: 24, known: true, elem: "空の Vec 24 B"}, true
			}
			if len(parts) != 2 {
				return mem{}, false
			}
			in, ok := lit(parts[0])
			if !ok {
				return mem{}, false
			}
			return in.times(m.count(parts[1], depth), 0, 24), true
		}
		if len(x) >= 1 && x[0].is("[") && match(x, 0) == len(x)-1 {
			parts := split(x[1:len(x)-1], ";")
			if len(parts) == 2 {
				in, ok := lit(parts[0])
				if !ok {
					return mem{}, false
				}
				return in.times(m.count(parts[1], depth), 0, 0), true
			}
		}
		if f, args, ok := call(x); ok && (f == "Vec.with_capacity" || f == "Vec.new") {
			if elemT == "" {
				return mem{}, false
			}
			if len(args) == 1 {
				return leaf(elemT, rustSizes[elemT]).times(m.count(args[0], depth), 0, 24), true
			}
			return mem{bytes: 24, known: true, elem: "空の Vec 24 B"}, true
		}
		return m.rustScalar(x, elemT)
	}
	return lit(v)
}

// rustScalar is the type of one element: a literal's suffix, the
// annotation, or i32 for a bare integer as Rust takes it.
func (m *memScan) rustScalar(x []tok, elemT string) (mem, bool) {
	if len(x) == 2 && x[0].is("-") {
		x = x[1:]
	}
	if len(x) == 1 && x[0].is("(") {
		return mem{}, false
	}
	if len(x) > 2 && x[0].is("(") { // a tuple
		parts := split(x[1:match(x, 0)], ",")
		sum, big := 0.0, 1.0
		var names []string
		for _, p := range parts {
			e, ok := m.rustScalar(p, "")
			if !ok {
				return mem{}, false
			}
			sum += e.bytes
			big = max(big, e.bytes)
			names = append(names, strings.Fields(e.elem)[0])
		}
		sum = math.Ceil(sum/big) * big
		return leaf("("+strings.Join(names, ", ")+")", sum), true
	}
	if elemT != "" && (len(x) != 1 || x[0].k == tNum) {
		if s := numSuffix(x); s == "" {
			return leaf(elemT, rustSizes[elemT]), true
		}
	}
	if len(x) == 1 {
		switch t := x[0]; {
		case t.k == tNum:
			if s := numSuffix(x); s != "" {
				return leaf(s, rustSizes[s]), true
			}
			if strings.ContainsAny(t.s, ".eE") && !strings.HasPrefix(t.s, "0x") {
				return leaf("f64", 8), true
			}
			return leaf("i32", 4), true
		case t.is("true") || t.is("false"):
			return leaf("bool", 1), true
		case t.k == tStr && strings.HasPrefix(t.s, "'"):
			return leaf("char", 4), true
		case t.k == tIdent: // a constant: its written type
			if ty, _, ok := m.def(t.s, len(m.t)); ok {
				for _, y := range ty {
					if rustSizes[y.s] > 0 {
						return leaf(y.s, rustSizes[y.s]), true
					}
				}
			}
		}
	}
	if len(x) >= 3 && rustSizes[x[0].s] > 0 && x[1].is("::") { // i64::MAX
		return leaf(x[0].s, rustSizes[x[0].s]), true
	}
	if len(x) >= 3 && x[len(x)-2].is("as") && rustSizes[x[len(x)-1].s] > 0 {
		s := x[len(x)-1].s
		return leaf(s, rustSizes[s]), true
	}
	return mem{}, false
}

func numSuffix(x []tok) string {
	if len(x) != 1 || x[0].k != tNum {
		return ""
	}
	s := strings.ReplaceAll(x[0].s, "_", "")
	for k := range rustSizes {
		if strings.HasSuffix(s, k) && len(s) > len(k) && k != "String" && k != "bool" && k != "char" {
			if pre := s[:len(s)-len(k)]; pre != "" && (pre[len(pre)-1] >= '0' && pre[len(pre)-1] <= '9' || pre[len(pre)-1] == '.') {
				return k
			}
		}
	}
	return ""
}

func (m *memScan) rustArrayType(t []tok, depth int) (mem, bool) {
	t = trimParens(t)
	if len(t) == 1 && rustSizes[t[0].s] > 0 {
		return leaf(t[0].s, rustSizes[t[0].s]), true
	}
	if len(t) > 2 && t[0].is("[") && match(t, 0) == len(t)-1 {
		parts := split(t[1:len(t)-1], ";")
		if len(parts) == 2 {
			in, ok := m.rustArrayType(parts[0], depth)
			if !ok {
				return mem{}, false
			}
			return in.times(m.count(parts[1], depth), 0, 0), true
		}
	}
	return mem{}, false
}

// ---- Java and C#

var javaSizes = map[string]float64{"boolean": 1, "byte": 1, "char": 2, "short": 2, "int": 4, "float": 4, "long": 8, "double": 8}

var csSizes = map[string]float64{"bool": 1, "byte": 1, "sbyte": 1, "char": 2, "short": 2, "ushort": 2, "int": 4,
	"uint": 4, "float": 4, "long": 8, "ulong": 8, "double": 8, "decimal": 16}

func (m *memScan) jvm(v []tok, name string, depth int) (mem, bool) {
	if len(v) < 4 || !v[0].is("new") {
		return mem{}, false
	}
	ty := v[1].s
	ref := 4.0 // the JVM's compressed references
	head := 16.0
	if !m.java {
		ref, head = 8, 24 // .NET
	}
	sizes := csSizes
	if m.java {
		sizes = javaSizes
	}
	el := leaf("参照", ref)
	if s := sizes[ty]; s > 0 {
		el = leaf(ty, s)
	}
	// the brackets: [n][m][] (Java, C# jagged) or [n, m] (C#)
	var dims [][]tok
	empty := 0
	for i := 2; i < len(v) && v[i].is("["); {
		e := match(v, i)
		in := v[i+1 : e]
		switch {
		case len(in) == 0:
			empty++
		case empty > 0:
			return mem{}, false
		default:
			ps := split(in, ",")
			if len(ps) > 1 { // C#'s rectangular array: one block
				r := el
				for k := len(ps) - 1; k >= 0; k-- {
					h := 0.0
					if k == 0 {
						h = 32
					}
					r = r.times(m.count(ps[k], depth), 0, h)
				}
				return r, e == len(v)-1
			}
			dims = append(dims, in)
		}
		i = e + 1
	}
	if len(dims) == 0 {
		return mem{}, false
	}
	r := el
	if empty > 0 {
		r = leaf("参照", ref)
		if row, ok := m.rows(name, depth); ok && empty == 1 {
			r = row
			r = r.times(m.count(dims[len(dims)-1], depth), ref, head)
			dims = dims[:len(dims)-1]
			for k := len(dims) - 1; k >= 0; k-- {
				r = r.times(m.count(dims[k], depth), ref, head)
			}
			return r, true
		}
	}
	for k := len(dims) - 1; k >= 0; k-- {
		slot := ref
		if k == len(dims)-1 {
			slot = 0
		}
		r = r.times(m.count(dims[k], depth), slot, head)
	}
	return r, true
}

// ---- JavaScript and TypeScript

var typedArrays = map[string]float64{"Int8Array": 1, "Uint8Array": 1, "Uint8ClampedArray": 1, "Int16Array": 2,
	"Uint16Array": 2, "Int32Array": 4, "Uint32Array": 4, "Float32Array": 4, "Float64Array": 8,
	"BigInt64Array": 8, "BigUint64Array": 8}

func (m *memScan) js(v []tok, name string, depth int) (mem, bool) {
	if len(v) > 0 && v[0].is("new") {
		v = v[1:]
	}
	// the chain: Array(n).fill(x).map(() => e) ...
	var links [][]tok
	s := 0
	for i := 0; i < len(v); i++ {
		switch {
		case isOpen(v[i]):
			i = match(v, i)
		case v[i].is("."):
			links = append(links, v[s:i])
			s = i + 1
		}
	}
	links = append(links, v[s:])
	if len(links) >= 2 && links[0][0].s == "Array" && len(links[0]) == 1 { // Array.from({length: n}, () => e)
		links = append([][]tok{append(append(links[0][:1:1], tok{k: tPunct, s: "."}), links[1]...)}, links[2:]...)
	}
	f, args, ok := call(links[0])
	if !ok {
		return mem{}, false
	}
	if sz := typedArrays[f]; sz > 0 && len(args) == 1 {
		return leaf(f, sz).times(m.count(args[0], depth), 0, 64), len(links) == 1
	}
	var n count
	var fill []tok // what .fill() puts, nil when the slots stay empty
	switch {
	case (f == "Array") && len(args) == 1:
		n = m.count(args[0], depth)
	case f == "Array.from" && len(args) >= 1:
		a := trimParens(args[0])
		if len(a) < 2 || !a[0].is("{") {
			if g, ga, ok := call(a); ok && g == "Array" && len(ga) == 1 {
				n = m.count(ga[0], depth)
				break
			}
			return mem{}, false
		}
		for _, p := range split(a[1:len(a)-1], ",") {
			if len(p) >= 3 && p[0].s == "length" && p[1].is(":") {
				n = m.count(p[2:], depth)
			}
		}
		if n.text == "" {
			return mem{}, false
		}
		if len(args) == 2 {
			return m.jsMap(args[1], n, depth)
		}
		return leaf("要素", 8).times(n, 0, 16), true
	default:
		return mem{}, false
	}
	r := leaf("要素", 8).times(n, 0, 16)
	for _, l := range links[1:] {
		g, ga, ok := call(l)
		switch {
		case !ok:
			return mem{}, false
		case g == "fill":
			fill = []tok{}
			if len(ga) == 1 {
				fill = ga[0]
			}
			if el, ok := m.js(trimParens(fill), "", depth+1); ok && len(fill) > 0 {
				r = el.shared(n, 8, 16, "⚠ 全部の行が同じ配列です（Array.from({length: n}, () => …) で作りましょう）")
			}
		case g == "map" && len(ga) == 1:
			return m.jsMap(ga[0], n, depth)
		}
	}
	if fill == nil && name != "" {
		if row, ok := m.rows(name, depth); ok {
			return row.times(n, 8, 16), true
		}
	}
	return r, true
}

// jsMap: n of what the arrow function f gives.
func (m *memScan) jsMap(f []tok, n count, depth int) (mem, bool) {
	k := hasPunctTop(f, "=>")
	if k < 0 {
		return mem{}, false
	}
	body := trimParens(f[k+1:])
	el, ok := m.js(body, "", depth+1)
	if !ok {
		el = leaf("要素", 0)
		el.elem = "要素 8 B"
	}
	return el.times(n, 8, 16), true
}

// ---------------------------------------------------------------- sizes

// count is a length: its value when it can be worked out, and how it is
// written.
type count struct {
	v    float64
	ok   bool
	text string
}

func (m *memScan) count(t []tok, depth int) count {
	t = trimParens(t)
	if v, ok := m.eval(t, depth); ok && v >= 0 && v < 1e15 {
		return count{v: math.Floor(v), ok: true, text: fmtNum(math.Floor(v))}
	}
	s := render(t)
	if len(t) > 1 {
		s = "(" + s + ")"
	}
	return count{text: s}
}

func fmtNum(n float64) string {
	if n != math.Trunc(n) || n >= 1e15 {
		return fmt.Sprintf("%g", n)
	}
	return strconv.FormatInt(int64(n), 10)
}

// eval works out a constant expression: numbers, the file's constants, +
// - * / // % ** << >> and a few calls (int, pow, min, max, Math.pow).
func (m *memScan) eval(t []tok, depth int) (float64, bool) {
	if depth > 8 || len(t) == 0 {
		return 0, false
	}
	p := &memEval{m: m, t: t, depth: depth}
	v, ok := p.expr(0)
	return v, ok && p.i == len(t)
}

type memEval struct {
	m     *memScan
	t     []tok
	i     int
	depth int
}

var memPrec = map[string]int{"|": 1, "^": 2, "&": 3, "<<": 4, ">>": 4, "+": 5, "-": 5, "*": 6, "/": 6, "//": 6, "%": 6}

func (p *memEval) expr(min int) (float64, bool) {
	a, ok := p.unary()
	if !ok {
		return 0, false
	}
	for p.i < len(p.t) {
		op := p.t[p.i]
		pr, isOp := memPrec[op.s]
		if op.k != tPunct || !isOp || pr <= min {
			break
		}
		p.i++
		b, ok := p.expr(pr)
		if !ok {
			return 0, false
		}
		switch op.s {
		case "+":
			a += b
		case "-":
			a -= b
		case "*":
			a *= b
		case "/":
			if b == 0 {
				return 0, false
			}
			if p.m.sp.fam == famPy || a != math.Trunc(a) || b != math.Trunc(b) {
				a /= b
			} else {
				a = math.Trunc(a / b)
			}
		case "//":
			if b == 0 {
				return 0, false
			}
			a = math.Floor(a / b)
		case "%":
			if b == 0 {
				return 0, false
			}
			a = math.Mod(a, b)
		case "<<":
			a *= math.Pow(2, b)
		case ">>":
			a = math.Floor(a / math.Pow(2, b))
		case "|":
			a = float64(int64(a) | int64(b))
		case "&":
			a = float64(int64(a) & int64(b))
		case "^":
			a = float64(int64(a) ^ int64(b))
		}
	}
	return a, true
}

func (p *memEval) unary() (float64, bool) {
	if p.i < len(p.t) && (p.t[p.i].is("-") || p.t[p.i].is("+")) {
		neg := p.t[p.i].is("-")
		p.i++
		v, ok := p.unary()
		if neg {
			v = -v
		}
		return v, ok
	}
	v, ok := p.postfix()
	if !ok {
		return 0, false
	}
	if p.i < len(p.t) && p.t[p.i].is("**") { // right to left, above unary minus
		p.i++
		e, ok := p.unary()
		if !ok {
			return 0, false
		}
		v = math.Pow(v, e)
	}
	return v, true
}

func (p *memEval) postfix() (float64, bool) {
	v, ok := p.primary()
	for ok && p.i < len(p.t) {
		switch {
		case p.t[p.i].is("as") && p.i+1 < len(p.t): // Rust's 1e5 as usize
			p.i += 2
		case p.t[p.i].is(".") && p.i+3 < len(p.t) && p.t[p.i+1].s == "pow" && p.t[p.i+2].is("("):
			e := match(p.t, p.i+2)
			x, ok2 := p.m.eval(p.t[p.i+3:e], p.depth+1)
			if !ok2 {
				return 0, false
			}
			v, p.i = math.Pow(v, x), e+1
		default:
			return v, true
		}
	}
	return v, ok
}

func (p *memEval) primary() (float64, bool) {
	if p.i >= len(p.t) {
		return 0, false
	}
	x := p.t[p.i]
	switch {
	case x.is("("):
		e := match(p.t, p.i)
		in := p.t[p.i+1 : e]
		p.i = e + 1
		if len(in) == 1 && (in[0].k == tKw || in[0].k == tIdent) && (javaSizes[in[0].s] > 0 || csSizes[in[0].s] > 0) && p.i < len(p.t) {
			return p.unary() // a cast: (int) 1e5
		}
		return p.m.eval(in, p.depth+1)
	case x.k == tNum:
		p.i++
		return parseNum(x.s)
	case x.k == tIdent || x.k == tKw:
		// a call: int(1e5), pow(10, 5), min(a, b), Math.pow(10, 5)
		k := p.i
		for k+2 < len(p.t) && (p.t[k+1].is(".") || p.t[k+1].is("::")) && p.t[k+2].k == tIdent {
			k += 2
		}
		if k+1 < len(p.t) && p.t[k+1].is("(") {
			e := match(p.t, k+1)
			f, args, ok := call(p.t[p.i : e+1])
			p.i = e + 1
			if !ok {
				return 0, false
			}
			var vs []float64
			for _, a := range args {
				v, ok := p.m.eval(a, p.depth+1)
				if !ok {
					return 0, false
				}
				vs = append(vs, v)
			}
			switch f = f[strings.LastIndex(f, ".")+1:]; {
			case (f == "int" || f == "Int" || f == "int64" || f == "long" || f == "usize" || f == "i64" || f == "float" || f == "Number") && len(vs) == 1:
				return math.Trunc(vs[0]), true
			case f == "pow" && len(vs) == 2:
				return math.Pow(vs[0], vs[1]), true
			case f == "max" && len(vs) > 0:
				r := vs[0]
				for _, v := range vs[1:] {
					r = max(r, v)
				}
				return r, true
			case f == "min" && len(vs) > 0:
				r := vs[0]
				for _, v := range vs[1:] {
					r = min(r, v)
				}
				return r, true
			}
			return 0, false
		}
		if k != p.i {
			return 0, false
		}
		p.i++
		if x.k == tKw {
			return 0, false
		}
		// a constant defined in the file
		ty, val, ok := p.m.def(x.s, len(p.m.t))
		_ = ty
		if !ok || len(val) == 0 {
			return 0, false
		}
		return p.m.eval(trimParens(val), p.depth+1)
	}
	return 0, false
}

// parseNum reads 200_005, 2e5, 0x10, 10L, 5usize, 1e9 as f64 ...
func parseNum(s string) (float64, bool) {
	s = strings.ReplaceAll(s, "_", "")
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "0x") || strings.HasPrefix(low, "0b") || strings.HasPrefix(low, "0o") {
		end := len(s)
		for end > 2 && !isHexDigit(s[end-1], low[1]) {
			end--
		}
		v, err := strconv.ParseInt(s[:end], 0, 64)
		return float64(v), err == nil
	}
	end := len(s)
	for end > 0 && !(s[end-1] >= '0' && s[end-1] <= '9' || s[end-1] == '.') {
		end--
	}
	// "1e5f64": the suffix may hide inside; cut at the first letter after the digits
	for i := 0; i < end; i++ {
		c := s[i]
		if c >= '0' && c <= '9' || c == '.' || (c == 'e' || c == 'E') && i > 0 && i+1 < len(s) && (s[i+1] >= '0' && s[i+1] <= '9' || s[i+1] == '-' || s[i+1] == '+') {
			if c == 'e' || c == 'E' {
				i++
			}
			continue
		}
		end = i
		break
	}
	v, err := strconv.ParseFloat(s[:end], 64)
	return v, err == nil
}

func isHexDigit(c byte, base byte) bool {
	switch base {
	case 'b':
		return c == '0' || c == '1'
	case 'o':
		return c >= '0' && c <= '7'
	}
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}
