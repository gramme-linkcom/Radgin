package sense

import (
	"math"
	"radgin/i18n"
	"strings"
)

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
				return mem{bytes: 24, known: true, elem: i18n.T("空の Vec 24 B")}, true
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
			return mem{bytes: 24, known: true, elem: i18n.T("空の Vec 24 B")}, true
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
