package sense

import (
	"strings"
	"unicode"
)

// ---------------------------------------------------------------- languages with braces

func (a *an) braces() {
	a.stack = []*Scope{a.r.root}
	for i := 0; i < len(a.t); i++ {
		i = a.braceTok(i)
	}
	end := a.r.root.end
	for _, s := range a.r.scopes {
		if s.end < 0 {
			s.end = end
		}
	}
}

func (a *an) cur() *Scope { return a.stack[len(a.stack)-1] }

func (a *an) next(k int) tok {
	if k >= 0 && k < len(a.t) {
		return a.t[k]
	}
	return tok{k: tNL}
}

// braceTok handles the token at i and returns the index of the last token
// it used.
func (a *an) braceTok(i int) int {
	t := a.t
	x := t[i]
	switch x.k {
	case tNL:
		if a.decl >= 0 && a.decl == a.depth && !continues(t, i) {
			a.decl = -1
		}
		return i
	case tStr:
		a.strUses(x, a.cur())
		return i
	case tNum:
		return i
	case tPunct:
		return a.bracePunct(i)
	}
	if n := a.declare(i); n >= 0 {
		return n
	}
	if x.k == tIdent {
		if i > 0 && (t[i-1].is(".") || t[i-1].is("?.") || t[i-1].is("::")) {
			a.attr(x.s)
		} else {
			a.use(x, a.cur())
		}
	}
	if a.decl == a.depth && (x.s == "of" || x.s == "in") {
		a.decl = -1
	}
	return i
}

// continues: the statement goes on past the line break at i.
func continues(t []tok, i int) bool {
	if i > 0 {
		p := t[i-1]
		if p.k == tPunct && p.s != ")" && p.s != "]" && p.s != "}" && p.s != "++" && p.s != "--" {
			return true // an operator or a ',' carries on
		}
	}
	return i+1 < len(t) && (t[i+1].is(",") || t[i+1].is(".") || t[i+1].is("?."))
}

func (a *an) bracePunct(i int) int {
	t := a.t
	x := t[i]
	switch x.s {
	case "{":
		if a.pending != nil && a.pendAt == a.depth {
			a.stack = append(a.stack, a.pending)
			a.pending = nil
		} else {
			a.stack = append(a.stack, a.newScope(a.cur(), scBlock, x.pos))
		}
		a.depth++
	case "}":
		a.depth--
		if len(a.stack) > 1 {
			a.cur().end = x.pos + 1
			a.stack = a.stack[:len(a.stack)-1]
		}
		if a.decl > a.depth {
			a.decl = -1
		}
	case "(":
		if a.sp.fam == famJS || a.sp.fam == famC {
			if k := match(t, i); a.next(k+1).is("=>") || a.sp.fam == famC && a.next(k+1).is("->") {
				return a.arrowParams(i, k, k+1)
			}
		}
		a.depth++
	case "[":
		a.depth++
	case ")", "]":
		a.depth--
		if a.decl > a.depth {
			a.decl = -1
		}
	case ";":
		if a.decl == a.depth {
			a.decl = -1
		}
		if a.pending != nil && a.pendAt == a.depth {
			a.pending.end = x.pos
			a.pending = nil
		}
	case ",":
		if a.decl == a.depth && i+1 < len(t) {
			return a.binding(i+1, a.cur()) - 1
		}
	case "|":
		if a.sp.fam == famRust {
			if n := a.closure(i); n >= 0 {
				return n
			}
		}
	}
	return i
}

func (a *an) declare(i int) int {
	switch a.sp.fam {
	case famJS:
		return a.jsDecl(i)
	case famGo:
		return a.goDecl(i)
	case famRust:
		return a.rustDecl(i)
	case famC:
		return a.cDecl(i)
	}
	return -1
}

