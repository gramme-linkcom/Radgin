package sense

import "radgin/i18n"

// ---- Go

var goSizes = map[string]float64{"int": 8, "uint": 8, "int64": 8, "uint64": 8, "uintptr": 8, "float64": 8,
	"complex64": 8, "int32": 4, "uint32": 4, "rune": 4, "float32": 4, "int16": 2, "uint16": 2,
	"int8": 1, "uint8": 1, "byte": 1, "bool": 1, "string": 16, "complex128": 16}

func (m *memScan) goType(t []tok, depth int) (mem, bool) {
	switch {
	case len(t) == 1 && goSizes[t[0].s] > 0:
		return leaf(t[0].s, goSizes[t[0].s]), true
	case len(t) >= 2 && t[0].is("[") && t[1].is("]"):
		return leaf(i18n.T("スライス"), 24), true
	case len(t) >= 1 && (t[0].is("map") || t[0].is("chan") || t[0].is("*") || t[0].is("func")):
		return leaf(i18n.T("参照"), 8), true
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
