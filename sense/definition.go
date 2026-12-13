package sense

import "strings"

// Def is where a name is defined.
type Def struct {
	Line, Col int    // 0-based
	Path      string // a file of its own (a type of a DLL written out); "" for the file being read
}

// target is what a name at some position means: a symbol of the file, or a
// type (and member) of the project's assemblies.
type target struct {
	sym    *Sym   // a name defined in the file
	typ    string // the type of the assemblies that declares it
	member string // "" for the type itself
}

// Definition finds where the name at pos is defined: in the file, or (a C#
// type or member of the project's DLLs) in a file written out from the
// assembly. ok is false when it is neither.
func (r *Result) Definition(src []rune, pos int) (d Def, ok bool) {
	if guard {
		defer func() {
			if recover() != nil {
				d, ok = Def{}, false
			}
		}()
	}
	r.useNow()
	t, ok := r.target(src, pos)
	switch {
	case !ok:
		return Def{}, false
	case t.sym != nil:
		if t.sym.Pos < 0 || t.sym.Pos >= len(src) {
			return Def{}, false
		}
		l, c := r.lineCol(t.sym.Pos)
		return Def{Line: l, Col: c}, true
	}
	if path, line, ok := ExtStub(t.typ, t.member); ok {
		return Def{Line: line, Path: path}, true
	}
	return Def{}, false
}

// target resolves the name at pos.
func (r *Result) target(src []rune, pos int) (target, bool) {
	s, e := pos, pos
	for s > 0 && s <= len(src) && isIdent(src[s-1]) {
		s--
	}
	for e < len(src) && isIdent(src[e]) {
		e++
	}
	if s == e || s >= len(src) || !isIdentStart(src[s]) {
		return target{}, false
	}
	name := string(src[s:e])
	if r.sp.keywords[name] {
		return target{}, false
	}
	lib := r.sp.Name == "C#" && extActive()
	if s > 0 && src[s-1] == '.' { // a member: of what is before the dot
		ls := s - 1
		for ls > 0 && src[ls-1] != '\n' {
			ls--
		}
		t := lex(r.sp, src[ls:s-1], false).toks
		for len(t) > 0 && t[len(t)-1].k == tNL {
			t = t[:len(t)-1]
		}
		k := primaryStart(t)
		if k >= len(t) {
			return target{}, false
		}
		typ, cls := r.infer(t[k:], r.scopeAt(s), 0)
		if cls != nil {
			if y := r.findMember(cls, name); y != nil {
				return target{sym: y}, true
			}
			if lib {
				for _, b := range r.outerBases(cls) { // a member of a library class it extends
					if tn, ok := r.libFind("t:"+b, name); ok {
						return target{typ: tn, member: name}, true
					}
				}
			}
			return target{}, false
		}
		if typ != "" && lib {
			if tn, ok := r.libFind(typ, name); ok {
				return target{typ: tn, member: name}, true
			}
		}
		return target{}, false
	}
	if y := r.lookup(name, r.scopeAt(s)); y != nil && y.Kind != KKeyword && y.Pos >= 0 && y.Pos < len(src) {
		return target{sym: y}, true
	}
	if !lib {
		return target{}, false
	}
	// a member of the class's library bases, or a type of the assemblies
	if cls := r.classOf(r.scopeAt(s)); cls != nil {
		for _, b := range r.outerBases(cls) {
			for _, rt := range []string{"t:" + b, "s:" + b} {
				if tn, ok := r.libFind(rt, name); ok {
					return target{typ: tn, member: name}, true
				}
			}
		}
	}
	if len(extFindAll(name)) > 0 {
		return target{typ: name}, true
	}
	return target{}, false
}

// libFind: the type of the assemblies that declares the member m of typ
// ("t:PlayerControl", "s:Mathf"): the type itself, or what it extends.
func (r *Result) libFind(typ, m string) (string, bool) {
	for _, first := range r.sections(typ) {
		for _, sname := range typeChain(first) {
			x := sec(sname)
			if x == nil {
				continue
			}
			if _, ok := x.index[m]; !ok {
				continue
			}
			tn := sname
			for _, p := range []string{"cs type ", "cs static "} {
				tn = strings.TrimPrefix(tn, p)
			}
			return tn, true
		}
	}
	return "", false
}
