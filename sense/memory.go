package sense

import (
	"fmt"
	"radgin/i18n"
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
		dims: append([]string{i18n.Tf("%s（同じもの）", n.text)}, v.dims...), note: note}
	return r
}

func (v mem) line() string {
	how := v.elem
	for _, d := range v.dims {
		how += " × " + d
	}
	var s string
	if v.known {
		s = i18n.Tf("メモリ: 約 %s（%s）", fmtBytes(v.bytes), how)
		if v.bytes > 1024*1024*1024 {
			s += i18n.T("\n⚠ AtCoder の上限 1024 MB を超えます")
		}
	} else {
		s = i18n.Tf("メモリ: %s（大きさが実行時に決まるので合計は出せません）", how)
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
