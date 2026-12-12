package sense

import "strings"

// ---------------------------------------------------------------- Python

var (
	pyCompound = set("if elif else while for with try except finally async")
	augOps     = set("+= -= *= /= %= &= |= ^= **= //= >>= <<=")
)

// splitTop splits t at the sep tokens outside brackets.
func splitTop(t []tok, sep string) [][]tok {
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
	return append(out, t[s:])
}

// topColon is the first ':' at or after from outside brackets and lambdas.
func topColon(t []tok, from int) int {
	d, lambdas := 0, 0
	for i := from; i < len(t); i++ {
		x := t[i]
		switch {
		case isOpen(x):
			d++
		case isClose(x):
			d--
		case d != 0:
		case x.is("lambda"):
			lambdas++
		case x.is(":"):
			if lambdas > 0 {
				lambdas--
				continue
			}
			return i
		}
	}
	return len(t)
}

// itemEnd is where the list item starting at i ends: at a ',' (or one of
// stops) outside brackets, or at a bracket closing the list.
func itemEnd(t []tok, i int, stops ...string) int {
	d := 0
	for ; i < len(t); i++ {
		x := t[i]
		switch {
		case isOpen(x):
			d++
		case isClose(x):
			if d == 0 {
				return i
			}
			d--
		case d != 0:
		case x.is(","):
			return i
		default:
			for _, s := range stops {
				if x.is(s) {
					return i
				}
			}
		}
	}
	return i
}

func (a *an) python() {
	type frame struct {
		ind int
		sc  *Scope
	}
	stack := []frame{{-1, a.r.root}}
	t := a.t
	for i := 0; i < len(t); {
		j := i
		for j < len(t) && t[j].k != tNL {
			j++
		}
		line := t[i:j]
		i = j + 1
		if len(line) == 0 {
			continue
		}
		ind := a.col(line[0].pos)
		for len(stack) > 1 && stack[len(stack)-1].ind >= ind {
			stack[len(stack)-1].sc.end = line[0].pos
			stack = stack[:len(stack)-1]
		}
		sc := stack[len(stack)-1].sc
		var opened *Scope
		for _, st := range splitTop(line, ";") {
			// "def f(): a = 1; return a": what follows the header is the body
			if n := a.pyStmt(st, sc); n != nil {
				opened, sc = n, n
			}
		}
		if opened != nil {
			stack = append(stack, frame{ind, opened})
		}
	}
	_, a.r.hasAll = a.r.root.syms["__all__"]
}

func (a *an) pyStmt(t []tok, sc *Scope) *Scope {
	if len(t) == 0 {
		return nil
	}
	i := 0
	if t[0].is("async") && len(t) > 1 {
		i = 1
	}
	x := t[i]
	switch {
	case x.is("def"):
		return a.pyDef(t[i:], sc)
	case x.is("class"):
		return a.pyClass(t[i:], sc)
	case x.is("import"):
		a.pyImport(t[i+1:], sc)
		return nil
	case x.is("from"):
		a.pyFrom(t[i+1:], sc)
		return nil
	case x.is("global") || x.is("nonlocal"):
		if sc.globals == nil {
			sc.globals = map[string]bool{}
		}
		for _, n := range t[i+1:] {
			if n.k != tIdent {
				continue
			}
			sc.globals[n.s] = true
			if x.is("global") {
				a.define(a.r.root, n.s, KVar, n.pos)
			}
			a.use(n, sc)
		}
		return nil
	case x.is("@"):
		if len(t) > i+1 && t[i+1].k == tIdent && (t[i+1].s == "property" || t[i+1].s == "cached_property") {
			a.prop = true // what follows is read like an attribute: q.size
		}
		a.pyExpr(t[i+1:], sc)
		return nil
	case x.k == tIdent && x.s == "type" && len(t) > 2 && t[1].k == tIdent && (t[2].is("=") || t[2].is("[")):
		a.define(sc, t[1].s, KType, t[1].pos)
		a.pyExpr(t[2:], sc)
		return nil
	}
	if a.pyCompound(t) {
		k := topColon(t, 0)
		switch {
		case t[0].k == tIdent && t[0].s == "case":
			a.pyCase(t[1:k], sc)
		case t[0].k == tIdent: // match
			a.pyExpr(t[1:k], sc)
		default:
			a.pyExpr(t[:k], sc)
		}
		if k+1 < len(t) {
			return a.pyStmt(t[k+1:], sc) // "if x: y = 1"
		}
		return nil
	}
	a.pySimple(t, sc)
	return nil
}