// function starts a function whose parameters open at j; its body is the
// next '{'. It returns the index of the closing ')'.
func (a *an) function(y *Sym, j int) int {
	t := a.t
	fs := a.newScope(a.cur(), scFunc, t[j].pos)
	k := match(t, j)
	if y != nil {
		y.scope = fs
		y.Detail = render(t[j : k+1])
	}
	a.params(t[j+1:k], fs, a.cur())
	a.pending, a.pendAt = fs, a.depth
	return k
}

// params defines a parameter list's names in fs; types and defaults use
// names in outer.
func (a *an) params(t []tok, fs, outer *Scope) {
	if a.sp.fam == famJS {
		a.jsParams(t, fs, outer)
		return
	}
	items := splitAngle(t)
	var pend []*Sym // Go: "a, b int" gives a the type of b
	named := false  // Go: either every parameter has a name or none has
	if a.sp.fam == famGo {
		for _, it := range items {
			if len(it) >= 2 && it[0].k == tIdent && !it[1].is(".") {
				named = true
			}
		}
	}
	for _, it := range items {
		if e := itemEnd(it, 0, "="); e < len(it) {
			a.exprUses(it[e+1:], outer)
			it = it[:e]
		}
		if len(it) == 0 {
			continue
		}
		var name tok
		switch c := indexTop(it, ":"); {
		case c > 0: // name: Type (Rust, Kotlin)
			name = lastIdent(it[:c])
			a.exprUses(it[c+1:], outer)
		case a.sp.fam == famGo:
			if named && it[0].k == tIdent {
				name = it[0]
				a.exprUses(it[1:], outer)
			} else {
				a.exprUses(it, outer)
			}
		default: // Type name (Java, C#)
			name = lastIdent(it)
			for _, x := range it {
				if x.k == tIdent && x.pos != name.pos {
					a.use(x, outer)
				}
			}
		}
		if name.s != "" && name.s != "_" {
			y := a.define(fs, name.s, KParam, name.pos)
			switch a.sp.fam {
			case famC:
				for k := range it {
					if it[k].pos == name.pos {
						y.typ = declType(it, k)
					}
				}
			case famGo:
				if named && len(it) == 1 {
					pend = append(pend, y)
				} else if named {
					y.typ = goParamType(it[1:])
					for _, q := range pend {
						q.typ = y.typ
					}
					pend = nil
				}
			case famRust:
				if c := indexTop(it, ":"); c > 0 {
					y.typ, _ = typeAt(famRust, it, c+1, a.selfName(outer))
				} else if name.s == "self" && outer.kind == scClass && outer.className() != "" {
					y.typ = mkTyp(outer.className())
				}
			}
		}
	}
}

// splitAngle splits a parameter list at its commas, counting <> as brackets.
func splitAngle(t []tok) [][]tok {
	var out [][]tok
	d, s := 0, 0
	for i, x := range t {
		switch {
		case isOpen(x) || x.is("<"):
			d++
		case isClose(x) || x.is(">"):
			d--
		case x.is(">>"):
			d -= 2
		case d <= 0 && x.is(","):
			out = append(out, t[s:i])
			s, d = i+1, 0
		}
	}
	return append(out, t[s:])
}

