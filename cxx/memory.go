package cxx

import (
	"fmt"
	"math"
	"radgin/i18n"
	"regexp"
	"strconv"
	"strings"
)

// ---------------------------------------------------------------- memory estimate
//
// For "int dp[5000][5000];" or "vector<vector<ll>> g(n, vector<ll>(m))"
// the hover shows how much memory the variable takes, worked out from the
// declared sizes (literals like 2e5 + 5, constants and #defines).

// memoryOf estimates the bytes d takes, with a short explanation.
func (u *unit) memoryOf(d *decl) (float64, string, bool) {
	if d == nil || d.fn {
		return 0, "", false
	}
	k := -1
	for i, t := range u.toks {
		if t.pos == d.pos {
			k = i
			break
		}
	}
	if k < 0 || k+1 >= len(u.toks) {
		return 0, "", false
	}
	ts := u.toks
	switch ts[k+1].s {
	case "[": // C array
		base := d.typ
		for base != nil && base.Name == "__arr" {
			base = base.arg(0)
		}
		sz, _, ok := u.sizeOf(base, 0)
		if !ok {
			return 0, "", false
		}
		total, parts := sz, []string{typeStr(base) + " " + fmtBytes(sz)}
		for j := k + 1; j < len(ts) && ts[j].s == "["; {
			e := skipBalanced(ts, j)
			n, ok := u.eval(ts[j+1:e-1], 0)
			if !ok {
				return 0, "", false
			}
			total *= n
			parts = append(parts, fmtNum(n))
			j = e
		}
		return total, strings.Join(parts, " × "), true
	case "(", "{":
		t := u.norm(d.typ)
		if t == nil {
			return 0, "", false
		}
		e := skipBalanced(ts, k+1)
		return u.ctorBytes(t, ts[k+2:e-1], 0)
	}
	// a plain variable: only interesting for fixed-size types (array<>, bitset<>)
	t := u.norm(d.typ)
	if t == nil || t.Name != "array" && t.Name != "bitset" {
		return 0, "", false
	}
	sz, _, ok := u.sizeOf(t, 0)
	return sz, typeStr(t), ok
}

// ctorBytes estimates vector<T> x(n, init) and similar.
func (u *unit) ctorBytes(t *Type, args []tok, depth int) (float64, string, bool) {
	if depth > 4 {
		return 0, "", false
	}
	switch t.Name {
	case "vector", "deque", "valarray":
	case "string":
		parts := splitToks(args)
		if len(parts) == 0 {
			return 32, "string", true
		}
		n, ok := u.eval(parts[0], 0)
		if !ok {
			return 0, "", false
		}
		return 32 + n, "char × " + fmtNum(n), true
	default:
		sz, _, ok := u.sizeOf(t, 0)
		return sz, typeStr(t), ok
	}
	parts := splitToks(args)
	if len(parts) == 0 {
		return 24, i18n.Tf("空の %s", t.Name), true
	}
	n, ok := u.eval(parts[0], 0)
	if !ok {
		return 0, "", false
	}
	elem := u.norm(t.arg(0))
	if elem == nil {
		return 0, "", false
	}
	if elem.Name == "bool" && t.Name == "vector" { // vector<bool> packs bits
		return 24 + math.Ceil(n/64)*8, "bool 1 bit × " + fmtNum(n), true
	}
	inner, innerHow := 0.0, ""
	if len(parts) >= 2 && (elem.Name == "vector" || elem.Name == "string" || elem.Name == "deque") {
		// vector<int>(m, 0): find the parenthesised arguments
		p := parts[1]
		for j := 0; j < len(p); j++ {
			if p[j].s == "(" || p[j].s == "{" {
				e := skipBalanced(p, j)
				inner, innerHow, ok = u.ctorBytes(elem, p[j+1:max(j+1, e-1)], depth+1)
				if !ok {
					return 0, "", false
				}
				break
			}
		}
	}
	if inner == 0 {
		sz, _, ok := u.sizeOf(elem, 0)
		if !ok {
			return 0, "", false
		}
		inner, innerHow = sz, typeStr(elem)+" "+fmtBytes(sz)
	} else {
		innerHow = "(" + innerHow + ")"
	}
	return 24 + n*inner, innerHow + " × " + fmtNum(n), true
}