// pyCompound: t starts a compound statement (if, for, match ...).
func (a *an) pyCompound(t []tok) bool {
	x := t[0]
	if x.k == tKw && pyCompound[x.s] {
		return topColon(t, 0) < len(t)
	}
	if x.k == tIdent && (x.s == "match" || x.s == "case") && len(t) > 2 {
		n := t[1]
		if n.is("=") || n.is(".") || n.is(":") || n.is(",") || n.is(")") || augOps[n.s] && n.k == tPunct {
			return false
		}
		return topColon(t, 0) < len(t)
	}
	return false
}

// pyCase: the names in a case pattern are bound; the guard after "if" uses.
func (a *an) pyCase(t []tok, sc *Scope) {
	g, d := len(t), 0
	for i, x := range t {
		if isOpen(x) {
			d++
		} else if isClose(x) {
			d--
		} else if d == 0 && x.is("if") {
			g = i
			break
		}
	}
	p := t[:g]
	for i, x := range p {
		if x.k != tIdent {
			continue
		}
		var next tok
		if i+1 < len(p) {
			next = p[i+1]
		}
		switch {
		case i > 0 && p[i-1].is("."):
			a.attr(x.s)
		case next.is("(") || next.is("."):
			a.use(x, sc) // a class or a dotted constant
		case next.is("=") || x.s == "_":
		default:
			a.define(sc, x.s, KLoop, x.pos)
		}
	}
	a.pyExpr(t[g:], sc)
}

func (a *an) pySimple(t []tok, sc *Scope) {
	var eqs []int
	aug := false
	d := 0
loop:
	for i, x := range t {
		switch {
		case isOpen(x):
			d++
		case isClose(x):
			d--
		case d != 0:
		case x.is("lambda"):
			break loop
		case x.is("="):
			eqs = append(eqs, i)
		case x.k == tPunct && augOps[x.s]:
			aug = true
			break loop
		}
	}
	if len(eqs) > 0 {
		value := t[eqs[len(eqs)-1]+1:]
		s := 0
		for _, e := range eqs {
			a.pyTarget(t[s:e], sc, value, len(eqs) == 1)
			s = e + 1
		}
		a.pyExpr(value, sc)
		return
	}
	if !aug && len(t) >= 2 && t[0].k == tIdent && t[1].is(":") { // x: int
		a.pyTarget(t, sc, nil, true)
		return
	}
	a.pyExpr(t, sc)
}

// pyTarget defines the names assigned in seg ("a", "a, b", "x: int"); the
// rest of it (a.b, a[i]) only uses names.
func (a *an) pyTarget(seg []tok, sc *Scope, value []tok, single bool) {
	annot := ""
	if k := topColon(seg, 0); k < len(seg) {
		a.pyExpr(seg[k+1:], sc)
		annot, _ = typeAt(famPy, seg, k+1, "") // x: list[int] = ...
		seg = seg[:k]
	}
	var defs []tok
	for i := 0; i < len(seg); i++ {
		x := seg[i]
		if x.k == tStr {
			a.strUses(x, sc)
			continue
		}
		if x.k != tIdent {
			continue
		}
		if i+1 < len(seg) && (seg[i+1].is(".") || seg[i+1].is("[") || seg[i+1].is("(")) {
			a.use(x, sc)
			// self.name = ...: an attribute of the class
			if seg[i+1].is(".") && i+2 < len(seg) && seg[i+2].k == tIdent && (i+3 == len(seg) || seg[i+3].is(",")) {
				if cls := a.selfClass(x.s, sc); cls != nil {
					y := a.attrDef(cls, seg[i+2])
					if annot != "" && y.typ == "" {
						y.typ = annot // self.m: Dict[str, P] = {}
					} else if single && len(seg) == 3 && y.val == nil && y.typ == "" {
						a.setVal(y, value, sc)
					}
				}
			}
			i = a.trailers(seg, i+1, sc) - 1
			continue
		}
		defs = append(defs, x)
	}
	for _, x := range defs {
		if sc.globals[x.s] {
			a.use(x, sc)
			continue
		}
		k := KVar
		if sc.kind == scClass {
			k = KField
		}
		y := a.define(sc, x.s, k, x.pos)
		if len(defs) == 1 && single && len(seg) == 1 {
			if annot != "" {
				y.typ = annot // what it is written to hold says more than its first value
			} else if y.val == nil && y.typ == "" {
				a.setVal(y, value, sc)
			}
			if sc.kind == scFunc && y.Kind == KVar {
				y.local = true
			}
		}
	}
}

