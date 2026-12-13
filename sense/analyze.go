package sense

import (
	"radgin/i18n"
	"sort"
	"strings"
)

type SymKind uint8

const (
	KVar     SymKind = iota
	KParam           // a function's parameter
	KLoop            // a loop, comprehension, pattern or "as" variable
	KFunc            //
	KClass           //
	KType            // interface, type alias, enum, struct ...
	KModule          // an imported module or package
	KField           // a class's attribute
	KMethod          //
	KConst           //
	KKeyword         //
)

// Sym is a name defined in the file.
type Sym struct { // see also classInfo
	Name   string
	Detail string
	typ    string // what it holds, for completing after "name.": "t:list", "mod:math", "s:Math" ...
	ret    string // what a function or method returns (a typ)
	val    []tok  // what it is assigned (or, for a loop variable, runs over), read for typ when asked
	cls    *Scope // an instance of (or, for a class, the body of) a class in this file
	valSc  *Scope // where val is
	scope  *Scope // the body of a function or class
	Pos    int
	uses   int
	Kind   SymKind
	part   int8 // a loop variable: the n-th of the parts of a pair (Python "for i, x in enumerate(a)")
	loop   bool // val is what a loop variable runs over, not what it is assigned
	value  bool // ... and the variable is the value (Go: "for i, v := range"), not the index
	local  bool // a function's variable: reported when unused
	imp    bool // imported: reported when unused
}

const (
	scModule = iota
	scFunc
	scClass
	scBlock
)

type Scope struct {
	parent  *Scope
	info    *classInfo // what only a class has, kept apart: most scopes are not classes
	kind    int
	start   int
	end     int
	syms    map[string]*Sym
	order   []*Sym
	attrs   map[string]*Sym // self.x / this.x assigned in a class's methods
	globals map[string]bool // Python "global" / "nonlocal" names
}

// Diag is a problem found in the text.
type Diag struct {
	Pos       int
	Line, Col int // 0-based
	Error     bool
	Msg       string
}

// Result is what Analyze found: the scopes and names, and the problems.
type Result struct {
	usings   []string // C#: the namespaces of its "using" lines
	margs    []string // the type arguments written in the call being read (Get<Foo>(...))
	sp       *Spec
	lines    []int
	root     *Scope
	scopes   []*Scope // in the order they start
	Diags    []Diag
	attrs    map[string]bool   // every name seen after a '.
	classIdx map[string]*Scope // classNamed, built when first asked
	done     bool              // the file is read: classNamed may keep what it finds
	star     bool              // "from x import *": any name may exist
	hasAll   bool              // Python __all__: imports may be re-exports
}

type use struct {
	name string
	pos  int
	sc   *Scope
}

type an struct {
	r    *Result
	sp   *Spec
	t    []tok
	uses []use
	strs map[int][]tok // the names used in strings (f-strings, templates)

	// the brace languages' walk
	stack   []*Scope
	pending *Scope // a function's scope waiting for its '{'
	pendAt  int    // the bracket depth it waits at
	depth   int
	decl    int             // the bracket depth of an active let/const/var, -1 none
	apart   []*apartMethods // methods to link into their type at the end
	prop    bool            // Python: the def that follows is under @property
}

const maxDiags = 200

// Analyze reads src as the language sp.
func Analyze(sp *Spec, src []rune) (r *Result) {
	if guard {
		defer func() {
			if recover() != nil {
				root := &Scope{kind: scModule, end: len(src) + 1, syms: map[string]*Sym{}}
				r = &Result{sp: sp, lines: []int{0}, root: root, scopes: []*Scope{root}, attrs: map[string]bool{}}
			}
		}()
	}
	return analyze(sp, src)
}

func analyze(sp *Spec, src []rune) *Result {
	l := lex(sp, src, true)
	r := &Result{sp: sp, lines: l.lines, attrs: map[string]bool{}}
	if sp.Name == "C#" {
		r.usings = usingsOf(src)
		setUsings(r.usings)
	}
	a := &an{r: r, sp: sp, t: l.toks, strs: l.uses, decl: -1}
	r.root = a.newScope(nil, scModule, 0)
	r.root.end = len(src) + 1
	if sp.fam == famPy {
		a.python()
	} else {
		a.braces()
	}
	r.Diags = l.diags
	if sp.fam == famC && (sp.Name == "Java" || sp.Name == "C#") || sp.fam == famRust {
		a.missingSemicolons()
	}
	a.link()
	a.resolve()
	r.done = true
	sort.SliceStable(r.Diags, func(i, j int) bool { return r.Diags[i].Pos < r.Diags[j].Pos })
	if len(r.Diags) > maxDiags {
		r.Diags = r.Diags[:maxDiags]
	}
	for i := range r.Diags {
		r.Diags[i].Line, r.Diags[i].Col = r.lineCol(r.Diags[i].Pos)
	}
	return r
}

func (r *Result) lineCol(pos int) (int, int) {
	l := sort.Search(len(r.lines), func(i int) bool { return r.lines[i] > pos }) - 1
	l = max(l, 0)
	return l, pos - r.lines[l]
}

func (a *an) col(pos int) int {
	_, c := a.r.lineCol(pos)
	return c
}

func (a *an) newScope(parent *Scope, kind, start int) *Scope {
	s := &Scope{parent: parent, kind: kind, start: start, end: -1, syms: map[string]*Sym{}}
	a.r.scopes = append(a.r.scopes, s)
	return s
}

