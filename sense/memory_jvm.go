package sense

import "radgin/i18n"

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
	el := leaf(i18n.T("参照"), ref)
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
		r = leaf(i18n.T("参照"), ref)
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