// trailers walks the .name, [index] and (call) after a name.
func (a *an) trailers(t []tok, j int, sc *Scope) int {
	for j < len(t) {
		switch {
		case t[j].is(".") && j+1 < len(t) && (t[j+1].k == tIdent || t[j+1].k == tKw):
			a.attr(t[j+1].s)
			j += 2
		case t[j].is("[") || t[j].is("("):
			k := match(t, j)
			a.pyExpr(t[j:k+1], sc)
			j = k + 1
		default:
			return j
		}
	}
	return j
}

// selfClass: the class whose instance the name is (self in a method).
func (a *an) selfClass(name string, sc *Scope) *Scope {
	if y := a.r.lookup(name, sc); y != nil && y.Kind == KParam && y.cls != nil {
		return y.cls
	}
	return nil
}

func (a *an) attrDef(cls *Scope, x tok) *Sym {
	if cls.attrs == nil {
		cls.attrs = map[string]*Sym{}
	}
	if y := cls.attrs[x.s]; y != nil {
		return y
	}
	y := &Sym{Name: x.s, Kind: KField, Pos: x.pos}
	cls.attrs[x.s] = y
	return y
}

func (a *an) pyExpr(t []tok, sc *Scope) {
	var calls []bool // for each open bracket: the parentheses of a call
	for i := 0; i < len(t); i++ {
		x := t[i]
		switch x.k {
		case tStr:
			a.strUses(x, sc)
		case tPunct:
			if isOpen(x) {
				calls = append(calls, x.s == "(" && (i == 0 || t[i-1].k == tIdent || t[i-1].is(")") || t[i-1].is("]")))
			} else if isClose(x) && len(calls) > 0 {
				calls = calls[:len(calls)-1]
			}
		case tKw:
			switch x.s {
			case "for":
				i = a.pyFor(t, i+1, sc)
			case "lambda":
				i = a.pyLambda(t, i+1, sc)
			case "as":
				if i+1 < len(t) && t[i+1].k == tIdent {
					a.define(sc, t[i+1].s, KLoop, t[i+1].pos)
					i++
				}
			}
		case tIdent:
			switch {
			case i > 0 && t[i-1].is("."):
				a.attr(x.s)
			case i+1 < len(t) && t[i+1].is(":="):
				a.define(sc, x.s, KVar, x.pos)
			case i+1 < len(t) && t[i+1].is("=") && len(calls) > 0 && calls[len(calls)-1]:
				// a keyword argument: the parameter's name
			default:
				a.use(x, sc)
			}
		}
	}
}

// pyFor defines the targets of "for ... in" and returns the index of "in".
func (a *an) pyFor(t []tok, j int, sc *Scope) int {
	d := 0
	var defs []*Sym
	for ; j < len(t); j++ {
		x := t[j]
		switch {
		case isOpen(x):
			d++
		case isClose(x):
			d--
			if d < 0 {
				return j - 1
			}
		case d == 0 && x.is("in"):
			for k, d := range defs { // for k in nums: k is what nums holds
				if !d.loop {
					a.setIter(d, t[j+1:], sc)
					if len(defs) > 1 {
						d.part = int8(k + 1) // for i, x in pairs
					}
				}
			}
			return j
		case x.k == tIdent && !t[j-1].is("."):
			defs = append(defs, a.define(sc, x.s, KLoop, x.pos))
		}
	}
	return j
}

// pyLambda defines a lambda's parameters and returns the index of its ':'.
func (a *an) pyLambda(t []tok, j int, sc *Scope) int {
	expect := true
	for ; j < len(t); j++ {
		x := t[j]
		switch {
		case x.is(":"):
			return j
		case x.is(","):
			expect = true
		case x.is("*") || x.is("**"):
		case x.is("="):
			m := itemEnd(t, j+1, ":")
			a.pyExpr(t[j+1:m], sc)
			j = m - 1
		case expect && x.k == tIdent:
			a.define(sc, x.s, KParam, x.pos)
			expect = false
		}
	}
	return j
}

