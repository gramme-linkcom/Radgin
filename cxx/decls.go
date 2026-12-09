package cxx

// ---------------------------------------------------------------- declarations

type decl struct {
	name     string
	typ      *Type // nil or "auto": infer from init
	init     []tok // initializer (or range) expression for auto
	rangeFor bool  // init is the range of a range-based for
	bind     int   // index inside a structured binding, -1 otherwise
	fn       bool  // a function; typ is its return type
	params   string
	pos      int
}

type structDef struct {
	name    string
	members []decl
	bases   []string
}

type unit struct {
	toks    []tok
	decls   []decl
	structs map[string]*structDef
	aliases map[string]*Type
	src     []rune
}

type frame struct {
	st    *structDef // the struct whose body this brace opened, if any
	paren int
}

func analyze(src []rune, end int) *unit {
	u := &unit{toks: lex(src, end), structs: map[string]*structDef{}, aliases: map[string]*Type{}, src: src}
	ts := u.toks
	stack := []frame{{}}
	var pendingStruct *structDef
	for i := 0; i < len(ts); i++ {
		t := ts[i]
		top := &stack[len(stack)-1]
		switch t.s {
		case "{":
			stack = append(stack, frame{st: pendingStruct})
			pendingStruct = nil
			continue
		case "}":
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
			continue
		case "(":
			top.paren++
		case ")":
			top.paren--
		case ";":
			pendingStruct = nil
		}
		if t.kind != 'i' {
			continue
		}
		if (t.s == "struct" || t.s == "class") && i+1 < len(ts) && ts[i+1].kind == 'i' {
			if sd := u.structHead(i); sd != nil {
				pendingStruct = sd
				continue
			}
		}
		if i > 0 {
			switch ts[i-1].s {
			case ";", "{", "}", "(", ",", ":", ">", ")":
			default:
				continue
			}
		}
		ds := u.tryDecl(i)
		if len(ds) == 0 {
			continue
		}
		if top.st != nil && top.paren == 0 {
			top.st.members = append(top.st.members, ds...)
		} else {
			u.decls = append(u.decls, ds...)
		}
	}
	return u
}

// structHead registers "struct Name [: bases] {" at i and returns it; nil
// for a forward declaration or "struct Name var;".
func (u *unit) structHead(i int) *structDef {
	ts := u.toks
	sd := &structDef{name: ts[i+1].s}
	for j := i + 2; j < len(ts) && j < i+40; j++ {
		switch ts[j].s {
		case "{":
			u.structs[sd.name] = sd
			return sd
		case ";", "(", "=", ")":
			return nil
		case "public", "private", "protected", "virtual", ":", ",", "final":
		default:
			if ts[j].kind == 'i' {
				sd.bases = append(sd.bases, ts[j].s)
			}
		}
	}
	return nil
}

// skipBalanced returns the index after the group opened at ts[i].
func skipBalanced(ts []tok, i int) int {
	open := ts[i].s
	close := map[string]string{"(": ")", "[": "]", "{": "}", "<": ">"}[open]
	d := 0
	for ; i < len(ts); i++ {
		switch ts[i].s {
		case open:
			d++
		case close:
			d--
			if d == 0 {
				return i + 1
			}
		}
	}
	return i
}

// exprEnd finds where an initializer ends: a ',' ';' or unmatched ')' at depth 0.
func exprEnd(ts []tok, i int) int {
	for i < len(ts) {
		switch ts[i].s {
		case "(", "[", "{":
			i = skipBalanced(ts, i)
			continue
		case ",", ";", ")", "}":
			return i
		}
		i++
	}
	return i
}

