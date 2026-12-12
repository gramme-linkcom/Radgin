package sense

// ---------------------------------------------------------------- types written in the C family

// declType: the type written before the name at t[i] ("List<Integer> a",
// "String[] s", "Scanner sc"), as a typ ("t:List<t:Integer>", "t:array<t:String>");
// "" for var, val, void or a type it cannot read.
func declType(t []tok, i int) string {
	s := typeStartC(t, i)
	if s < 0 {
		return ""
	}
	typ, _ := typeAt(famC, t, s, "")
	return typ
}

// typeStartC: where the type written before the name at t[i] starts, -1
// when there is none.
func typeStartC(t []tok, i int) int {
	j := i - 1
	if j >= 0 && (t[j].is("?") || t[j].is("...")) { // C# int?, Java String...
		j--
	}
	for j >= 0 && t[j].is("]") { // arrays: skip "[ ]" or "[,]"
		for j >= 0 && !t[j].is("[") {
			j--
		}
		j--
	}
	if j >= 0 && (t[j].is(">") || t[j].is(">>")) { // generics: back to the name before '<'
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
		return -1
	}
	for j >= 2 && t[j-1].is(".") && t[j-2].k == tIdent { // java.util.List, Map.Entry
		j -= 2
	}
	return j
}

// cBases reads what the class extends or implements, from t[j] on to its
// '{': "extends A implements B, C" (Java), ": A, B" (C#, Kotlin).
func (a *an) cBases(cs *Scope, j int) {
	t := a.t
	for ; j < len(t) && !t[j].is("{") && !t[j].is(";") && t[j].k != tNL; j++ {
		switch {
		case t[j].is("<"):
			j = skipAngle(t, j) - 1
		case t[j].is("("):
			j = match(t, j)
		case t[j].is("extends") || t[j].is("implements") || t[j].is(":"):
			j++
			for j < len(t) {
				typ, k := typeAt(famC, t, j, "")
				if b := typBase(typ); len(b) > 2 {
					cs.addBase(b[2:])
				}
				j = k
				if j < len(t) && t[j].is("(") { // Kotlin: Animal(n)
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

// skipAngle: the index after the '>' closing the '<' at t[i].
func skipAngle(t []tok, i int) int {
	d := 0
	for ; i < len(t); i++ {
		switch {
		case t[i].is("<"):
			d++
		case t[i].is(">"):
			d--
		case t[i].is(">>"):
			d -= 2
		case t[i].is("{") || t[i].is(";") || t[i].k == tNL:
			return i
		}
		if d <= 0 {
			return i + 1
		}
	}
	return i
}

// setIter: y is the variable of a loop over v (read for its type when asked).
func (a *an) setIter(y *Sym, v []tok, sc *Scope) {
	if n := primaryEnd(v); n > 0 {
		y.val, y.valSc, y.loop = compactCopy(v[:n]), sc, true
	}
}

// angleEnd: the index after the "<...>" that opens at t[i], commas and nested
// <> included; i itself when it does not close on its line.
func angleEnd(t []tok, i int) int {
	d := 0
	for k := i; k < len(t); k++ {
		switch x := t[k]; {
		case x.is("<"):
			d++
		case x.is(">"):
			d--
		case x.is(">>"):
			d -= 2
		case x.k == tNL || x.is(";") || x.is("{") || x.is("(") && d == 0:
			return i
		case x.k == tPunct && !(x.is(",") || x.is(".") || x.is("[") || x.is("]") || x.is("?") || x.is("&") || x.is("*") || x.is("|") || x.is("(") || x.is(")")):
			return i // an operator: a comparison, not type arguments
		}
		if d == 0 {
			return k + 1
		}
		if d < 0 {
			return i
		}
	}
	return i
}

// enumConstEnd: the index where an enum's constants end: its first ";" or the
// "}" that closes it. j is just after the enum's name.
func enumConstEnd(t []tok, j int) int {
	for j < len(t) && !t[j].is("{") {
		j++
	}
	d := 0
	for ; j < len(t); j++ {
		switch x := t[j]; {
		case x.is("{") || x.is("("):
			d++
		case x.is("}") || x.is(")"):
			if d--; d == 0 {
				return j
			}
		case x.is(";") && d == 1:
			return j
		}
	}
	return len(t)
}

// propBody: the tokens at j begin the body of a C# property: get, set or init.
func propBody(t []tok, j int) bool {
	for j < len(t) && t[j].k == tNL {
		j++
	}
	return j < len(t) && t[j].k == tIdent && (t[j].s == "get" || t[j].s == "set" || t[j].s == "init")
}

// recordParts defines the components of "record Point(int x, int y)": the
// accessors x() in Java, the properties X in C#.
func (a *an) recordParts(cs *Scope, t []tok) {
	for _, it := range splitAngle(t) {
		name := lastIdent(it)
		if name.s == "" {
			continue
		}
		var typ string
		for k := range it {
			if it[k].pos == name.pos {
				typ = declType(it, k)
			}
		}
		if a.sp.Name == "Java" {
			y := a.define(cs, name.s, KMethod, name.pos)
			y.ret, y.Detail = typ, "()"
			if lbl := typeLabel(typ); lbl != "" {
				y.Detail += " -> " + lbl
			}
			continue
		}
		a.define(cs, name.s, KField, name.pos).typ = typ
	}
}

// qualTypeOK: the name at i is declared after a plain type or after a
// qualified one that stands where a declaration begins (Circle.Inner inner),
// not after an expression such as "a.b c".
func qualTypeOK(t []tok, i int) bool {
	if i < 2 || !t[i-2].is(".") {
		return true
	}
	j := i - 1 // the last name of the type
	for j >= 2 && t[j-1].is(".") && t[j-2].k == tIdent {
		j -= 2
	}
	if j == 0 {
		return true
	}
	p := t[j-1]
	return p.k == tNL || p.is(";") || p.is("{") || p.is("}") || p.is("(") || p.is(",") || p.is("final") || p.is("static") || p.is("public") || p.is("private") || p.is("protected") || p.is("readonly")
}
