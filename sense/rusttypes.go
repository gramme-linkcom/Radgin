package sense

// ---------------------------------------------------------------- Rust: structs, impl blocks

// selfName: the name of the type whose body (struct or impl block) holds sc,
// what "Self" stands for there.
func (a *an) selfName(sc *Scope) string {
	for s := sc; s != nil; s = s.parent {
		if s.kind == scClass && s.className() != "" {
			return s.className()
		}
	}
	return ""
}

// rustBody: the "{" that opens the body of the struct, enum or trait whose
// name is just before j, past generics and a where clause; -1 for a tuple
// or unit struct.
func (a *an) rustBody(j int) int {
	t := a.t
	for j < len(t) {
		switch {
		case t[j].is("<"):
			j = skipAngle(t, j)
			continue
		case t[j].is("{"):
			return j
		case t[j].is(";") || t[j].is("(") || t[j].k == tNL && !a.next(j+1).is("{") && !a.next(j+1).is("where"):
			return -1
		}
		j++
	}
	return -1
}

// rustImpl reads "impl<T> Trait for Name<T> {" and opens a scope for its
// body, whose functions become members of Name. It returns the index before
// the "{", or -1.
func (a *an) rustImpl(i int) int {
	t := a.t
	j := i + 1
	if a.next(j).is("<") {
		j = skipAngle(t, j)
	}
	b := j
	for b < len(t) && !t[b].is("{") && !t[b].is(";") {
		b++
	}
	if b >= len(t) || !t[b].is("{") {
		return -1
	}
	at := j // the type: after "for" if there is one
	for k := j; k < b; k++ {
		if t[k].is("for") {
			at = k + 1
		}
	}
	typ, _ := typeAt(famRust, t[:b], at, "")
	base := typBase(typ)
	if len(base) <= 2 {
		return -1
	}
	cs := a.newScope(a.cur(), scClass, t[b].pos)
	cs.class().name = base[2:]
	a.apart = append(a.apart, &apartMethods{recv: cs.className(), from: cs})
	a.pending, a.pendAt = cs, a.depth
	return b - 1
}

// rustItemStart: the token at i begins a field or a variant.
func (a *an) rustItemStart(i int) bool {
	if i == 0 {
		return false
	}
	p := a.t[i-1]
	return p.k == tNL || p.is("{") || p.is(",") || p.is("]") || p.is("pub") || p.is(")")
}

// rustMember reads one field ("pub name: Type") of a struct, or one variant
// ("Red", "Rgb(u8, u8, u8)", "Move { x: i32 }") of an enum.
func (a *an) rustMember(i int, sc *Scope) int {
	t := a.t
	x := t[i]
	if sc.classForm() == "struct" {
		if !a.next(i + 1).is(":") {
			return -1
		}
		typ, k := typeAt(famRust, t, i+2, sc.className())
		y := a.define(sc, x.s, KField, x.pos)
		y.typ = typ
		a.exprUses(t[i+2:k], sc)
		return k - 1
	}
	if !(a.next(i+1).k == tNL || a.next(i+1).is(",") || a.next(i+1).is("(") || a.next(i+1).is("{") || a.next(i+1).is("=") || a.next(i+1).is("}")) {
		return -1
	}
	a.define(sc, x.s, KConst, x.pos)
	if n := a.next(i + 1); n.is("(") || n.is("{") {
		return match(t, i+1)
	}
	return i
}

// rustNum: the type of a number written in Rust: 5i64, 2.5, 1e9 (f64), 7.
func rustNum(s string) string {
	for _, suf := range []string{"i8", "i16", "i32", "i64", "i128", "isize", "u8", "u16", "u32", "u64", "u128", "usize", "f32", "f64"} {
		if len(s) > len(suf) && s[len(s)-len(suf):] == suf {
			return "t:" + suf
		}
	}
	for _, c := range s {
		if c == '.' || (c == 'e' || c == 'E') && len(s) > 1 && s[1] != 'x' {
			return "t:f64"
		}
	}
	return "t:i32"
}
