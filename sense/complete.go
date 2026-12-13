package sense

import (
	"sort"
	"strings"
)

// Item is a completion candidate.
type Item struct {
	Label, Detail string
	Kind          SymKind
}

// matches: label starts with prefix, ignoring case.
func matches(label, prefix string) bool {
	if strings.HasPrefix(label, prefix) {
		return true
	}
	return len(label) >= len(prefix) && strings.EqualFold(label[:len(prefix)], prefix)
}

type collector struct {
	prefix string
	seen   map[string]bool
	exact  []Item // the case matches
	other  []Item
}

func newCollector(prefix string) *collector {
	return &collector{prefix: prefix, seen: map[string]bool{prefix: true}}
}

func (c *collector) add(it Item) {
	if c.seen[it.Label] || !matches(it.Label, c.prefix) {
		return
	}
	// __dunder__ names only when asked for
	if strings.HasPrefix(it.Label, "__") && !strings.HasPrefix(c.prefix, "_") {
		return
	}
	c.seen[it.Label] = true
	if strings.HasPrefix(it.Label, c.prefix) {
		c.exact = append(c.exact, it)
	} else {
		c.other = append(c.other, it)
	}
}

func (c *collector) items() []Item { return append(c.exact, c.other...) }

func (c *collector) section(name string) {
	for _, s := range typeChain(name) {
		for _, e := range sec(s).entries {
			c.add(Item{e.name, e.detail(), e.kind})
		}
	}
}

// Complete lists the names that may be typed at pos, where prefix (the
// start of a name) ends: the file's names visible there, innermost first,
// then the language's builtins and keywords.
func (r *Result) Complete(src []rune, pos int, prefix string) (items []Item) {
	if guard {
		defer func() {
			if recover() != nil {
				items = nil
			}
		}()
	}
	start := pos - len([]rune(prefix))
	c := newCollector(prefix)
	r.useNow()
	if r.sp.Name == "C#" {
		if items, ok := nativeItems(src, start, c); ok { // DllImport: the names a native DLL exports
			return items
		}
		if name, ok := usingName(lineBefore(src, start)); ok && name == "" { // "using Sys|": the first part of a namespace
			for _, it := range nsItems("") {
				c.add(it)
			}
			return c.items()
		}
	}
	if r.sp.fam == famPy {
		if items, ok := r.importItems(src, start, c); ok {
			return items
		}
	}
	sc := r.scopeAt(start)
	for s := sc; s != nil; s = s.parent {
		if s.kind == scClass && s != sc && r.sp.fam == famPy {
			continue
		}
		for _, y := range s.order {
			if y.Pos != start { // not the name being typed
				c.add(Item{y.Name, y.Detail, y.Kind})
			}
		}
	}
	for _, d := range r.sp.dict {
		c.section(d + " " + globalSec(r.sp))
	}
	if r.sp.Name == "C#" && extActive() { // the types of the project's assemblies
		eachGlobalItem(r.usings, c.add)
	}
	kws := make([]string, 0, len(r.sp.keywords))
	for k := range r.sp.keywords {
		kws = append(kws, k)
	}
	sort.Strings(kws)
	for _, k := range kws {
		c.add(Item{Label: k, Kind: KKeyword})
	}
	return c.items()
}

// importItems: after "import" a module, after "from m import" its members.
func (r *Result) importItems(src []rune, start int, c *collector) ([]Item, bool) {
	ls := start
	for ls > 0 && src[ls-1] != '\n' {
		ls--
	}
	line := strings.TrimLeft(string(src[ls:start]), " \t")
	f := strings.Fields(line)
	switch {
	case len(f) >= 1 && f[0] == "import", len(f) == 1 && f[0] == "from":
		mods := []string{}
		for name := range sectionsWithPrefix("py mod ") {
			mods = append(mods, name)
		}
		sort.Strings(mods)
		for _, m := range mods {
			c.add(Item{Label: m, Kind: KModule})
		}
		return c.items(), true
	case len(f) >= 3 && f[0] == "from" && f[2] == "import":
		c.section("py mod " + f[1])
		return c.items(), true
	}
	return nil, false
}

func sectionsWithPrefix(p string) map[string]bool {
	m := map[string]bool{}
	for _, name := range sectionNames(p) {
		m[strings.TrimPrefix(name, p)] = true
	}
	return m
}

