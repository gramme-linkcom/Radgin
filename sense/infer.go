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
	switch x := t[i]; {
	case isOpen(x):
		i = match(t, i) + 1
	case x.k == tIdent || x.k == tStr || x.k == tNum || x.is("this") || x.is("self"):
		i++
	default:
		return 0
	}
	for i < len(t) {
		switch {
		case (t[i].is(".") || t[i].is("?.") || t[i].is("::")) && i+1 < len(t) && (t[i+1].k == tIdent || t[i+1].k == tKw):
			i += 2
		case t[i].is("(") || t[i].is("["):
			i = match(t, i) + 1
		case t[i].is("<") && t[0].is("new"): // new Map<string, number>()
			if k := skipType(t, i+1); k < len(t) && t[k].is(">") {
				i = k + 1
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
		v, sc := y.val, y.valSc
		y.val = nil // a = b; b = a: no loop
		y.typ, y.cls = r.infer(v, sc, depth+1)
	}
	if y.Kind == KClass && y.scope != nil {
		return "", y.scope
	}
	if y.cls == nil && strings.HasPrefix(y.typ, "t:") {
		if c := r.classNamed(y.typ[2:]); c != nil {
			return y.typ, c // "Point p": a class of this file
		}
	}
	return y.typ, y.cls
}

// classNamed: the body of the class of this file with the name, if any.
func (r *Result) classNamed(name string) *Scope {
	for _, s := range append([]*Scope{r.root}, r.scopes...) {
		if y := s.syms[name]; y != nil && y.Kind == KClass && y.scope != nil {
			return y.scope
		}
	}
	return nil
}

func (r *Result) ty(py, js string) string {
	if r.sp.fam == famPy {
		return "t:" + py
	}
	if r.sp.fam == famJS {
		return "t:" + js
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
		i = 1
	case x.is("["):
		typ = r.ty("list", "Array")
		i = match(t, 0) + 1
	case x.is("{"):
		k := match(t, 0)
		typ = r.ty("dict", "Object")
		if py && k > 1 && !hasTop(t[1:k], ":") {
			typ = "t:set"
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
		typ, cls = r.call(t[1], nil, sc, depth)
		i = 2 // past the name
		if i < len(t) && t[i].is("<") {
			if k := skipType(t, i+1); k < len(t) && t[k].is(">") {
				i = k + 1
			}
		}
		if i < len(t) && t[i].is("(") {
			i = match(t, i) + 1
		}
	case x.k == tIdent || x.is("this") || x.is("self"):
		i = 1
		if i < len(t) && t[i].is("(") {
			k := match(t, i)
			typ, cls = r.call(x, t[i+1:k], sc, depth)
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
			call := i < len(t) && t[i].is("(")
			if call {
				i = match(t, i) + 1
			}
			typ, cls = r.member(typ, cls, m, call, depth)
		case t[i].is("["):
			i = match(t, i) + 1
			if typ != "t:str" && typ != "t:String" {
				typ, cls = "", nil
			}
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
	if y := r.lookup(x.s, sc); y != nil {
		typ, cls := r.symType(y, depth)
		if y.Kind == KClass {
			return callResult(typ), cls
		}
		return callResult(typ), nil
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
	if cls != nil {
		var y *Sym
		if cls.attrs != nil {
			y = cls.attrs[m]
		}
		if y == nil {
			y = cls.syms[m]
		}
		if y == nil || y.Kind == KMethod || y.Kind == KFunc {
			return "", nil
		}
		t2, c2 := r.symType(y, depth+1)
		if call {
			return callResult(t2), nil
		}
		return t2, c2
	}
	e, ok := r.memberEntry(typ, m)
	if !ok {
		return "", nil
	}
	et := e.typ()
	if call {
		return callResult(et), nil
	}
	return et, nil // a method not called ("input = sys.stdin.readline") keeps what it returns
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
		return typeChain(lang + " type " + typ[2:])
	case strings.HasPrefix(typ, "s:"):
		return []string{lang + " static " + typ[2:]}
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
