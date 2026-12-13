package sense

import "strings"

// ---------------------------------------------------------------- the classes of the file

// classNamed: the body of the class (or struct, trait ...) of this file with
// the name, if any.
func (r *Result) classNamed(name string) *Scope {
	if !r.done { // still reading the file: classes may follow, so nothing is kept
		return r.findClass(name)
	}
	if r.classIdx == nil {
		r.classIdx = map[string]*Scope{}
	}
	if c, ok := r.classIdx[name]; ok {
		return c
	}
	c := r.findClass(name)
	r.classIdx[name] = c
	return c
}

func (r *Result) findClass(name string) *Scope {
	for _, s := range append([]*Scope{r.root}, r.scopes...) {
		if y := s.syms[name]; y != nil && (y.Kind == KClass || y.Kind == KType) && y.scope != nil {
			return y.scope
		}
	}
	return nil
}

// resolveTyp pairs a type with the class of this file it names: "t:Cat" is
// an instance of the class Cat when the file has one.
func (r *Result) resolveTyp(typ string) (string, *Scope) {
	if b := typBase(typ); strings.HasPrefix(b, "t:") {
		if c := r.classNamed(b[2:]); c != nil {
			return typ, c
		}
		if d := strings.LastIndexByte(b, '.'); d > 2 { // Circle.Inner: the nested class
			if c := r.classNamed(b[d+1:]); c != nil {
				return typ, c
			}
		}
	}
	return typ, nil
}

// outerBases: the names the classes of the chain of cls extend that are not
// classes of this file (a library's class: its members are in the dictionary
// or in the project's assemblies).
func (r *Result) outerBases(cls *Scope) []string {
	var out []string
	for _, k := range r.chain(cls) {
		for _, b := range k.classBases() {
			if r.classNamed(b) != nil {
				continue
			}
			dup := false
			for _, o := range out {
				dup = dup || o == b
			}
			if !dup {
				out = append(out, b)
			}
		}
	}
	return out
}

// chain is the class and what it brings along, nearest first: the bodies of
// its other parts (Rust impl blocks are linked into it) and the classes it
// extends.
func (r *Result) chain(cls *Scope) []*Scope {
	out := []*Scope{cls}
	for i := 0; i < len(out) && len(out) < 12; i++ {
		for _, b := range out[i].classBases() {
			c := r.classNamed(b)
			if c == nil {
				continue
			}
			dup := false
			for _, o := range out {
				dup = dup || o == c
			}
			if !dup {
				out = append(out, c)
			}
		}
	}
	return out
}

// findMember: the member m of the class or of what it extends.
func (r *Result) findMember(cls *Scope, m string) *Sym {
	for _, c := range r.chain(cls) {
		if c.attrs != nil {
			if y := c.attrs[m]; y != nil {
				return y
			}
		}
		if y := c.syms[m]; y != nil {
			return y
		}
	}
	return nil
}

// members: every member of the class and of what it extends, once each.
func (r *Result) members(cls *Scope) []*Sym {
	var out []*Sym
	seen := map[string]bool{}
	for _, c := range r.chain(cls) {
		for _, y := range c.order {
			if !seen[y.Name] && y.Name != c.className() && y.Name != "constructor" { // not the constructor
				seen[y.Name] = true
				out = append(out, y)
			}
		}
	}
	return out
}

// link puts the methods written apart from their type into it: Go methods
// (func (c *Cat) Purr()) and Rust impl blocks.
func (a *an) link() {
	if len(a.apart) == 0 {
		return
	}
	idx := map[string]*Scope{} // the classes by name, once: not a search for each impl block
	for _, s := range append([]*Scope{a.r.root}, a.r.scopes...) {
		for _, y := range s.order {
			if (y.Kind == KClass || y.Kind == KType) && y.scope != nil && idx[y.Name] == nil {
				idx[y.Name] = y.scope
			}
		}
	}
	for _, m := range a.apart {
		cs := idx[m.recv]
		if cs == nil {
			continue
		}
		syms := m.syms
		if m.from != nil {
			syms = m.from.order // an impl block: whatever it holds by now
		}
		for _, y := range syms {
			if cs.syms[y.Name] == nil {
				cs.syms[y.Name] = y
				cs.order = append(cs.order, y)
			}
		}
	}
}

