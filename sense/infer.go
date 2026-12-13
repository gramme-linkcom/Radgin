package sense

import "strings"

// ---------------------------------------------------------------- what a name holds
//
// A type is a short string: "t:list" an instance of the dictionary's type
// list, "k:deque" the class deque itself (calling it gives "t:deque"),
// "r:str" a function returning str, "mod:math" a module, "s:Math" a global
// object with static members (JS). A class written in the file is a *Scope
// instead.

// setVal remembers what y is assigned: a literal's type at once, an
// expression's first part to be read when the type is asked for.
func (a *an) setVal(y *Sym, v []tok, sc *Scope) {
	n := primaryEnd(v)
	if n == 0 {
		return
	}
	if x := v[0]; x.k == tStr || x.k == tNum || isOpen(x) && x.s != "(" {
		y.typ, y.cls = a.r.infer(v[:n], sc, 0)
		return
	}
	y.val, y.valSc = compactCopy(v[:n]), sc
}

// primaryEnd is the index after the expression's first part: a name or
// literal with the .names, calls and indexes after it.
func primaryEnd(t []tok) int {
	i := 0
	if i < len(t) && t[i].is("new") {
		i++
	}
	if i >= len(t) {
		return 0
	}
	for i < len(t) && (t[i].is("&") || t[i].is("*") && i == 0) { // Go: &Cat{}
		i++
	}
	if i < len(t) && (t[i].is("[") || t[i].is("map")) { // []*Cat{...}, map[string]Cat{...}
		if k := goTypeEnd(t, i); k > i+1 && k < len(t) && (t[k].is("{") || t[k].is("(")) {
			return match(t, k) + 1
		}
		if t[i].is("map") && i+1 < len(t) && t[i+1].is("[") {
			return 0 // map[string]int that is no literal
		}
	}
	switch x := t[i]; {
	case isOpen(x):
		i = match(t, i) + 1
	case x.k == tIdent || x.k == tStr || x.k == tNum || x.is("this") || x.is("self"):
		i++
		if x.k == tIdent && i < len(t) && t[i].is("{") && structLit(t, i) { // Cat{...}, Cat { age: 1 }
			i = match(t, i) + 1
		}
	default:
		return 0
	}
	for i < len(t) {
		switch {
		case (t[i].is(".") || t[i].is("?.") || t[i].is("::")) && i+1 < len(t) && (t[i+1].k == tIdent || t[i+1].k == tKw):
			i += 2
		case t[i].is("(") || t[i].is("["):
			i = match(t, i) + 1
		case t[i].is("!") && i+1 < len(t) && isOpen(t[i+1]) && t[i-1].k == tIdent: // vec![1, 2], println!(..)
			i = match(t, i+1) + 1
		case t[i].is("::") && i+1 < len(t) && t[i+1].is("<"): // parse::<i64>()
			if k := angleEnd(t, i+1); k > i+1 {
				i = k
				continue
			}
			return i
		case t[i].is("?") && (i+1 == len(t) || t[i+1].k == tNL || t[i+1].is(";") || t[i+1].is(".") || t[i+1].is(")") || t[i+1].is(",")): // Rust: x?
			i++
		case t[i].is("<") && i > 0 && t[i-1].k == tIdent && !t[0].is("new"): // Get<Foo>(): the type arguments of a call
			if k := angleEnd(t, i); k > i && k < len(t) && t[k].is("(") {
				i = k
				continue
			}
			return i
		case t[i].is("<") && t[0].is("new"): // new Map<string, number>()
			if k := angleEnd(t, i); k > i {
				i = k
				continue
			}
			return i
		default:
			return min(i, len(t))
		}
	}
	return min(i, len(t))
}

// compactCopy copies t, leaving out the inside of long brackets.
func compactCopy(t []tok) []tok {
	out := make([]tok, 0, min(len(t), 32))
	for i := 0; i < len(t) && len(out) < 64; i++ {
		x := t[i]
		out = append(out, x)
		if isOpen(x) {
			if k := match(t, i); k-i > 24 {
				c := t[k]
				out = append(out, c)
				i = k
			}
		}
	}
	return out
}

