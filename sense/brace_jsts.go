package sense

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
