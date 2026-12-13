package sense

import (
	"math"
	"radgin/i18n"
	"strings"
)

// ---- Python

func (m *memScan) py(v []tok, name string, depth int) (mem, bool) {
	ref := mem{known: true, elem: i18n.T("参照 8 B")} // a slot pointing at a shared object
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
				return el.shared(n, 8, 56, i18n.T("⚠ 全部の行が同じリストです（[[…] for _ in range(…)] で作りましょう）")), true
			}
			return ref.times(n, 8, 56), true
		}
		if len(inner) == 0 && len(rest) == 0 {
			return mem{bytes: 56, known: true, elem: i18n.T("空のリスト 56 B")}, true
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
		return leaf(i18n.T("文字"), 1).times(m.count(v[2:], depth), 0, 49), true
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
			return leaf(i18n.T("バイト"), 1).times(m.count(args[0], depth), 0, 57), true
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
			return mem{known: true, elem: i18n.T("参照 8 B")}, true // a constant: shared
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