// Members lists what may follow the '.' at dot. ok is false when what is
// before it is not known (the list is then the names seen after dots).
func (r *Result) Members(src []rune, dot int, prefix string) (items []Item, ok bool) {
	if guard {
		defer func() {
			if recover() != nil {
				items, ok = nil, false
			}
		}()
	}
	if dot <= 0 || dot > len(src) {
		return nil, false
	}
	r.useNow()
	ls := dot
	for ls > 0 && src[ls-1] != '\n' {
		ls--
	}
	if r.sp.Name == "C#" {
		if name, ok := usingName(string(src[ls:dot])); ok && name != "" { // "using System.|": what follows a namespace
			c := newCollector(prefix)
			for _, it := range nsItems(name) {
				c.add(it)
			}
			return c.items(), true
		}
	}
	t := lex(r.sp, src[ls:dot], false).toks
	for len(t) > 0 && t[len(t)-1].k == tNL {
		t = t[:len(t)-1]
	}
	k := primaryStart(t)
	if k >= len(t) {
		return r.attrItems(prefix), false
	}
	typ, cls := r.infer(t[k:], r.scopeAt(dot), 0)
	c := newCollector(prefix)
	switch {
	case cls != nil:
		for _, y := range r.members(cls) {
			d := y.Detail
			if d == "" && y.Kind == KField && y.typ != "" {
				d = typeLabel(y.typ) // not kept for every field: made when shown
			}
			c.add(Item{y.Name, d, y.Kind})
		}
		for _, b := range r.outerBases(cls) {
			for _, s := range r.sections("t:" + b) {
				c.section(s)
			}
		}
		if cls.classForm() == "enum" { // name(), ordinal(), values() ...
			for _, s := range r.sections("t:Enum") {
				c.section(s)
			}
		}
		var attrs []*Sym
		for _, k := range r.chain(cls) {
			for _, y := range k.attrs {
				attrs = append(attrs, y)
			}
		}
		sort.Slice(attrs, func(i, j int) bool { return attrs[i].Pos < attrs[j].Pos })
		for _, y := range attrs {
			c.add(Item{Label: y.Name, Kind: KField})
		}
	case typ != "":
		if strings.HasPrefix(typ, "mod:") && len(r.sp.dict) > 0 {
			sub := r.sp.dict[0] + " mod " + typ[4:] + "."
			for name := range sectionsWithPrefix(sub) {
				c.add(Item{Label: name, Kind: KModule})
			}
		}
		for _, s := range r.sections(typ) {
			c.section(s)
		}
	default:
		return r.attrItems(prefix), false
	}
	return c.items(), true
}

func (r *Result) attrItems(prefix string) []Item {
	c := newCollector(prefix)
	names := make([]string, 0, len(r.attrs))
	for a := range r.attrs {
		names = append(names, a)
	}
	sort.Strings(names)
	for _, a := range names {
		c.add(Item{Label: a, Kind: KField})
	}
	return c.items()
}

// primaryStart: where the expression ending t starts (a name with the
// .names, calls and indexes after it).
func primaryStart(t []tok) int {
	i := len(t) - 1
	for i >= 0 {
		x := t[i]
		switch {
		case x.is("!") && i > 0 && (isClose(t[i-1]) || t[i-1].k == tIdent): // TypeScript: st.pop()!.
			i--
			continue
		case isClose(x):
			d, j := 0, i
			for ; j >= 0; j-- {
				if isClose(t[j]) {
					d++
				} else if isOpen(t[j]) {
					if d--; d == 0 {
						break
					}
				}
			}
			if j < 0 {
				return i + 1
			}
			i = j
			if x.s == ")" && i > 0 && (t[i-1].is(">") || t[i-1].is(">>")) { // obj.Get<Foo>(): back over the type arguments
				if p := angleStart(t, i-1); p > 0 && t[p-1].k == tIdent {
					i = p - 1
					continue
				}
			}
			if x.s != "}" && i > 0 && (t[i-1].k == tIdent || t[i-1].is("this") || t[i-1].is("self") || isClose(t[i-1])) {
				i--
				continue
			}
			return i
		case x.k == tIdent || x.k == tStr || x.k == tNum || x.is("this") || x.is("self"):
			if i > 0 && (t[i-1].is(".") || t[i-1].is("?.") || t[i-1].is("::")) {
				i -= 2
				continue
			}
			if i > 0 && t[i-1].is("new") {
				return i - 1
			}
			return i
		default:
			return i + 1
		}
	}
	return 0
}

// angleStart: the index of the '<' that the '>' (or '>>') at t[i] closes, when
// only a type stands between them; -1 otherwise.
func angleStart(t []tok, i int) int {
	d := 0
	for j := i; j >= 0; j-- {
		switch x := t[j]; {
		case x.is(">"):
			d++
		case x.is(">>"):
			d += 2
		case x.is("<"):
			if d--; d == 0 {
				return j
			}
		case x.k == tIdent || x.is(",") || x.is(".") || x.is("[") || x.is("]") || x.is("?") || x.is("*"):
		default:
			return -1
		}
	}
	return -1
}

// lineBefore: the text of the line up to pos.
func lineBefore(src []rune, pos int) string {
	ls := min(pos, len(src))
	for ls > 0 && src[ls-1] != '\n' {
		ls--
	}
	return string(src[ls:min(pos, len(src))])
}

// useNow makes this file's usings the ones names are read under.
func (r *Result) useNow() {
	if r.sp.Name == "C#" {
		setUsings(r.usings)
	}
}