func (u *unit) tryDecl(i int) []decl {
	ts := u.toks
	n := len(ts)
	switch ts[i].s {
	case "using": // using P = pair<int, int>;
		if i+3 < n && ts[i+1].kind == 'i' && ts[i+2].s == "=" {
			if t, _, ok := parseType(ts, i+3); ok {
				u.aliases[ts[i+1].s] = t
			}
		}
		return nil
	case "typedef": // typedef long long ll;
		if t, j, ok := parseType(ts, i+1); ok && j < n && ts[j].kind == 'i' {
			u.aliases[ts[j].s] = t
		}
		return nil
	}
	t, j, ok := parseType(ts, i)
	if !ok || j >= n {
		return nil
	}
	auto := t.Name == "auto"
	// structured binding: auto [a, b] = ... / : ...
	if auto && ts[j].s == "[" {
		var names []tok
		k := j + 1
		for ; k < n && ts[k].s != "]"; k++ {
			if ts[k].kind == 'i' {
				names = append(names, ts[k])
			}
		}
		if k+1 >= n || (ts[k+1].s != "=" && ts[k+1].s != ":") {
			return nil
		}
		init := ts[k+2 : exprEnd(ts, k+2)]
		var out []decl
		for b, nm := range names {
			out = append(out, decl{name: nm.s, init: init, rangeFor: ts[k+1].s == ":", bind: b, pos: nm.pos})
		}
		return out
	}
	var out []decl
	for {
		if j >= n || ts[j].kind != 'i' || notType[ts[j].s] || qualifiers[ts[j].s] {
			return out
		}
		name := ts[j]
		k := j + 1
		if k >= n {
			return append(out, decl{name: name.s, typ: t, bind: -1, pos: name.pos})
		}
		d := decl{name: name.s, typ: t, bind: -1, pos: name.pos}
		switch ts[k].s {
		case "(":
			m := skipBalanced(ts, k)
			if len(out) == 0 && u.looksLikeFunction(k, m) {
				d.fn = true
				d.params = u.text(k, m)
				return []decl{d}
			}
			if auto {
				d.typ = nil // auto x(expr) is rare; leave unknown
			}
			k = m
		case "[":
			for k < n && ts[k].s == "[" {
				d.typ = &Type{Name: "__arr", Args: []*Type{d.typ}}
				k = skipBalanced(ts, k)
			}
		case "=":
			if auto {
				e := exprEnd(ts, k+1)
				d.typ, d.init = nil, ts[k+1:e]
				k = e
			} else {
				k = exprEnd(ts, k+1)
			}
		case ":": // range-for (or a bit-field, which is harmless)
			if auto {
				d.typ, d.init, d.rangeFor = nil, ts[k+1:exprEnd(ts, k+1)], true
			}
			return append(out, d)
		case "{":
			k = skipBalanced(ts, k)
		case ";", ",", ")":
		default:
			return out
		}
		out = append(out, d)
		if k >= n || ts[k].s != "," {
			return out
		}
		// int a, *b, c[10];
		j = k + 1
		for j < n && (ts[j].s == "*" || ts[j].s == "&") {
			j++
		}
		if j+1 < n && ts[j].kind == 'i' {
			if _, jj, ok := parseType(ts, j); ok && jj < n && ts[jj].kind == 'i' {
				return out // a new parameter "int a, int b", scanned on its own
			}
		}
	}
}

// looksLikeFunction decides whether name(...) at ts[open:close] declares a
// function rather than constructing a variable.
func (u *unit) looksLikeFunction(open, close int) bool {
	ts := u.toks
	after := ""
	if close < len(ts) {
		after = ts[close].s
	}
	switch after {
	case "{", "const", "->", "noexcept", "override", ";":
	default:
		return false
	}
	if close == open+2 { // ()
		return after != ";"
	}
	t, j, ok := parseType(ts, open+1)
	if !ok || j >= len(ts) {
		return false
	}
	if ts[j].kind == 'i' { // int x
		return true
	}
	if ts[j].s == "," || ts[j].s == ")" { // int f(int, int)
		return builtinWords[t.Name] || isStdType(t.Name) || u.structs[t.Name] != nil || u.aliases[t.Name] != nil
	}
	return false
}

func (u *unit) text(from, to int) string {
	if from >= len(u.toks) {
		return ""
	}
	a := u.toks[from].pos
	b := len(u.src)
	if to < len(u.toks) {
		b = u.toks[to].pos
	} else if to > 0 {
		last := u.toks[to-1]
		b = last.pos + len([]rune(last.s))
	}
	if b > len(u.src) {
		b = len(u.src)
	}
	return collapse(string(u.src[a:b]))
}

func collapse(s string) string {
	out := make([]rune, 0, len(s))
	sp := false
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			sp = true
			continue
		}
		if sp && len(out) > 0 {
			out = append(out, ' ')
		}
		sp = false
		out = append(out, r)
	}
	return string(out)
}
