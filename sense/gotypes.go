package sense

// ---------------------------------------------------------------- Go: structs, receivers, results

// lineStart: the token at i begins a line (or a field after "{" or ";").
func (a *an) lineStart(i int) bool {
	if i == 0 {
		return true
	}
	p := a.t[i-1]
	return p.k == tNL || p.is("{") || p.is(";")
}

// goParamType: the type of a parameter's tokens after its name ("...int"
// is a slice of int).
func goParamType(it []tok) string {
	if len(it) > 0 && it[0].is("...") {
		typ, _ := typeAt(famGo, it, 1, "")
		return mkTyp("array", typ)
	}
	typ, _ := typeAt(famGo, it, 0, "")
	return typ
}

// goRecv: the name of the type a receiver "c *Cat" or "Cat[T]" belongs to.
func (a *an) goRecv(it []tok) string {
	start := 0
	if len(it) > 1 && it[0].k == tIdent && !it[1].is(".") && !it[1].is("[") {
		start = 1
	}
	typ, _ := typeAt(famGo, it, start, "")
	if b := typBase(typ); len(b) > 2 {
		return b[2:]
	}
	return ""
}

// goResult: the type a function returns, from the token after its
// parameters ("(int, error)" gives the first of them).
func (a *an) goResult(k int) string {
	t := a.t
	if k >= len(t) || t[k].is("{") || t[k].k == tNL || t[k].is(";") {
		return ""
	}
	if t[k].is("(") {
		items := splitBrackets(t[k+1 : match(t, k)])
		if len(items) == 0 || len(items[0]) == 0 {
			return ""
		}
		it := items[0]
		if len(it) > 1 && it[0].k == tIdent && !it[1].is(".") && !it[1].is("[") { // (n int, err error)
			it = it[1:]
		}
		return goParamType(it)
	}
	typ, _ := typeAt(famGo, t, k, "")
	return typ
}

// goField reads one line of a struct or interface body: "A, B T" fields, an
// embedded "Animal" or "*pkg.Base", or an interface method "Speak() string".
// It returns the index of the last token it used, or -1.
func (a *an) goField(i int, sc *Scope) int {
	t := a.t
	end := func(k int) int { // past the type, a tag in quotes
		if k < len(t) && t[k].k == tStr {
			k++
		}
		return k - 1
	}
	x := t[i]
	if x.k == tIdent && a.next(i+1).is("(") { // an interface method
		m := match(t, i+1)
		y := a.define(sc, x.s, KMethod, x.pos)
		y.Detail = render(t[i+1 : m+1])
		if typ := a.goResult(m + 1); typ != "" {
			y.ret = typ
			y.Detail += " " + typeLabel(typ)
		}
		return m
	}
	// embedded: the type alone on its line
	typ, k := typeAt(famGo, t, i, "")
	if b := typBase(typ); len(b) > 2 && (k >= len(t) || t[k].k == tNL || t[k].is(";") || t[k].is("}") || t[k].k == tStr) {
		name := b[2:]
		sc.addBase(name)
		y := a.define(sc, name, KField, x.pos)
		y.typ = typ
		return end(k)
	}
	// names, then the type
	j := i
	var names []tok
	for j < len(t) && t[j].k == tIdent {
		names = append(names, t[j])
		j++
		if a.next(j).is(",") {
			j++
			continue
		}
		break
	}
	if len(names) == 0 || j >= len(t) {
		return -1
	}
	typ, k = typeAt(famGo, t, j, "")
	for _, n := range names {
		y := a.define(sc, n.s, KField, n.pos)
		y.typ = typ
	}
	a.exprUses(t[j:k], sc)
	return end(k)
}

// goTypeEnd: the index after the Go type ([]T, [n]T, map[K]V, *T, pkg.T)
// that starts at i.
func goTypeEnd(t []tok, i int) int {
	_, k := typeAt(famGo, t, i, "")
	return k
}

// structLit: the "{" at i opens the fields of a struct literal ("Cat{}" or
// "Cat { age: 1 }"), not the block of an if or for: it is empty, or its
// first item is "name:" or a value followed by "," or "}".
func structLit(t []tok, i int) bool {
	k := match(t, i)
	if k == i+1 {
		return true
	}
	if t[i+1].k == tNL && i+2 < len(t) {
		i++
	}
	if i+2 < len(t) && t[i+1].k == tIdent && t[i+2].is(":") {
		return true
	}
	return false
}
