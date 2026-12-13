package sense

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
