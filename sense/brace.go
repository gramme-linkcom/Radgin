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
		if a.sp.fam == famJS {
			if k := match(t, i); a.next(k + 1).is("=>") {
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
	named := false // Go: either every parameter has a name or none has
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
			if a.sp.fam == famC {
				for k := range it {
					if it[k].pos == name.pos {
						y.typ = declType(it, k)
					}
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
			return a.function(y, j)
		}
		return j - 1
	case x.is("class"):
		cs := a.newScope(sc, scClass, x.pos)
		j := i + 1
		if n := a.next(j); n.k == tIdent {
			y := a.define(sc, n.s, KClass, n.pos)
			y.scope = cs
			j++
		}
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
			a.define(sc, n.s, KType, n.pos)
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
			return a.function(a.define(sc, x.s, kind, x.pos), i+1)
		}
	}
	return -1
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
		a.exprUses(t[j+1:k], sc)
		j = k
	}
	if y != nil && a.next(j).is("=") && y.val == nil && y.typ == "" {
		a.setVal(y, t[j+1:], sc)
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
	for i := 0; i < len(t); i++ {
		x := t[i]
		switch {
		case x.is(","):
			expect = true
		case x.is("...") || x.is("?"):
		case expect && x.k == tIdent && tsModifier[x.s] && i+1 < len(t) && (t[i+1].k == tIdent || t[i+1].is("{") || t[i+1].is("[")):
		case expect && x.k == tIdent:
			a.define(fs, x.s, KParam, x.pos)
			expect = false
		case expect && x.is("this"):
			expect = false
		case expect && (x.is("{") || x.is("[")):
			k := match(t, i)
			a.pattern(t[i+1:k], fs, KParam, false)
			i, expect = k, false
		case x.is(":"):
			k := skipType(t, i+1)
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
		a.jsParams(t[from+1:to], fs, outer)
	} else {
		a.define(fs, t[from].s, KParam, t[from].pos)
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
		if a.next(j).is("(") {
			if k := match(t, j); a.next(k+1).k == tIdent && (a.next(k+2).is("(") || a.next(k+2).is("[")) {
				fs = a.newScope(sc, scFunc, x.pos) // the receiver
				a.params(t[j+1:k], fs, sc)
				j = k + 1
			}
		}
		var y *Sym
		if n := a.next(j); n.k == tIdent {
			kind := KFunc
			if fs != nil {
				kind = KMethod
			}
			y = a.define(sc, n.s, kind, n.pos)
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
			for _, n := range names {
				if n.s != "_" {
					y := a.define(sc, n.s, KVar, n.pos)
					if len(names) == 1 && y.val == nil {
						a.setVal(y, t[j+1:], sc)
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
			return a.function(y, j)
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
	case x.is("struct") || x.is("enum") || x.is("trait") || x.is("type") || x.is("mod") ||
		x.k == tIdent && x.s == "union" && a.next(i+1).k == tIdent:
		if n := a.next(i + 1); n.k == tIdent {
			a.define(sc, n.s, KType, n.pos)
			return i + 1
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
			a.define(sc, x.s, KVar, x.pos)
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
		return p.s == ">" || p.s == "]" || p.s == "?"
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
		cs.name = n.s
		y := a.define(sc, n.s, KClass, n.pos)
		y.scope = cs
		a.pending, a.pendAt = cs, a.depth
		return i + 1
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
			if e := i + 2; a.next(e).is("=") && y.val == nil {
				a.setVal(y, t[e+1:], sc)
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
	case x.k == tIdent && sc.kind == scClass && sc.name == x.s && a.next(i+1).is("(") && (i == 0 || !t[i-1].is(".") && !t[i-1].is("new")):
		// a constructor: its parameters are its own, not the class's members
		return a.function(nil, i+1)
	case x.k == tIdent && i > 0 && cTypePrev(t[i-1]) && !(i > 1 && t[i-2].is(".")):
		n := a.next(i + 1)
		switch {
		case n.is("=") || n.is(";") || n.is(",") || n.is(")") || n.is(":"):
			y := a.define(sc, x.s, KVar, x.pos)
			if typ := declType(t, i); typ != "" {
				y.typ = typ // the written type: the value (null, a subtype) says less
			} else if n.is("=") && y.val == nil {
				a.setVal(y, t[i+2:], sc)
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
				if r := t[i-1]; (r.k == tIdent || r.k == tKw) && !r.is("new") && !r.is("return") {
					y.Detail += " -> " + r.s // what it returns, so "()" is not all there is to read
				}
				return k
			}
		}
	}
	return -1
}

// declType: the type written before the name at t[i] ("List<Integer> a",
// "String[] s", "Scanner sc"), as a typ ("t:List", "t:array"); "" for var,
// val or a type it cannot read.
func declType(t []tok, i int) string {
	j := i - 1
	if j < 0 {
		return ""
	}
	if t[j].is("?") { // C# int?
		j--
	}
	if j >= 0 && t[j].is("]") {
		return "t:array"
	}
	if j >= 0 && (t[j].is(">") || t[j].is(">>")) { // generics: the name before '<'
		d := 0
		for ; j >= 0; j-- {
			switch {
			case t[j].is(">"):
				d++
			case t[j].is(">>"):
				d += 2
			case t[j].is("<"):
				d--
			}
			if d <= 0 && t[j].is("<") {
				break
			}
		}
		j--
	}
	if j < 0 || t[j].k != tIdent && t[j].k != tKw {
		return ""
	}
	name := t[j].s
	switch name {
	case "var", "val", "dynamic", "auto":
		return ""
	case "string":
		name = "String"
	}
	return "t:" + name
}

// rustLetType: "let v: Vec<i32>" or "let v = Vec::new()" for a single name
// (pat); k is the ':' or '=' after it.
func (a *an) rustLetType(pat []tok, k int, sc *Scope) {
	t := a.t
	if len(pat) > 0 && pat[0].is("mut") {
		pat = pat[1:]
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
		m := k + 1
		for m < len(t) && (t[m].is("&") || t[m].is("&&") || t[m].is("mut")) {
			m++
		}
		if m < len(t) && t[m].k == tIdent {
			y.typ = "t:" + t[m].s
		}
	case n.is("=") && y.val == nil:
		a.setVal(y, t[k+1:], sc)
	}
}

// goVarType: "var x T" or "var x = v" for one name; k is after the name.
func (a *an) goVarType(y *Sym, k int, sc *Scope) {
	t := a.t
	if a.next(k).is("=") {
		a.setVal(y, t[k+1:], sc)
		return
	}
	for k < len(t) && t[k].is("*") {
		k++
	}
	if k >= len(t) || t[k].k != tIdent {
		return
	}
	name := t[k].s
	if a.next(k+1).is(".") && a.next(k+2).k == tIdent {
		name += "." + t[k+2].s // strings.Builder
	}
	y.typ = "t:" + name
}