func (r *Result) symType(y *Sym, depth int) (string, *Scope) {
	if y.val != nil && depth < 6 {
		v, sc, loop := y.val, y.valSc, y.loop
		y.val, y.loop = nil, false // a = b; b = a: no loop
		y.typ, y.cls = r.infer(v, sc, depth+1)
		if loop {
			t, c := y.typ, y.cls
			y.typ, y.cls = r.element(t, c, depth+1, y.value)
			if y.part > 0 { // for i, x in enumerate(a): the parts of the pair
				y.typ, y.cls = r.resolveTyp(typArg(y.typ, int(y.part)-1))
			}
		}
	}
	if y.Kind == KClass && y.scope != nil {
		return "", y.scope
	}
	if y.Kind == KType && y.scope != nil && y.typ == "" {
		return "", y.scope // a Go or Rust type: Cat::new, Cat{}
	}
	if y.cls == nil {
		if t, c := r.resolveTyp(y.typ); c != nil {
			return t, c // "Point p": a class of this file
		}
	}
	return y.typ, y.cls
}

// element: what one step of a loop over something of the type gives.
func (r *Result) element(typ string, cls *Scope, depth int, value bool) (string, *Scope) {
	if cls != nil || typ == "" {
		return "", nil
	}
	e, ok := r.memberEntry(typ, "[value]")
	if !value || !ok {
		e, ok = r.memberEntry(typ, "[each]")
	}
	if !ok {
		return "", nil
	}
	return r.resolveTyp(typFromEntry(e, typ))
}

// index: what x[i] gives for x of the type.
func (r *Result) index(typ string, cls *Scope) (string, *Scope) {
	if cls != nil || typ == "" {
		return "", nil
	}
	if typ == "t:str" || typ == "t:String" {
		return typ, nil
	}
	e, ok := r.memberEntry(typ, "[]")
	if !ok {
		return "", nil
	}
	return r.resolveTyp(typFromEntry(e, typ))
}

// typFromEntry: the type an entry of the dictionary gives for a receiver of
// the type recv ("get(i) -> $0" on "t:List<t:Cat>" gives "t:Cat").
func typFromEntry(e entry, recv string) string {
	switch e.ret {
	case "":
		return ""
	case "$":
		return recv // abs(), min(other): the same type
	}
	return fromPlain(e.ret, typArgs(recv))
}

func (r *Result) ty(py, js string) string {
	switch r.sp.fam {
	case famPy:
		return "t:" + py
	case famJS:
		return "t:" + js
	case famRust:
		switch py {
		case "str":
			return "t:str"
		case "int":
			return "t:i32"
		}
	case famC:
		if py == "str" {
			return "t:String" // Java, C#, Kotlin
		}
	}
	return ""
}

func hasTop(t []tok, s string) bool { return indexTop(t, s) >= 0 }

