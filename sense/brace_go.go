package sense

import (
	"strings"
)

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