// sizeOf is sizeof(t) for the MinGW x86-64 ABI (long is 4 bytes there),
// and its alignment.
func (u *unit) sizeOf(t *Type, depth int) (float64, float64, bool) {
	t = u.norm(t)
	if t == nil || depth > 6 {
		return 0, 0, false
	}
	if t.Ptr > 0 {
		return 8, 8, true
	}
	switch t.Name {
	case "bool", "char", "signed char", "unsigned char", "int8_t", "uint8_t", "char8_t":
		return 1, 1, true
	case "short", "unsigned short", "short int", "int16_t", "uint16_t", "char16_t":
		return 2, 2, true
	case "int", "unsigned", "unsigned int", "signed", "float", "long", "unsigned long", "long int", "int32_t", "uint32_t", "char32_t", "wchar_t":
		return 4, 4, true
	case "long long", "unsigned long long", "long long int", "double", "size_t", "int64_t", "uint64_t", "ptrdiff_t":
		return 8, 8, true
	case "long double", "__int128", "unsigned __int128", "__int128_t", "__uint128_t":
		return 16, 16, true
	case "string":
		return 32, 8, true
	case "vector", "deque", "set", "map", "multiset", "multimap", "priority_queue", "queue", "stack":
		return 24, 8, true // header only; the elements live on the heap
	case "complex":
		s, a, ok := u.sizeOf(t.arg(0), depth+1)
		return 2 * s, a, ok
	case "array":
		s, a, ok := u.sizeOf(t.arg(0), depth+1)
		if !ok || len(t.Args) < 2 {
			return 0, 0, false
		}
		n, ok := u.evalName(t.Args[1].Name, 0)
		return s * n, a, ok
	case "bitset":
		if len(t.Args) < 1 {
			return 0, 0, false
		}
		n, ok := u.evalName(t.Args[0].Name, 0)
		return math.Max(1, math.Ceil(n/64)) * 8, 8, ok
	case "pair", "tuple":
		return u.layout(t.Args, depth)
	}
	if sd := u.structs[t.Name]; sd != nil {
		var fs []*Type
		for _, m := range sd.members {
			if !m.fn {
				fs = append(fs, m.typ)
			}
		}
		return u.layout(fs, depth)
	}
	return 0, 0, false
}

// layout lays fields out one after another with C alignment rules.
func (u *unit) layout(fields []*Type, depth int) (float64, float64, bool) {
	off, align := 0.0, 1.0
	for _, f := range fields {
		s, a, ok := u.sizeOf(f, depth+1)
		if !ok {
			return 0, 0, false
		}
		off = math.Ceil(off/a)*a + s
		align = math.Max(align, a)
	}
	return math.Max(1, math.Ceil(off/align)*align), align, true
}

// ---------------------------------------------------------------- constant expressions

var defineRe = regexp.MustCompile(`(?m)^[ \t]*#[ \t]*define[ \t]+(\w+)[ \t]+([^\n/]+)`)

// eval computes a constant integer expression such as 2e5 + 5, N + 1 or 1 << 20.
func (u *unit) eval(ts []tok, depth int) (float64, bool) {
	if depth > 8 || len(ts) == 0 {
		return 0, false
	}
	p := &evaluator{u: u, ts: ts, depth: depth}
	v, ok := p.shift()
	return v, ok && p.i == len(ts)
}

type evaluator struct {
	u     *unit
	ts    []tok
	i     int
	depth int
}

func (p *evaluator) peek(s string) bool { return p.i < len(p.ts) && p.ts[p.i].s == s }

func (p *evaluator) shift() (float64, bool) {
	v, ok := p.add()
	for ok && p.i+1 < len(p.ts) && p.ts[p.i].s == "<" && p.ts[p.i+1].s == "<" {
		p.i += 2
		var r float64
		r, ok = p.add()
		v *= math.Pow(2, r)
	}
	return v, ok
}