// infer guesses what the expression t holds.
func (r *Result) infer(t []tok, sc *Scope, depth int) (string, *Scope) {
	if len(t) == 0 || depth > 8 {
		return "", nil
	}
	py := r.sp.fam == famPy
	var typ string
	var cls *Scope
	i := 0
	switch x := t[0]; {
	case r.sp.fam == famRust && x.k == tIdent && len(t) > 2 && t[1].is("!") && isOpen(t[2]): // vec![..], format!(..)
		k := match(t, 2)
		switch x.s {
		case "vec":
			if k > 3 {
				item := splitBrackets(t[3:k])[0]
				if c := indexTop(item, ";"); c > 0 { // vec![0; n]
					item = item[:c]
				}
				typ = mkTyp("Vec", r.firstType(item, sc, depth))
			} else {
				typ = "t:Vec"
			}
		case "format":
			typ = "t:String"
		}
		i = k + 1
	case x.is("&") && len(t) > 1 && r.sp.fam != famJS && r.sp.fam != famPy:
		return r.infer(t[1:], sc, depth+1) // a pointer is what it points at
	case r.sp.fam == famGo && (x.is("[") || x.is("map") && len(t) > 1 && t[1].is("[")):
		typ, i = typeAt(famGo, t, 0, "")
		if i < len(t) && (t[i].is("{") || t[i].is("(")) {
			i = match(t, i) + 1
		}
	case r.sp.fam == famGo && (x.is("make") || x.is("new")) && len(t) > 2 && t[1].is("("):
		k := match(t, 1)
		if items := splitBrackets(t[2:k]); len(items) > 0 {
			typ, _ = typeAt(famGo, items[0], 0, "")
		}
		i = k + 1
	case x.k == tIdent && len(t) > 1 && t[1].is("{") && structLit(t, 1) && r.sp.fam != famJS && r.sp.fam != famPy:
		typ, cls = r.call(x, nil, sc, depth) // Cat { age: 1 }: an instance of Cat
		if typ == "" && cls == nil {
			typ = mkTyp(x.s)
		}
		i = match(t, 1) + 1
	case x.k == tStr:
		typ = r.ty("str", "String")
		if x.s == "/re/" {
			typ = "t:RegExp"
		}
		i = 1
	case x.k == tNum:
		typ = r.ty("int", "Number")
		if py && strings.ContainsAny(x.s, ".eE") && !strings.HasPrefix(strings.ToLower(x.s), "0x") {
			typ = "t:float"
		}
		if r.sp.fam == famRust {
			typ = rustNum(x.s)
		}
		i = 1
	case x.is("["):
		typ = r.ty("list", "Array")
		k := match(t, 0)
		if typ != "" && k > 1 {
			typ = mkTyp(typ[2:], r.firstType(t[1:k], sc, depth)) // [1, 2]: a list of int
		}
		i = k + 1
	case x.is("{"):
		k := match(t, 0)
		typ = r.ty("dict", "Object")
		if py && k > 1 && !hasTop(t[1:k], ":") {
			typ = mkTyp("set", r.firstType(t[1:k], sc, depth))
		} else if py && k > 1 {
			item := splitBrackets(t[1:k])[0]
			if c := indexTop(item, ":"); c > 0 {
				typ = mkTyp("dict", r.firstType(item[:c], sc, depth), r.firstType(item[c+1:], sc, depth))
			}
		}
		i = k + 1
	case x.is("("):
		k := match(t, 0)
		if py && hasTop(t[1:k], ",") {
			typ = "t:tuple"
		} else {
			typ, cls = r.infer(t[1:k], sc, depth+1)
		}
		i = k + 1
	case x.is("new") && len(t) > 1 && t[1].k == tIdent:
		nf := famC
		if r.sp.fam == famJS {
			nf = famJS
		}
		nt, k := typeAt(nf, t, 1, "") // new System.Text.StringBuilder(), new HashMap<String, List<Integer>>()
		if b := typBase(nt); len(b) > 2 && k < len(t) && (t[k].is("(") || t[k].is("{")) {
			typ, cls = r.call(tok{k: tIdent, s: b[2:], pos: t[1].pos}, nil, sc, depth)
			if len(typArgs(nt)) > 0 {
				typ = nt // new ArrayList<String>(): a list of String; new Stack<Point>() of the file's own class too
			}
			i = k
		} else {
			typ, cls = r.call(t[1], nil, sc, depth)
			i = 2 // past the name
		}
		if i < len(t) && t[i].is("(") {
			i = match(t, i) + 1
		}
	case x.k == tIdent || x.is("this") || x.is("self") || x.is("super"):
		i = 1
		var margs []string // GetComponent<Rigidbody>(): the type arguments of the call
		if (r.sp.fam == famC || r.sp.fam == famJS) && i < len(t) && t[i].is("<") {
			if a, k, ok := genericArgs(r.sp.fam, t, i); ok {
				margs, i = a, k
			}
		}
		if i < len(t) && t[i].is("(") {
			k := match(t, i)
			r.margs = margs
			typ, cls = r.call(x, t[i+1:k], sc, depth)
			r.margs = nil
			i = k + 1
		} else {
			typ, cls = r.name(x, sc, depth)
		}
	default:
		return "", nil
	}
	for i < len(t) {
		switch {
		case (t[i].is(".") || t[i].is("?.") || t[i].is("::")) && i+1 < len(t) && (t[i+1].k == tIdent || t[i+1].k == tKw):
			m := t[i+1].s
			i += 2
			turbo := ""
			if i+1 < len(t) && t[i].is("::") && t[i+1].is("<") { // parse::<i64>()
				nt, k := typeAt(famRust, t, i+2, "")
				turbo = nt
				if k < len(t) && (t[k].is(">") || t[k].is(">>")) {
					k++
				}
				i = k
			}
			var margs []string // obj.GetComponent<Rigidbody>(): the type arguments of the call
			if (r.sp.fam == famC || r.sp.fam == famJS) && i < len(t) && t[i].is("<") {
				if a, k, ok := genericArgs(r.sp.fam, t, i); ok {
					margs, i = a, k
				}
			}
			call := i < len(t) && t[i].is("(")
			var args []tok
			if call {
				k := match(t, i)
				args = t[i+1 : k]
				i = k + 1
			}
			recvTyp, recvCls := typ, cls
			typ, cls = r.member(typ, cls, m, call, depth)
			if strings.Contains(typ, "$M") {
				if len(margs) == 0 && call {
					margs = r.inferMArgs(r.methodPM(recvTyp, recvCls, m), args, sc, depth)
				}
				typ, cls = r.resolveTyp(substMethodArgs(typ, margs))
			}
			if turbo != "" {
				switch m {
				case "parse":
					typ, cls = r.resolveTyp(mkTyp("Result", turbo))
				case "collect", "sum", "product", "into":
					typ, cls = r.resolveTyp(turbo)
				}
			}
			if call && r.sp.fam == famJS && (m == "map" || m == "flatMap") && cls == nil { // a.map(Number): numbers
				if len(args) == 1 && args[0].k == tIdent {
					switch args[0].s {
					case "Number", "String", "Boolean", "parseInt", "parseFloat":
						e := args[0].s
						if e == "parseInt" || e == "parseFloat" {
							e = "Number"
						}
						typ = mkTyp("Array", "t:"+e)
					}
				}
			}
		case t[i].is("["):
			k := match(t, i)
			if !hasTop(t[i+1:k], ":") || r.sp.fam != famPy { // a[1:3] is a piece of a: the same type
				typ, cls = r.index(typ, cls)
			}
			i = k + 1
		case t[i].is("!") && r.sp.fam == famJS: // TypeScript: x! is not null
			i++
		case t[i].is("?") && r.sp.fam == famRust: // x?: what is inside the Option or Result
			if b := typBase(typ); b == "t:Option" || b == "t:Result" {
				typ, cls = r.resolveTyp(typArg(typ, 0))
			} else {
				typ, cls = "", nil
			}
			i++
		case t[i].is("("):
			i = match(t, i) + 1
			typ, cls = "", nil
		default:
			return typ, cls // an operator: keep the left side's type
		}
	}
	return typ, cls
}

