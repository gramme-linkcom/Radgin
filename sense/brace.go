package sense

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