func (p *evaluator) add() (float64, bool) {
	v, ok := p.mul()
	for ok && (p.peek("+") || p.peek("-")) {
		op := p.ts[p.i].s
		p.i++
		var r float64
		r, ok = p.mul()
		if op == "+" {
			v += r
		} else {
			v -= r
		}
	}
	return v, ok
}

func (p *evaluator) mul() (float64, bool) {
	v, ok := p.unary()
	for ok && (p.peek("*") || p.peek("/") || p.peek("%")) {
		op := p.ts[p.i].s
		p.i++
		var r float64
		r, ok = p.unary()
		switch {
		case op == "*":
			v *= r
		case r == 0:
			return 0, false
		case op == "/":
			v = math.Trunc(v / r)
		default:
			v = math.Mod(v, r)
		}
	}
	return v, ok
}

func (p *evaluator) unary() (float64, bool) {
	if p.peek("-") {
		p.i++
		v, ok := p.unary()
		return -v, ok
	}
	if p.peek("(") {
		p.i++
		v, ok := p.shift()
		if !ok || !p.peek(")") {
			return 0, false
		}
		p.i++
		return v, true
	}
	if p.i >= len(p.ts) {
		return 0, false
	}
	t := p.ts[p.i]
	p.i++
	switch t.kind {
	case 'n':
		return parseNumber(t.s)
	case 'i':
		return p.u.evalName(t.s, p.depth+1)
	}
	return 0, false
}

func parseNumber(s string) (float64, bool) {
	s = strings.ReplaceAll(s, "'", "")
	s = strings.TrimRight(s, "uUlLfF")
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		v, err := strconv.ParseInt(s[2:], 16, 64)
		return float64(v), err == nil
	}
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil
}

// evalName is the value of a constant: a number, "const int N = ...",
// "constexpr ll M = ..." or "#define N ...".
func (u *unit) evalName(name string, depth int) (float64, bool) {
	if v, ok := parseNumber(name); ok {
		return v, true
	}
	if depth > 8 {
		return 0, false
	}
	for i := 0; i+2 < len(u.toks); i++ {
		t := u.toks[i]
		if t.s != name || t.kind != 'i' || (u.toks[i+1].s != "=" && u.toks[i+1].s != "{" && u.toks[i+1].s != "(") {
			continue
		}
		if i > 0 && (u.toks[i-1].s == "." || u.toks[i-1].s == "->") {
			continue
		}
		start := i + 2
		end := exprEnd(u.toks, start)
		if u.toks[i+1].s != "=" {
			end = skipBalanced(u.toks, i+1) - 1
		}
		if end > start {
			return u.eval(u.toks[start:end], depth+1)
		}
	}
	for _, m := range defineRe.FindAllStringSubmatch(string(u.src), -1) {
		if m[1] == name {
			return u.eval(lex([]rune(strings.TrimSpace(m[2])), -1), depth+1)
		}
	}
	return 0, false
}

// ---------------------------------------------------------------- formatting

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

func fmtNum(n float64) string {
	if n >= 1e15 || n != math.Trunc(n) {
		return fmt.Sprintf("%g", n)
	}
	return strconv.FormatInt(int64(n), 10)
}

// memoryNote is the hover line for d, or "".
func (u *unit) memoryNote(d *decl) string {
	b, how, ok := u.memoryOf(d)
	if !ok || b <= 0 {
		return ""
	}
	s := i18n.Tf("メモリ: 約 %s（%s）", fmtBytes(b), how)
	if b > 1024*1024*1024 {
		s += i18n.T("\n⚠ AtCoder の上限 1024 MB を超えます")
	}
	return s
}

// MemoryNote is the memory line of the hover for the variable at src[pos],
// or "": for adding to a language server's hover.
func MemoryNote(src []rune, pos int) string {
	h, ok := HoverAt(src, pos)
	if !ok || h.Kind != "変数" {
		return ""
	}
	memPrefix := strings.SplitN(i18n.T("メモリ: 約 %s（%s）"), "%s", 2)[0]
	var out []string
	for _, l := range strings.Split(h.Doc, "\n") {
		if strings.HasPrefix(l, memPrefix) || strings.HasPrefix(l, "⚠") {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}