// name: what a bare name holds.
func (r *Result) name(x tok, sc *Scope, depth int) (string, *Scope) {
	if x.is("this") {
		return "", r.classOf(sc)
	}
	if x.is("super") {
		if c := r.classOf(sc); c != nil {
			if ch := r.chain(c); len(ch) > 1 {
				return "", ch[1]
			}
		}
		return "", nil
	}
	if y := r.lookup(x.s, sc); y != nil {
		typ, cls := r.symType(y, depth)
		if typ != "" || cls != nil || y.Kind != KModule {
			return typ, cls
		}
		// "use std::io;": a module the dictionary knows as a static section
	}
	if sec := r.sp.dict; len(sec) > 0 && hasSec(sec[0]+" static "+x.s) {
		return "s:" + x.s, nil
	}
	return "", nil
}

func callResult(typ string) string {
	if strings.HasPrefix(typ, "k:") || strings.HasPrefix(typ, "r:") {
		return "t:" + typ[2:]
	}
	return ""
}

// call: what calling the name returns.
func (r *Result) call(x tok, args []tok, sc *Scope, depth int) (string, *Scope) {
	y := r.lookup(x.s, sc)
	if r.sp.fam == famPy && (y == nil || y.imp) { // sorted(a), defaultdict(list): by what they are given
		if t := r.pyCall(x.s, args, sc, depth); t != "" {
			return t, nil
		}
	}
	if y != nil {
		if (y.Kind == KFunc || y.Kind == KMethod) && y.ret != "" {
			return r.resolveTyp(y.ret)
		}
		typ, cls := r.symType(y, depth)
		if y.Kind == KClass {
			return callResult(typ), cls
		}
		return callResult(typ), nil
	}
	if t, c, ok := r.callOuter(x, args, sc, depth); ok {
		return t, c
	}
	if len(r.sp.dict) == 0 {
		return "", nil
	}
	if x.s == "require" && len(args) == 1 && args[0].k == tStr { // require("fs")
		m := strings.TrimPrefix(strings.Trim(args[0].s, "\"'`"), "node:")
		if hasSec("js static " + m) {
			return "s:" + m, nil
		}
	}
	if e, ok := lookupEntry(r.sp.dict[0]+" "+globalSec(r.sp), x.s); ok {
		return callResult(e.typ()), nil
	}
	return "", nil
}

