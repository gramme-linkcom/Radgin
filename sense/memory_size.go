package sense

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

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