func (a *an) pyDef(t []tok, sc *Scope) *Scope {
	if len(t) < 2 || t[1].k != tIdent {
		a.pyExpr(t[1:], sc)
		return nil
	}
	k := KFunc
	if sc.kind == scClass {
		k = KMethod
	}
	y := a.define(sc, t[1].s, k, t[1].pos)
	prop := a.prop && sc.kind == scClass
	a.prop = false
	fs := a.newScope(sc, scFunc, t[0].pos)
	y.scope = fs
	p := 2
	if p < len(t) && t[p].is("[") {
		p = match(t, p) + 1
	}
	if p < len(t) && t[p].is("(") {
		q := match(t, p)
		y.Detail = render(t[p : q+1])
		a.pyParams(t[p+1:q], sc, fs)
		p = q + 1
	}
	c := topColon(t, p)
	if p < c {
		if t[p].is("->") && p+1 < c {
			y.Detail += " -> " + render(t[p+1:c])
			y.ret, _ = typeAt(famPy, t[:c], p+1, "")
		}
		a.pyExpr(t[p:c], sc)
	}
	if prop {
		y.Kind, y.typ = KField, y.ret // @property: used like an attribute
	}
	if c+1 < len(t) {
		a.pyStmt(t[c+1:], fs)
	}
	return fs
}

func (a *an) pyParams(t []tok, outer, fs *Scope) {
	method := outer.kind == scClass
	expect, first := true, true
	var last *Sym
	for i := 0; i < len(t); i++ {
		x := t[i]
		switch {
		case x.is(","):
			expect = true
		case x.is("*") || x.is("**") || x.is("/"):
		case expect && x.k == tIdent:
			y := a.define(fs, x.s, KParam, x.pos)
			if first && method && (x.s == "self" || x.s == "cls") {
				y.cls = outer
			}
			first, expect = false, false
			last = y
		case x.is(":"):
			m := itemEnd(t, i+1, "=")
			if last != nil && last.cls == nil {
				last.typ, _ = typeAt(famPy, t[:m], i+1, "") // name: Cat, items: list[int]
			}
			a.pyExpr(t[i+1:m], outer)
			i = m - 1
		case x.is("="):
			m := itemEnd(t, i+1)
			a.pyExpr(t[i+1:m], outer)
			i = m - 1
		}
	}
}

func (a *an) pyClass(t []tok, sc *Scope) *Scope {
	if len(t) < 2 || t[1].k != tIdent {
		return nil
	}
	y := a.define(sc, t[1].s, KClass, t[1].pos)
	cs := a.newScope(sc, scClass, t[0].pos)
	y.scope = cs
	p := 2
	if p < len(t) && t[p].is("[") {
		p = match(t, p) + 1
	}
	if p < len(t) && t[p].is("(") {
		q := match(t, p)
		a.pyExpr(t[p:q+1], sc)
		for _, item := range splitBrackets(t[p+1 : q]) { // class Cat(Animal, Base): what it extends
			if typ, _ := typeAt(famPy, item, 0, ""); len(typBase(typ)) > 2 && indexTop(item, "=") < 0 {
				cs.addBase(typBase(typ)[2:])
			}
		}
		p = q + 1
	}
	cs.class().name = t[1].s
	if c := topColon(t, p); c+1 < len(t) {
		a.pyStmt(t[c+1:], cs)
	}
	return cs
}

func (a *an) pyImport(t []tok, sc *Scope) {
	for _, seg := range splitTop(t, ",") {
		var path []string
		var first, alias tok
		for i := 0; i < len(seg); i++ {
			x := seg[i]
			if x.is("as") && i+1 < len(seg) {
				alias = seg[i+1]
				break
			}
			if x.k == tIdent || x.k == tKw {
				if len(path) == 0 {
					first = x
				}
				path = append(path, x.s)
			}
		}
		if len(path) == 0 {
			continue
		}
		var y *Sym
		if alias.s != "" {
			y = a.define(sc, alias.s, KModule, alias.pos)
			y.typ = "mod:" + strings.Join(path, ".")
		} else {
			y = a.define(sc, first.s, KModule, first.pos)
			y.typ = "mod:" + first.s
		}
		y.imp = true
	}
}

func (a *an) pyFrom(t []tok, sc *Scope) {
	k := 0
	var mod strings.Builder
	for ; k < len(t) && !t[k].is("import"); k++ {
		mod.WriteString(t[k].s)
	}
	m := mod.String()
	rest := t[min(k+1, len(t)):]
	if len(rest) > 0 && rest[0].is("(") {
		rest = rest[1:match(rest, 0)]
	}
	for _, seg := range splitTop(rest, ",") {
		if len(seg) == 0 {
			continue
		}
		if seg[0].is("*") {
			a.r.star = true
			continue
		}
		name := seg[0]
		if name.k != tIdent {
			continue
		}
		d := name
		if len(seg) >= 3 && seg[1].is("as") {
			d = seg[2]
		}
		y := a.define(sc, d.s, KVar, d.pos)
		y.imp = m != "__future__"
		dictImported(y, "py mod "+m, name.s)
	}
}