func globalSec(sp *Spec) string {
	if sp.fam == famPy {
		return "builtins"
	}
	return "global"
}

// member: what .m (called when call) of something of the type holds.
func (r *Result) member(typ string, cls *Scope, m string, call bool, depth int) (string, *Scope) {
	if cls == nil {
		typ, cls = r.resolveTyp(typ)
	}
	if cls != nil {
		y := r.findMember(cls, m)
		if y == nil {
			for _, b := range r.outerBases(cls) { // a member of a library class it extends
				if t, c := r.member("t:"+b, nil, m, call, depth+1); t != "" || c != nil {
					return t, c
				}
			}
			return "", nil
		}
		if y.Kind == KMethod || y.Kind == KFunc {
			if call {
				return r.resolveTyp(r.substParams(y.ret, cls, typ))
			}
			return "", nil
		}
		t2, c2 := r.symType(y, depth+1)
		if t2 = r.substParams(t2, cls, typ); c2 == nil {
			t2, c2 = r.resolveTyp(t2)
		}
		if call {
			return callResult(t2), nil
		}
		return t2, c2
	}
	e, ok := r.memberEntry(typ, m)
	if !ok {
		return "", nil
	}
	if (e.kind == KFunc || e.kind == KMethod) && call {
		return r.resolveTyp(typFromEntry(e, typ))
	}
	if strings.ContainsAny(e.ret, "$<") {
		e.ret = substRet(e.ret, typ)
	}
	et := e.typ()
	if call {
		return r.resolveTyp(callResult(et))
	}
	return r.resolveTyp(et) // a method not called ("input = sys.stdin.readline") keeps what it returns
}

// sections: the dictionary sections holding the members of the type.
func (r *Result) sections(typ string) []string {
	if len(r.sp.dict) == 0 {
		return nil
	}
	lang := r.sp.dict[0]
	switch {
	case strings.HasPrefix(typ, "mod:"):
		return []string{lang + " mod " + typ[4:]}
	case strings.HasPrefix(typ, "t:") || strings.HasPrefix(typ, "k:"):
		return typeChain(lang + " type " + typBase(typ)[2:])
	case strings.HasPrefix(typ, "s:"):
		return []string{lang + " static " + typBase(typ)[2:]}
	}
	return nil
}

