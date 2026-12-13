package sense

import "radgin/i18n"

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
		return leaf(i18n.T("要素"), 8).times(n, 0, 16), true
	default:
		return mem{}, false
	}
	r := leaf(i18n.T("要素"), 8).times(n, 0, 16)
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
				r = el.shared(n, 8, 16, i18n.T("⚠ 全部の行が同じ配列です（Array.from({length: n}, () => …) で作りましょう）"))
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
		el = leaf(i18n.T("要素"), 0)
		el.elem = i18n.T("要素 8 B")
	}
	return el.times(n, 8, 16), true
}