// apartMethods are methods whose type is named, not enclosing them.
type apartMethods struct {
	recv string
	syms []*Sym
	from *Scope // or the body (an impl block) they are in
}

// firstType: the type of the first item of a list of items ("1, 2" -> int).
func (r *Result) firstType(t []tok, sc *Scope, depth int) string {
	item := splitBrackets(t)[0]
	typ, cls := r.infer(item, sc, depth+1)
	if typ == "" && cls != nil && cls.className() != "" {
		return mkTyp(cls.className())
	}
	return typ
}

// ---------------------------------------------------------------- type parameters

// tparamNames reads the names in "<T, U extends X>" or "[T any]" at t[j]
// (the bracket itself), or nothing when there is no such list.
func tparamNames(t []tok, j int) []string {
	if j >= len(t) || !(t[j].is("<") || t[j].is("[")) {
		return nil
	}
	open, closeTok := t[j].s, ">"
	if open == "[" {
		closeTok = "]"
	}
	var out []string
	d, expect := 0, true
	for ; j < len(t); j++ {
		switch x := t[j]; {
		case x.is(open):
			d++
		case x.is(closeTok):
			if d--; d == 0 {
				return out
			}
		case x.is(">>"):
			return out
		case x.k == tNL || x.is("{") || x.is(";"):
			return out
		case d == 1 && x.is(","):
			expect = true
		case d == 1 && expect && x.k == tIdent:
			out = append(out, x.s)
			expect = false
		}
	}
	return out
}

// substParams puts the type arguments of recv in place of the type
// parameters of the class in typ: pop() of a Stack<Point> returns the T of
// "pop(): T" as Point.
func (r *Result) substParams(typ string, cls *Scope, recv string) string {
	if typ == "" || cls == nil || len(cls.classTparams()) == 0 {
		return typ
	}
	args := typArgs(recv)
	if len(args) == 0 {
		return typ
	}
	var b strings.Builder
	for i := 0; i < len(typ); {
		if strings.HasPrefix(typ[i:], "t:") {
			j := i + 2
			for j < len(typ) && (typ[j] == '_' || typ[j] == '.' || typ[j] >= '0' && typ[j] <= '9' || typ[j] >= 'A' && typ[j] <= 'Z' || typ[j] >= 'a' && typ[j] <= 'z') {
				j++
			}
			name := typ[i+2 : j]
			done := false
			for n, p := range cls.classTparams() {
				if p == name && n < len(args) {
					b.WriteString(args[n])
					done = true
					break
				}
			}
			if !done {
				b.WriteString(typ[i:j])
			}
			i = j
			continue
		}
		b.WriteByte(typ[i])
		i++
	}
	return b.String()
}

// ---------------------------------------------------------------- what only a class has

// classInfo is kept apart from the Scope: most scopes are blocks and
// functions, and a class's name, bases and type parameters would take room in all.
type classInfo struct {
	name    string   // a class's name (its constructors are named so)
	form    string   // Rust: "struct", "enum" or "trait"
	bases   []string // the names of the classes it extends or embeds
	tparams []string // its type parameters: class Stack<T> has T
	consts  int      // an enum: the tokens before this index are its constants
}

// class: the class data of the scope, made when first needed.
func (s *Scope) class() *classInfo {
	if s.info == nil {
		s.info = &classInfo{}
	}
	return s.info
}

func (s *Scope) className() string {
	if s.info == nil {
		return ""
	}
	return s.info.name
}

func (s *Scope) classForm() string {
	if s.info == nil {
		return ""
	}
	return s.info.form
}

func (s *Scope) classBases() []string {
	if s.info == nil {
		return nil
	}
	return s.info.bases
}

func (s *Scope) classTparams() []string {
	if s.info == nil {
		return nil
	}
	return s.info.tparams
}

func (s *Scope) addBase(name string) {
	c := s.class()
	c.bases = append(c.bases, name)
}