func (r *Result) memberEntry(typ, m string) (entry, bool) {
	if strings.HasPrefix(typ, "mod:") && len(r.sp.dict) > 0 {
		if sub := typ[4:] + "." + m; hasSec(r.sp.dict[0] + " mod " + sub) {
			return entry{name: m, ret: sub, kind: KModule}, true
		}
	}
	for _, s := range r.sections(typ) {
		if e, ok := lookupEntry(s, m); ok {
			return e, true
		}
	}
	return entry{}, false
}

// callOuter: x(args) is a call of a method that a library class (one of the
// bases of the class the call is in) declares: Instantiate(prefab) in a Unity
// script. Its type arguments are the ones written (r.margs) or read from args.
func (r *Result) callOuter(x tok, args []tok, sc *Scope, depth int) (string, *Scope, bool) {
	if r.sp.fam != famC {
		return "", nil, false
	}
	cls := r.classOf(sc)
	if cls == nil {
		return "", nil, false
	}
	margs := r.margs
	for _, b := range r.outerBases(cls) {
		for _, rt := range []string{"t:" + b, "s:" + b} {
			e, ok := r.memberEntry(rt, x.s)
			if !ok || e.kind != KMethod && e.kind != KFunc {
				continue
			}
			typ := typFromEntry(e, rt)
			if strings.Contains(typ, "$M") {
				m := margs
				if len(m) == 0 {
					m = r.inferMArgs(e.pm, args, sc, depth)
				}
				typ = substMethodArgs(typ, m)
			}
			t, c := r.resolveTyp(typ)
			return t, c, true
		}
	}
	return "", nil, false
}

// methodPM: the parameter patterns of the library method m of a receiver (""
// when it has none or the receiver is not a library type).
func (r *Result) methodPM(recv string, cls *Scope, m string) string {
	if cls != nil {
		for _, b := range r.outerBases(cls) {
			for _, rt := range []string{"t:" + b, "s:" + b} {
				if e, ok := r.memberEntry(rt, m); ok && e.pm != "" {
					return e.pm
				}
			}
		}
		return ""
	}
	if e, ok := r.memberEntry(recv, m); ok {
		return e.pm
	}
	return ""
}

// inferMArgs reads the type arguments of a call from its arguments:
// Instantiate(prefab) of a Foo is a call with T = Foo. pm are the types of
// the method's parameters.
func (r *Result) inferMArgs(pm string, args []tok, sc *Scope, depth int) []string {
	if pm == "" || len(args) == 0 {
		return nil
	}
	pats := strings.Split(pm, ";")
	var m [4]string
	for i, item := range splitBrackets(args) {
		if i >= len(pats) || pats[i] == "" {
			continue
		}
		at, _ := r.infer(item, sc, depth+1)
		unifyM(fromPlain(pats[i], nil), at, &m)
	}
	n := 0
	for k := range m {
		if m[k] != "" {
			n = k + 1
		}
	}
	return m[:n]
}

// unifyM matches a parameter's type (p, with "t:$M0" for a type parameter of
// the method) against the type of the argument a, and writes what the
// parameters stand for into m.
func unifyM(p, a string, m *[4]string) {
	if len(p) == 5 && strings.HasPrefix(p, "t:$M") {
		if k := int(p[4] - '0'); k < len(m) && m[k] == "" && strings.HasPrefix(a, "t:") && !strings.Contains(a, "$") {
			m[k] = a
		}
		return
	}
	pa, aa := typArgs(p), typArgs(a)
	if len(pa) == 1 && len(aa) == 1 { // T[] and List<T>, IEnumerable<T>: by the one argument
		unifyM(pa[0], aa[0], m)
	}
}