func indexTop(t []tok, s string) int {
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

func lastIdent(t []tok) tok {
	for i := len(t) - 1; i >= 0; i-- {
		if t[i].k == tIdent || t[i].is("self") {
			return t[i]
		}
	}
	return tok{}
}

// ---------------------------------------------------------------- JavaScript / TypeScript

var tsModifier = set("public private protected readonly override")

func (a *an) jsDecl(i int) int {
	t := a.t
	x := t[i]
	sc := a.cur()
	switch {
	case x.is("function"):
		j := i + 1
		if a.next(j).is("*") {
			j++
		}
		var y *Sym
		if n := a.next(j); n.k == tIdent {
			y = a.define(sc, n.s, KFunc, n.pos)
			j++
		}
		if a.next(j).is("<") {
			j = skipType(t, j+1) + 1 // generics
		}
		if a.next(j).is("(") {
			k := a.function(y, j)
			a.tsRet(y, k)
			return k
		}
		return j - 1
	case x.is("class"):
		cs := a.newScope(sc, scClass, x.pos)
		j := i + 1
		if n := a.next(j); n.k == tIdent && !n.is("extends") && !n.is("implements") {
			y := a.define(sc, n.s, KClass, n.pos)
			y.scope = cs
			cs.class().name = n.s
			cs.class().tparams = tparamNames(t, j+1)
			j++
		}
		a.jsBases(cs, j)
		a.pending, a.pendAt = cs, a.depth
		return j - 1
	case x.is("const") || x.is("let") || x.is("var"):
		if a.next(i + 1).is("enum") {
			return i
		}
		a.decl = a.depth
		return a.binding(i+1, sc) - 1
	case x.is("import") && !a.next(i+1).is("(") && !a.next(i+1).is("."):
		return a.jsImport(i)
	case x.is("catch") && a.next(i+1).is("("):
		k := match(t, i+1)
		cs := a.newScope(sc, scBlock, x.pos)
		a.pattern(t[i+2:k], cs, KLoop, false)
		a.pending, a.pendAt = cs, a.depth
		return k
	case x.is("interface") || x.is("enum") ||
		x.k == tIdent && (x.s == "namespace" || x.s == "type" && (a.next(i+2).is("=") || a.next(i+2).is("<"))) && a.next(i+1).k == tIdent:
		if n := a.next(i + 1); n.k == tIdent {
			y := a.define(sc, n.s, KType, n.pos)
			if x.is("interface") && y.scope == nil { // interface Point { x: number }: its body is a class
				cs := a.newScope(sc, scClass, x.pos)
				cs.class().name, cs.class().tparams, y.scope = n.s, tparamNames(t, i+2), cs
				a.jsBases(cs, i+2)
				a.pending, a.pendAt = cs, a.depth
			}
			return i + 1
		}
		return i
	case x.is("this") && a.next(i+1).is(".") && a.next(i+2).k == tIdent && a.next(i+3).is("="):
		if cls := a.r.classOf(sc); cls != nil {
			if y := a.attrDef(cls, t[i+2]); y.val == nil && y.typ == "" {
				a.setVal(y, t[i+4:], sc)
			}
		}
		a.attr(t[i+2].s)
		return i + 2
	case x.k == tIdent && a.next(i+1).is("=>") && !(i > 0 && t[i-1].is(".")):
		return a.arrowParams(i, i, i+1)
	case x.k == tIdent && a.next(i+1).is("(") && !(i > 0 && (t[i-1].is(".") || t[i-1].is("?."))):
		// a method in a class or an object: name(params) {
		k := match(t, i+1)
		if a.next(k+1).is("{") || a.next(k+1).is(":") && sc.kind == scClass {
			kind := KFunc
			if sc.kind == scClass {
				kind = KMethod
			}
			y := a.define(sc, x.s, kind, x.pos)
			k2 := a.function(y, i+1)
			a.tsRet(y, k2)
			return k2
		}
	case sc.kind == scClass && x.k == tIdent && (a.lineStart(i) || i > 0 && (tsModifier[t[i-1].s] || t[i-1].is("}"))) &&
		(a.next(i+1).is(":") || (a.next(i+1).is("?") || a.next(i+1).is("!")) && a.next(i+2).is(":") || a.next(i+1).is("=")):
		// a field of a class: name: Type = value;
		y := a.define(sc, x.s, KField, x.pos)
		j := i + 1
		if a.next(j).is("?") || a.next(j).is("!") {
			j++
		}
		if a.next(j).is(":") {
			k := skipType(t, j+1)
			y.typ, _ = typeAt(famJS, t[:k], j+1, "")
			a.exprUses(t[j+1:k], sc)
			return k - 1
		}
		if y.val == nil {
			a.setVal(y, t[j+1:], sc)
		}
		return i
	}
	return -1
}

// tsRet reads ": Type" after the parameters of the function y that close at
// t[k] (TypeScript).
func (a *an) tsRet(y *Sym, k int) {
	if y == nil || !a.next(k+1).is(":") {
		return
	}
	e := skipType(a.t, k+2)
	y.ret, _ = typeAt(famJS, a.t[:e], k+2, "")
	if lbl := typeLabel(y.ret); lbl != "" {
		y.Detail += ": " + lbl
	}
}

// jsBases reads "extends A<T> implements B" after a class's name.
func (a *an) jsBases(cs *Scope, j int) {
	t := a.t
	for ; j < len(t) && !t[j].is("{") && !t[j].is(";") && t[j].k != tNL; j++ {
		switch {
		case t[j].is("<"):
			j = skipAngle(t, j) - 1
		case t[j].is("extends") || t[j].is("implements"):
			j++
			for j < len(t) {
				typ, k := typeAt(famJS, t, j, "")
				if b := typBase(typ); len(b) > 2 {
					cs.addBase(b[2:])
				}
				j = k
				if j < len(t) && t[j].is("(") {
					j = match(t, j) + 1
				}
				if j < len(t) && t[j].is(",") {
					j++
					continue
				}
				break
			}
			j--
		}
	}
}

// binding defines the name or destructuring pattern at j (after let, const,
// var or a ',') and returns the index after it and its type.
func (a *an) binding(j int, sc *Scope) int {
	t := a.t
	if j >= len(t) {
		return j
	}
	local := sc != a.r.root
	x := t[j]
	var y *Sym
	switch {
	case x.k == tIdent:
		y = a.define(sc, x.s, KVar, x.pos)
		if y.Pos == x.pos {
			y.local = local
		}
		j++
	case x.is("{") || x.is("["):
		k := match(t, j)
		a.pattern(t[j+1:k], sc, KVar, local)
		j = k + 1
	default:
		return j
	}
	if a.next(j).is(":") { // TypeScript
		k := skipType(t, j+1)
		if y != nil {
			y.typ, _ = typeAt(famJS, t[:k], j+1, "")
		}
		a.exprUses(t[j+1:k], sc)
		j = k
	}
	if y != nil && a.next(j).is("=") && y.val == nil && y.typ == "" {
		a.setVal(y, t[j+1:], sc)
	}
	if y != nil && a.next(j).s == "of" && !y.loop && y.typ == "" { // for (const k of nums)
		a.setIter(y, t[j+1:], sc)
	}
	return j
}

// pattern defines the names in a destructuring pattern's inside.
func (a *an) pattern(t []tok, sc *Scope, k SymKind, local bool) {
	for i := 0; i < len(t); i++ {
		x := t[i]
		switch {
		case x.is("=") || x.is(":") && a.sp.fam != famJS:
			e := itemEnd(t, i+1)
			a.exprUses(t[i+1:e], sc)
			i = e - 1
		case x.k == tIdent:
			if i+1 < len(t) && t[i+1].is(":") {
				continue // a key: the name follows it
			}
			y := a.define(sc, x.s, k, x.pos)
			if y.Pos == x.pos {
				y.local = local
			}
		}
	}
}

func (a *an) jsParams(t []tok, fs, outer *Scope) {
	expect := true
	var last *Sym
	for i := 0; i < len(t); i++ {
		x := t[i]
		switch {
		case x.is(","):
			expect = true
		case x.is("...") || x.is("?"):
		case expect && x.k == tIdent && tsModifier[x.s] && i+1 < len(t) && (t[i+1].k == tIdent || t[i+1].is("{") || t[i+1].is("[")):
		case expect && x.k == tIdent:
			last = a.define(fs, x.s, KParam, x.pos)
			expect = false
		case expect && x.is("this"):
			expect = false
		case expect && (x.is("{") || x.is("[")):
			k := match(t, i)
			a.pattern(t[i+1:k], fs, KParam, false)
			i, expect, last = k, false, nil
		case x.is(":"):
			k := skipType(t, i+1)
			if last != nil {
				last.typ, _ = typeAt(famJS, t[:k], i+1, "") // name: Cat
			}
			a.exprUses(t[i+1:k], outer)
			i = k - 1
		case x.is("="):
			k := itemEnd(t, i+1)
			a.exprUses(t[i+1:k], outer)
			i = k - 1
		}
	}
}

// arrowParams: the parameters t[from..to] of an arrow function whose "=>"
// is at arrow. A body in braces gets its own scope; an expression body
// shares the enclosing one.
func (a *an) arrowParams(from, to, arrow int) int {
	t := a.t
	outer := a.cur()
	fs := outer
	if a.next(arrow + 1).is("{") {
		fs = a.newScope(outer, scFunc, t[from].pos)
		a.pending, a.pendAt = fs, a.depth
	}
	if t[from].is("(") {
		a.params(t[from+1:to], fs, outer)
		if items := splitAngle(t[from+1 : to]); len(items) == 1 && len(items[0]) == 1 && items[0][0].k == tIdent {
			a.typeLambda(fs.syms[items[0][0].s], from, outer)
		}
	} else {
		a.typeLambda(a.define(fs, t[from].s, KParam, t[from].pos), from, outer)
	}
	return arrow
}

func (a *an) jsImport(i int) int {
	t := a.t
	sc := a.cur()
	d := 0
	j := i + 1
	for ; j < len(t); j++ {
		x := t[j]
		switch {
		case x.is("{"):
			d++
		case x.is("}"):
			d--
		case x.k == tStr && d == 0:
			return j
		case (x.is(";") || x.k == tNL) && d == 0:
			return j - 1
		case x.k == tIdent:
			if x.s == "from" && d == 0 || x.s == "as" || x.s == "type" && (a.next(j+1).k == tIdent || a.next(j+1).is("{")) {
				continue
			}
			if n := a.next(j + 1); n.k == tIdent && n.s == "as" {
				continue // the exported name; the local one follows "as"
			}
			y := a.define(sc, x.s, KVar, x.pos)
			y.imp = true
		}
	}
	return j
}

// ---------------------------------------------------------------- Go

func (a *an) goDecl(i int) int {
	t := a.t
	x := t[i]
	sc := a.cur()
	switch {
	case x.is("func"):
		j := i + 1
		var fs *Scope
		recv := ""
		if a.next(j).is("(") {
			if k := match(t, j); a.next(k+1).k == tIdent && (a.next(k+2).is("(") || a.next(k+2).is("[")) {
				fs = a.newScope(sc, scFunc, x.pos) // the receiver
				a.params(t[j+1:k], fs, sc)
				recv = a.goRecv(t[j+1 : k])
				j = k + 1
			}
		}
		var y *Sym
		if n := a.next(j); n.k == tIdent {
			if recv != "" { // func (c *Cat) Purr(): a member of Cat, written apart
				y = &Sym{Name: n.s, Kind: KMethod, Pos: n.pos}
				a.apart = append(a.apart, &apartMethods{recv: recv, syms: []*Sym{y}})
			} else {
				kind := KFunc
				if fs != nil {
					kind = KMethod
				}
				y = a.define(sc, n.s, kind, n.pos)
			}
			j++
		}
		if a.next(j).is("[") { // type parameters
			m := match(t, j)
			a.exprUses(t[j+1:m], sc)
			j = m + 1
		}
		if a.next(j).is("(") {
			m := match(t, j)
			if fs == nil {
				fs = a.newScope(sc, scFunc, t[j].pos)
			}
			if y != nil {
				y.scope = fs
				y.Detail = render(t[j : m+1])
				if typ := a.goResult(m + 1); typ != "" {
					y.ret = typ
					y.Detail += " " + typeLabel(typ)
				}
			}
			a.params(t[j+1:m], fs, sc)
			a.pending, a.pendAt = fs, a.depth
			return m
		}
		return j - 1
	case x.is("var") || x.is("const") || x.is("type"):
		k := KVar
		if x.is("const") {
			k = KConst
		} else if x.is("type") {
			k = KType
		}
		if a.next(i + 1).is("(") {
			m := match(t, i+1)
			start := true
			for j := i + 2; j < m; j++ {
				switch {
				case t[j].k == tNL || t[j].is(";"):
					start = true
				case start && t[j].k == tIdent:
					for ; j < m && t[j].k == tIdent; j += 2 {
						a.define(sc, t[j].s, k, t[j].pos)
						if !(j+1 < m && t[j+1].is(",")) {
							break
						}
					}
					start = false
				default:
					start = false
					a.exprUses(t[j:j+1], sc)
				}
			}
			return m
		}
		j := i + 1
		if k == KType && a.next(j).k == tIdent && (a.next(j+1).is("struct") || a.next(j+1).is("interface")) && a.next(j+2).is("{") {
			y := a.define(sc, t[j].s, KType, t[j].pos) // the body is its class
			cs := a.newScope(sc, scClass, t[j+2].pos)
			cs.class().name, y.scope = t[j].s, cs
			a.pending, a.pendAt = cs, a.depth
			return j + 1
		}
		for ; j < len(t) && t[j].k == tIdent; j += 2 {
			y := a.define(sc, t[j].s, k, t[j].pos)
			if !a.next(j + 1).is(",") {
				if k == KVar && j == i+1 {
					a.goVarType(y, j+1, sc)
				}
				return j
			}
		}
		return j - 1
	case x.is("import"):
		end := i + 1
		if a.next(end).is("(") {
			end = match(t, end)
		}
		for m := i + 1; m <= end && m < len(t); m++ {
			if t[m].k != tStr {
				continue
			}
			p := strings.Trim(t[m].s, "\"`")
			name := p[strings.LastIndex(p, "/")+1:]
			if t[m-1].k == tIdent {
				name = t[m-1].s // an alias
			}
			if name != "_" && name != "." && name != "" {
				y := a.define(sc, name, KModule, t[m].pos)
				y.typ = "mod:" + p
			}
		}
		return end
	case sc.kind == scClass && (x.k == tIdent || x.is("*")) && a.lineStart(i):
		return a.goField(i, sc)
	case x.k == tIdent && !(i > 0 && t[i-1].is(".")):
		// a, b := ...
		var names []tok
		j := i
		for j < len(t) && t[j].k == tIdent {
			names = append(names, t[j])
			j++
			if a.next(j).is(",") && a.next(j+1).k == tIdent {
				j++
				continue
			}
			break
		}
		if a.next(j).is(":=") {
			rng := a.next(j + 1).is("range") // for i, v := range xs
			for k, n := range names {
				if n.s != "_" {
					y := a.define(sc, n.s, KVar, n.pos)
					switch {
					case rng && !y.loop:
						a.setIter(y, t[min(j+2, len(t)):], sc)
						y.value = k == 1
					case (len(names) == 1 || k == 0) && y.val == nil:
						a.setVal(y, t[j+1:], sc) // x, err := f(): x is the first thing f gives
					}
				}
			}
			return j
		}
	}
	return -1
}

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

// ---------------------------------------------------------------- Java / C# / Kotlin

func cTypePrev(p tok) bool {
	switch p.k {
	case tIdent:
		return true
	case tKw:
		return cTypeKw[p.s]
	case tPunct:
		return p.s == ">" || p.s == ">>" || p.s == "]" || p.s == "?"
	}
	return false
}

func (a *an) cDecl(i int) int {
	t := a.t
	x := t[i]
	sc := a.cur()
	switch {
	case x.is("class") || x.is("interface") || x.is("enum") || x.is("struct") || x.is("object") ||
		x.k == tIdent && x.s == "record" && a.next(i+1).k == tIdent:
		n := a.next(i + 1)
		if n.k != tIdent {
			return -1 // "enum class": the class follows
		}
		cs := a.newScope(sc, scClass, x.pos)
		cs.class().name = n.s
		y := a.define(sc, n.s, KClass, n.pos)
		y.scope = cs
		a.cBases(cs, i+2)
		cs.class().tparams = tparamNames(t, i+2)
		if x.is("enum") {
			cs.class().form, cs.class().consts = "enum", enumConstEnd(t, i+2)
		}
		if x.s == "record" && a.next(i+2).is("(") { // record Point(int x, int y): its components
			m := match(t, i+2)
			a.recordParts(cs, t[i+3:m])
			a.pending, a.pendAt = cs, a.depth
			return m
		}
		a.pending, a.pendAt = cs, a.depth
		return i + 1
	case sc.kind == scClass && sc.classForm() == "enum" && x.k == tIdent && i < sc.info.consts && i > 0 && (t[i-1].is("{") || t[i-1].is(",") || t[i-1].k == tNL && i > 1 && (t[i-2].is("{") || t[i-2].is(","))):
		// RED, GREEN(1), BLUE { ... }: the constants of an enum
		y := a.define(sc, x.s, KConst, x.pos)
		y.typ = mkTyp(sc.className())
		if n := a.next(i + 1); n.is("(") || n.is("{") {
			return match(t, i+1)
		}
		return i
	case x.k == tIdent && (a.next(i+1).is("->") || a.next(i+1).is("=>")) && i > 0 && lambdaPrev(t[i-1]):
		return a.arrowParams(i, i, i+1) // Java x -> ..., C# x => ...
	case x.is("fun"):
		j := i + 1
		for j < len(t) && !t[j].is("(") && t[j].k != tNL {
			j++
		}
		if a.next(j).is("(") && t[j-1].k == tIdent {
			n := t[j-1]
			kind := KFunc
			if sc.kind == scClass {
				kind = KMethod
			}
			return a.function(a.define(sc, n.s, kind, n.pos), j)
		}
		return j - 1
	case x.is("val") || x.k == tIdent && x.s == "var" && (a.next(i+1).k == tIdent || a.next(i+1).is("(")):
		n := a.next(i + 1)
		if n.k == tIdent {
			y := a.define(sc, n.s, KVar, n.pos)
			switch e := i + 2; {
			case a.next(e).is("=") && y.val == nil:
				a.setVal(y, t[e+1:], sc)
			case a.next(e).is("in") || a.next(e).is(":") && i > 0 && t[i-1].is("("):
				a.setIter(y, t[min(e+1, len(t)):], sc) // for (var k : list), foreach (var k in list)
			case a.next(e).is(":"): // Kotlin: val x: List<Cat>
				y.typ, _ = typeAt(famC, t, e+1, "")
			}
			return i + 1
		}
		if n.is("(") { // val (a, b) = ...
			m := match(t, i+1)
			for _, v := range t[i+2 : m] {
				if v.k == tIdent {
					a.define(sc, v.s, KVar, v.pos)
				}
			}
			return m
		}
	case x.k == tIdent && sc.kind == scClass && sc.className() == x.s && a.next(i+1).is("(") && (i == 0 || !t[i-1].is(".") && !t[i-1].is("new")):
		// a constructor: its parameters are its own, not the class's members
		return a.function(nil, i+1)
	case x.k == tIdent && i > 0 && cTypePrev(t[i-1]) && qualTypeOK(t, i):
		n := a.next(i + 1)
		switch {
		case sc.kind == scClass && (n.is("=>") || n.is("{") && propBody(t, i+2)):
			// public string Name { get; set; } and public int Area => w * h;: a property
			y := a.define(sc, x.s, KField, x.pos)
			y.typ = declType(t, i)
			return i
		case n.is("=") || n.is(";") || n.is(",") || n.is(")") || n.is(":") || n.is("in"):
			y := a.define(sc, x.s, KVar, x.pos)
			if typ := declType(t, i); typ != "" {
				y.typ = typ // the written type: the value (null, a subtype) says less
			} else if n.is("=") && y.val == nil {
				a.setVal(y, t[i+2:], sc)
			} else if (n.is(":") || n.is("in")) && !y.loop {
				a.setIter(y, t[min(i+2, len(t)):], sc) // for (var k : list) / foreach (var k in list)
			}
			return i
		case n.is("("):
			m := match(t, i+1)
			if f := a.next(m + 1); f.is("{") || f.is("throws") || f.is("=>") || f.is(";") || f.k == tNL && a.next(m+2).is("{") {
				kind := KFunc
				if sc.kind == scClass {
					kind = KMethod
				}
				y := a.define(sc, x.s, kind, x.pos)
				k := a.function(y, i+1)
				if r := t[i-1]; (r.k == tIdent || r.k == tKw) && !r.is("new") && !r.is("return") || r.is(">") || r.is("]") {
					y.ret = declType(t, i)
					if lbl := typeLabel(y.ret); lbl != "" {
						y.Detail += " -> " + lbl // what it returns, so "()" is not all there is to read
					} else if r.s == "void" {
						y.Detail += " -> void"
					}
				}
				return k
			}
		}
	}
	return -1
}

// rustLetType: "let v: Vec<i32>" or "let v = Vec::new()" for a single name
// (pat); k is the ':' or '=' after it.
func (a *an) rustLetType(pat []tok, k int, sc *Scope) {
	t := a.t
	if len(pat) > 0 && pat[0].is("mut") {
		pat = pat[1:]
	}
	if len(pat) == 4 && pat[0].k == tIdent && (pat[0].s == "Some" || pat[0].s == "Ok") && pat[1].is("(") && pat[2].k == tIdent && a.next(k).is("=") && sc.syms != nil {
		if y := sc.syms[pat[2].s]; y != nil && y.Pos == pat[2].pos && !y.loop { // if let Some(x) = opt
			a.setIter(y, t[k+1:], sc)
		}
		return
	}
	if len(pat) >= 5 && pat[0].is("(") && a.next(k).is("in") && sc.syms != nil { // for (i, x) in pairs
		n := 0
		for _, p := range pat[1 : len(pat)-1] {
			if p.k != tIdent {
				continue
			}
			n++
			if y := sc.syms[p.s]; y != nil && y.Pos == p.pos && !y.loop && p.s != "_" {
				m := k + 1
				for m < len(t) && (t[m].is("&") || t[m].is("&&") || t[m].is("mut")) {
					m++
				}
				a.setIter(y, t[min(m, len(t)):], sc)
				y.part = int8(n)
			}
		}
		return
	}
	if len(pat) != 1 || pat[0].k != tIdent || sc.syms == nil {
		return
	}
	y := sc.syms[pat[0].s]
	if y == nil || y.Pos != pat[0].pos {
		return
	}
	switch n := a.next(k); {
	case n.is(":"):
		y.typ, _ = typeAt(famRust, t, k+1, a.selfName(sc)) // let v: Vec<Cat> = ...
	case n.is("=") && y.val == nil:
		a.setVal(y, t[k+1:], sc)
	case n.is("in") && !y.loop: // for k in &v
		m := k + 1
		for m < len(t) && (t[m].is("&") || t[m].is("&&") || t[m].is("mut")) {
			m++
		}
		a.setIter(y, t[min(m, len(t)):], sc)
	}
}

// goVarType: "var x T" or "var x = v" for one name; k is after the name.
func (a *an) goVarType(y *Sym, k int, sc *Scope) {
	t := a.t
	if a.next(k).is("=") {
		a.setVal(y, t[k+1:], sc)
		return
	}
	y.typ, _ = typeAt(famGo, t, k, "") // var xs []*Dog, var sb strings.Builder
}
