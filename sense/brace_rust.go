package sense

import (
	"unicode"
)

// ---------------------------------------------------------------- Rust

func (a *an) rustDecl(i int) int {
	t := a.t
	x := t[i]
	sc := a.cur()
	switch {
	case x.is("fn"):
		j := i + 1
		var y *Sym
		if n := a.next(j); n.k == tIdent {
			y = a.define(sc, n.s, KFunc, n.pos)
			j++
		}
		for j < len(t) && !t[j].is("(") && !t[j].is("{") && !t[j].is(";") {
			j++ // generics
		}
		if a.next(j).is("(") {
			k := a.function(y, j)
			if y != nil && a.next(k+1).is("->") {
				y.ret, _ = typeAt(famRust, t, k+2, a.selfName(sc))
				if lbl := typeLabel(y.ret); lbl != "" {
					y.Detail += " -> " + lbl
				}
			}
			return k
		}
		return j - 1
	case x.is("let") || x.is("for"):
		j := i + 1
		d, k := 0, j
	scan:
		for ; k < len(t); k++ {
			switch y := t[k]; {
			case isOpen(y):
				d++
			case isClose(y):
				if d == 0 {
					break scan
				}
				d--
			case d == 0 && (y.is("=") || y.is(":") || y.is(";") || y.is("in") || y.is("else")):
				break scan
			}
		}
		a.rustPattern(t[j:k], sc)
		a.rustLetType(t[j:k], k, sc)
		return k - 1
	case x.is("impl"):
		if k := a.rustImpl(i); k >= 0 {
			return k
		}
	case x.is("struct") || x.is("enum") || x.is("trait") || x.is("type") || x.is("mod") ||
		x.k == tIdent && x.s == "union" && a.next(i+1).k == tIdent:
		if n := a.next(i + 1); n.k == tIdent {
			y := a.define(sc, n.s, KType, n.pos)
			if x.is("struct") || x.is("enum") || x.is("trait") {
				if b := a.rustBody(i + 2); b >= 0 { // its fields, variants or methods
					cs := a.newScope(sc, scClass, t[b].pos)
					cs.class().name, cs.class().form, y.scope = n.s, x.s, cs
					a.pending, a.pendAt = cs, a.depth
					return b - 1
				}
			}
			return i + 1
		}
	case sc.kind == scClass && (sc.classForm() == "struct" || sc.classForm() == "enum") && x.k == tIdent && a.rustItemStart(i):
		if k := a.rustMember(i, sc); k >= 0 {
			return k
		}
	case x.is("const") || x.is("static"):
		j := i + 1
		if a.next(j).is("mut") {
			j++
		}
		if n := a.next(j); n.k == tIdent {
			a.define(sc, n.s, KConst, n.pos)
			return j
		}
	case x.is("use"):
		j := i + 1
		var last tok
		def := func() {
			if last.s != "" {
				a.define(sc, last.s, KModule, last.pos)
			}
			last = tok{}
		}
		for ; j < len(t) && !t[j].is(";"); j++ {
			switch y := t[j]; {
			case y.k == tIdent:
				last = y
			case y.is("as") && a.next(j+1).k == tIdent:
				last = t[j+1]
				j++
			case y.is(",") || y.is("}"):
				def()
			case y.is("{"):
				last = tok{}
			}
		}
		def()
		return j
	}
	return -1
}

func (a *an) rustPattern(t []tok, sc *Scope) {
	for i, x := range t {
		if x.k != tIdent {
			continue
		}
		switch {
		case i > 0 && (t[i-1].is("::") || t[i-1].is(".")):
		case i+1 < len(t) && (t[i+1].is("(") || t[i+1].is("{") || t[i+1].is("::")):
			a.use(x, sc)
		case x.s == "_":
		case unicode.IsUpper([]rune(x.s)[0]):
			a.use(x, sc) // None, a constant or an enum's variant
		default:
			if y := a.define(sc, x.s, KVar, x.pos); y.Pos != x.pos { // let x again: a new variable that shadows
				ny := &Sym{Name: x.s, Kind: KVar, Pos: x.pos}
				sc.syms[x.s] = ny
				sc.order = append(sc.order, ny)
			}
		}
	}
}

// closure: |a, b| starts a closure at i when an expression can start there.
func (a *an) closure(i int) int {
	t := a.t
	if i > 0 {
		p := t[i-1]
		if !(p.k == tNL || p.k == tPunct && (p.s == "(" || p.s == "," || p.s == "=" || p.s == "{" || p.s == ";" || p.s == "=>") || p.is("move") || p.is("return")) {
			return -1
		}
	}
	k := i + 1
	for k < len(t) && !t[k].is("|") && t[k].k != tNL {
		k++
	}
	if !a.next(k).is("|") {
		return -1
	}
	a.params(t[i+1:k], a.cur(), a.cur())
	if items := splitAngle(t[i+1 : k]); len(items) == 1 && len(items[0]) == 1 && items[0][0].k == tIdent {
		a.typeLambda(a.cur().syms[items[0][0].s], i, a.cur())
	}
	return k
}