func (a *an) define(sc *Scope, name string, k SymKind, pos int) *Sym {
	if y := sc.syms[name]; y != nil {
		return y
	}
	y := &Sym{Name: name, Kind: k, Pos: pos}
	sc.syms[name] = y
	sc.order = append(sc.order, y)
	return y
}

func (a *an) use(x tok, sc *Scope) {
	if x.k == tIdent {
		a.uses = append(a.uses, use{x.s, x.pos, sc})
	}
}

func (a *an) strUses(x tok, sc *Scope) {
	for _, u := range a.strs[x.pos] {
		a.use(u, sc)
	}
}

func (a *an) attr(name string) { a.r.attrs[name] = true }

// scopeAt is the innermost scope holding pos.
func (r *Result) scopeAt(pos int) *Scope {
	for i := len(r.scopes) - 1; i >= 0; i-- {
		s := r.scopes[i]
		if s.start <= pos && (pos < s.end || s.end < 0) {
			return s
		}
	}
	return r.root
}

// lookup finds the name as seen from sc. A Python method does not see the
// names of its class.
func (r *Result) lookup(name string, sc *Scope) *Sym {
	for s := sc; s != nil; s = s.parent {
		if s.kind == scClass && s != sc && r.sp.fam == famPy {
			continue
		}
		if y := s.syms[name]; y != nil {
			return y
		}
	}
	return nil
}

func (r *Result) classOf(sc *Scope) *Scope {
	for s := sc; s != nil; s = s.parent {
		if s.kind == scClass {
			return s
		}
	}
	return nil
}

func (a *an) resolve() {
	r := a.r
	var builtins map[string]bool
	if a.sp.undefined {
		builtins = dictNames(a.sp.dict[0] + " builtins")
	}
	for _, u := range a.uses {
		if y := r.lookup(u.name, u.sc); y != nil {
			y.uses++
			continue
		}
		if a.sp.undefined && !r.star && !builtins[u.name] {
			r.Diags = append(r.Diags, Diag{Pos: u.pos, Msg: i18n.Tf("'%s' は定義されていません", u.name)})
		}
	}
	if !a.sp.unused {
		return
	}
	for _, s := range r.scopes {
		for _, y := range s.order {
			if y.uses > 0 || strings.HasPrefix(y.Name, "_") {
				continue
			}
			switch {
			case y.imp && !r.hasAll && y.Name != "React":
				r.Diags = append(r.Diags, Diag{Pos: y.Pos, Msg: i18n.Tf("'%s' はインポートされていますが使われていません", y.Name)})
			case y.local:
				r.Diags = append(r.Diags, Diag{Pos: y.Pos, Msg: i18n.Tf("'%s' は使われていません", y.Name)})
			}
		}
	}
}

// ---------------------------------------------------------------- tokens

func isOpen(t tok) bool  { return t.k == tPunct && (t.s == "(" || t.s == "[" || t.s == "{") }
func isClose(t tok) bool { return t.k == tPunct && (t.s == ")" || t.s == "]" || t.s == "}") }

// match returns the index of the bracket closing the one at i (the last
// index if it is never closed).
func match(t []tok, i int) int {
	d := 0
	for k := i; k < len(t); k++ {
		switch {
		case isOpen(t[k]):
			d++
		case isClose(t[k]):
			d--
			if d == 0 {
				return k
			}
		}
	}
	return len(t) - 1
}

// skipType returns where a type annotation starting at i ends: at a ',',
// '=', ';', ')' or line end outside its brackets, counting <> as brackets.
func skipType(t []tok, i int) int {
	d := 0
	for ; i < len(t); i++ {
		x := t[i]
		switch {
		case x.k == tNL && d == 0:
			return i
		case x.k != tPunct:
		case x.s == "(" || x.s == "[" || x.s == "{" || x.s == "<":
			d++
		case x.s == ">" || x.s == ")" || x.s == "]" || x.s == "}":
			if d == 0 {
				return i
			}
			d--
		case x.s == ">>":
			d -= 2
			if d < 0 {
				return i
			}
		case x.s == "=>":
		case d == 0 && (x.s == "," || x.s == "=" || x.s == ";" || x.s == "{"):
			return i
		}
	}
	return i
}

// exprUses records the names used in t (not the ones after a '.').
func (a *an) exprUses(t []tok, sc *Scope) {
	for i, x := range t {
		switch x.k {
		case tStr:
			a.strUses(x, sc)
		case tIdent:
			if i > 0 && (t[i-1].is(".") || t[i-1].is("?.") || t[i-1].is("::")) {
				a.attr(x.s)
				continue
			}
			a.use(x, sc)
		}
	}
}

// render writes tokens back as text, for a function's parameters.
func render(t []tok) string {
	wordy := func(x tok) bool { return x.k == tIdent || x.k == tKw || x.k == tNum || x.k == tStr }
	var b strings.Builder
	for i, x := range t {
		if i > 0 {
			p := t[i-1]
			if p.is(",") || p.is(":") || x.is("->") || p.is("->") || wordy(p) && wordy(x) {
				b.WriteByte(' ')
			}
		}
		b.WriteString(x.s)
	}
	return b.String()
}

// guard turns a bug in the analysis into an empty answer instead of a crash
// of the editor (the tests turn it off to see the bug).
var guard = true

// ScopeKind says where pos is: "file" (outside any class or function),
// "class" (in a class body, among its members) or "block" (in a function or
// a block).
func (r *Result) ScopeKind(pos int) string {
	switch r.scopeAt(pos).kind {
	case scModule:
		return "file"
	case scClass:
		return "class"
	}
	return "block"
}
