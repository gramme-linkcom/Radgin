package cxx

import (
	"regexp"
	"sort"
	"strings"
)

// ---------------------------------------------------------------- type inference

const maxDepth = 6

// norm expands aliases at the top of t.
func (u *unit) norm(t *Type) *Type {
	for k := 0; t != nil && k < maxDepth; k++ {
		a, ok := u.aliases[t.Name]
		if !ok || len(t.Args) > 0 {
			break
		}
		c := *a
		c.Ptr += t.Ptr
		t = &c
	}
	return t
}

// lookup finds the declaration of name nearest before pos.
func (u *unit) lookup(name string, pos int) *decl {
	var best *decl
	for i := range u.decls {
		d := &u.decls[i]
		if d.name != name {
			continue
		}
		if d.pos < pos && (best == nil || best.pos > pos || d.pos > best.pos) {
			best = d
		} else if best == nil {
			best = d
		}
	}
	return best
}

func (u *unit) typeOf(d *decl, depth int) *Type {
	if d == nil || depth > maxDepth {
		return nil
	}
	if d.typ != nil && d.typ.Name != "auto" {
		return u.norm(d.typ)
	}
	if len(d.init) == 0 {
		return nil
	}
	t := u.norm(u.exprType(d.init, d.pos, depth+1))
	if d.rangeFor {
		t = u.norm(elemOf(t))
	}
	if d.bind >= 0 && t != nil {
		switch t.Name {
		case "pair", "tuple", "array":
			if t.Name == "array" {
				return u.norm(t.arg(0))
			}
			return u.norm(t.arg(d.bind))
		}
		return nil
	}
	return t
}

// memberType is the type of t.name (or t.name(...)).
func (u *unit) memberType(t *Type, name string, depth int) *Type {
	for _, m := range u.members(t, depth) {
		if m.name == name {
			return m.ret
		}
	}
	return nil
}

// exprType infers the type of a postfix expression like a[i].first or
// it->second or uf.find(x).
func (u *unit) exprType(ts []tok, pos, depth int) *Type {
	if depth > maxDepth || len(ts) == 0 {
		return nil
	}
	derefs := 0
	for len(ts) > 0 && (ts[0].s == "*" || ts[0].s == "&") {
		if ts[0].s == "*" {
			derefs++
		}
		ts = ts[1:]
	}
	if len(ts) == 0 {
		return nil
	}
	var t *Type
	i := 0
	switch {
	case ts[0].s == "(":
		e := skipBalanced(ts, 0)
		t = u.exprType(ts[1:e-1], pos, depth+1)
		i = e
	case ts[0].kind == 'i':
		name := ts[0].s
		i = 1
		for i+1 < len(ts) && ts[i].s == "::" && ts[i+1].kind == 'i' {
			name = ts[i+1].s // std::x -> x
			i += 2
		}
		switch {
		case u.structs[name] != nil || u.aliases[name] != nil || isStdType(name):
			// P{1, 2} / vector<int>(n): a constructed value
			ct, j, ok := parseType(ts, 0)
			if ok {
				t, i = u.norm(ct), j
				if i < len(ts) && (ts[i].s == "(" || ts[i].s == "{") {
					i = skipBalanced(ts, i)
				}
			}
		default:
			d := u.lookup(name, pos)
			if d == nil {
				if i < len(ts) && ts[i].s == "(" {
					e := skipBalanced(ts, i)
					t = u.stdCallType(name, ts[i+1:max(i+1, e-1)], pos, depth)
					i = e
				}
				if t == nil {
					return nil
				}
				break
			}
			t = u.typeOf(d, depth+1)
			if d.fn && i < len(ts) && ts[i].s == "(" {
				i = skipBalanced(ts, i)
			}
		}
	default:
		return nil
	}
	for i < len(ts) && t != nil {
		switch ts[i].s {
		case "[":
			t = u.norm(indexOf(t))
			i = skipBalanced(ts, i)
		case ".", "->":
			if ts[i].s == "->" {
				t = u.deref(t)
			}
			if i+1 >= len(ts) || ts[i+1].kind != 'i' {
				return nil
			}
			t = u.norm(u.memberType(t, ts[i+1].s, depth+1))
			i += 2
			if i < len(ts) && ts[i].s == "(" {
				i = skipBalanced(ts, i)
			}
		default:
			return nil // an operator: give up
		}
	}
	for ; derefs > 0 && t != nil; derefs-- {
		t = u.deref(t)
	}
	return t
}

// stdCallType is the type of a call to a standard function such as
// lower_bound(v.begin(), v.end(), x) or max(a, b): its result type, with
// the template parameter taken from the first argument.
func (u *unit) stdCallType(name string, args []tok, pos, depth int) *Type {
	loadStd()
	es := stdFuncs[name]
	if len(es) == 0 {
		return nil
	}
	parts := splitToks(args)
	argT := func(k int) *Type {
		if k < len(parts) {
			return u.norm(u.exprType(parts[k], pos, depth+1))
		}
		return nil
	}
	switch name {
	case "make_pair":
		a, b := argT(0), argT(1)
		if a == nil || b == nil {
			return nil
		}
		return &Type{Name: "pair", Args: []*Type{a, b}}
	}
	if es[0].K == 7 || es[0].K == 22 {
		return nil
	}
	os := make([]overload, len(es))
	for i, e := range es {
		os[i] = overload{e.P, e.R}
	}
	ret := os[primary(os)].ret
	if ret == "" {
		return nil
	}
	t := parseTypeString(ret)
	if strings.Contains(ret, "T") || strings.Contains(ret, "It") {
		a := argT(0)
		if a == nil {
			return nil
		}
		t = subst(t, map[string]*Type{"T": a, "It": a})
	}
	return t
}

// splitToks splits call arguments at top-level commas.
func splitToks(ts []tok) [][]tok {
	if len(ts) == 0 {
		return nil
	}
	var out [][]tok
	d, last := 0, 0
	for i, t := range ts {
		switch t.s {
		case "(", "[", "{":
			d++
		case ")", "]", "}":
			d--
		case ",":
			if d == 0 {
				out = append(out, ts[last:i])
				last = i + 1
			}
		}
	}
	return append(out, ts[last:])
}

func (u *unit) deref(t *Type) *Type {
	t = u.norm(t)
	if t == nil {
		return nil
	}
	if t.Ptr > 0 {
		c := *t
		c.Ptr--
		return u.norm(&c)
	}
	if t.Name == "__iter" || t.Name == "optional" || t.Name == "unique_ptr" || t.Name == "shared_ptr" {
		return u.norm(t.arg(0))
	}
	return nil
}

// members lists what can follow "x." for a value of type t.
func (u *unit) members(t *Type, depth int) []member {
	t = u.norm(t)
	if t == nil || t.Ptr > 0 || depth > maxDepth {
		return nil
	}
	if tab := stdMembers(t.Name); tab != nil {
		env := envFor(t)
		out := make([]member, len(tab))
		for i, m := range tab {
			m.ret = subst(m.ret, env)
			m.params = substText(m.params, env)
			if len(m.overloads) > 0 {
				os := make([]overload, len(m.overloads))
				for k, o := range m.overloads {
					os[k] = overload{substText(o.params, env), substText(o.ret, env)}
				}
				m.overloads = os
			}
			out[i] = m
		}
		return out
	}
	sd := u.structs[t.Name]
	if sd == nil {
		return nil
	}
	var out []member
	seen := map[string]bool{}
	for _, d := range sd.members {
		if seen[d.name] {
			continue
		}
		seen[d.name] = true
		m := member{name: d.name, ret: d.typ, method: d.fn, params: d.params}
		if d.typ == nil || d.typ.Name == "auto" {
			m.ret = u.typeOf(&d, depth+1)
		}
		out = append(out, m)
	}
	for _, b := range sd.bases {
		if b != sd.name {
			out = append(out, u.members(&Type{Name: b}, depth+1)...)
		}
	}
	return out
}

var placeholder = regexp.MustCompile(`\b(T|K|V|E|self|iter)\b`)

func substText(s string, env map[string]*Type) string {
	return placeholder.ReplaceAllStringFunc(s, func(w string) string {
		if t := env[w]; t != nil {
			if w == "iter" {
				return "iterator"
			}
			return t.String()
		}
		return w
	})
}

// ---------------------------------------------------------------- public API

type Kind int

const (
	KVar Kind = iota
	KFunc
	KField
	KMethod
	KType
)

// Item is one completion candidate. Insert is snippet text: ${name} marks
// a field to fill in, ${} where the caret ends up.
type Item struct {
	Label, Detail, Insert string
	Kind                  Kind
}

// MemberContext reports whether the identifier starting at pos follows
// "." or "->", and where that operator starts.
func MemberContext(src []rune, pos int) (op int, ok bool) {
	if pos >= 1 && src[pos-1] == '.' {
		if pos >= 2 && src[pos-2] >= '0' && src[pos-2] <= '9' {
			return 0, false // 3.14
		}
		return pos - 1, true
	}
	if pos >= 2 && src[pos-1] == '>' && src[pos-2] == '-' {
		return pos - 2, true
	}
	return 0, false
}

// Members completes after "x." / "x->": pos is where the member name starts.
// ok is false when the receiver's type could not be worked out.
func Members(src []rune, pos int) (items []Item, ok bool) {
	op, isMember := MemberContext(src, pos)
	if !isMember {
		return nil, false
	}
	u := analyze(src, -1)
	t := u.receiver(lex(src, op), src[op] == '-', op)
	ms := u.members(t, 0)
	if len(ms) == 0 {
		return nil, false
	}
	for _, m := range ms {
		items = append(items, memberItem(m))
	}
	return items, true
}

func memberItem(m member) Item {
	ret := ""
	if m.ret != nil {
		ret = m.ret.String()
	}
	if !m.method {
		return Item{Label: m.name, Detail: ret, Insert: m.name, Kind: KField}
	}
	detail := fnDetail(m.params, ret, max(1, len(m.overloads)))
	return Item{Label: m.name, Detail: detail, Insert: CallSnippet(m.name, m.params), Kind: KMethod}
}

// CallSnippet turns name and "(const T &x, int k)" into "name(${x}, ${k})${}".
func CallSnippet(name, params string) string {
	p := strings.TrimSpace(params)
	if i := strings.LastIndexByte(p, ')'); i >= 0 {
		p = p[:i]
	}
	p = strings.TrimPrefix(p, "(")
	if strings.TrimSpace(p) == "" || strings.TrimSpace(p) == "void" {
		return name + "()"
	}
	var fields []string
	required := false
	for k, part := range splitTop(p) {
		defaulted := false
		if eq := strings.IndexByte(part, '='); eq >= 0 {
			part, defaulted = part[:eq], true
		}
		if defaulted && required {
			break // stop at the first defaulted parameter
		}
		required = required || !defaulted
		arg := paramName(part)
		if arg == "" {
			arg = "a" + string(rune('1'+k))
		}
		fields = append(fields, "${"+arg+"}")
	}
	return name + "(" + strings.Join(fields, ", ") + ")${}"
}

// paramName is the name in a parameter like "const T &x" or "Args &&args...",
// or "" when only a type is written ("It", "const T &").
func paramName(part string) string {
	var ts []tok
	for _, t := range lex([]rune(part), -1) {
		if t.s != "..." && t.s != "." && !(t.kind == 'i' && qualifiers[t.s]) {
			ts = append(ts, t)
		}
	}
	if len(ts) < 2 {
		return ""
	}
	last := ts[len(ts)-1]
	if last.kind != 'i' || builtinWords[last.s] {
		return ""
	}
	return last.s
}

func splitTop(s string) []string {
	var out []string
	d, last := 0, 0
	for i, r := range s {
		switch r {
		case '<', '(', '[', '{':
			d++
		case '>', ')', ']', '}':
			d--
		case ',':
			if d == 0 {
				out = append(out, s[last:i])
				last = i + 1
			}
		}
	}
	return append(out, s[last:])
}

// Idents lists the names declared in src (variables, functions, structs,
// aliases), the one nearest before pos first when a name repeats.
func Idents(src []rune, pos int) []Item {
	u := analyze(src, -1)
	type cand struct {
		it   Item
		dist int
	}
	best := map[string]cand{}
	add := func(name string, it Item, at int) {
		if name == "" || (at <= pos && pos <= at+len([]rune(name))) {
			return // the word being typed
		}
		dist := pos - at
		if dist < 0 {
			dist = 1 << 30
		}
		if c, ok := best[name]; !ok || dist < c.dist {
			best[name] = cand{it, dist}
		}
	}
	for i := range u.decls {
		d := &u.decls[i]
		if d.fn {
			ret := ""
			if d.typ != nil {
				ret = " → " + d.typ.String()
			}
			add(d.name, Item{Label: d.name, Detail: d.params + ret, Insert: CallSnippet(d.name, d.params), Kind: KFunc}, d.pos)
			continue
		}
		detail := ""
		if t := u.typeOf(d, 0); t != nil {
			detail = t.String()
		}
		add(d.name, Item{Label: d.name, Detail: detail, Insert: d.name, Kind: KVar}, d.pos)
	}
	for name := range u.structs {
		add(name, Item{Label: name, Detail: "struct", Insert: name, Kind: KType}, -1)
	}
	for name, t := range u.aliases {
		add(name, Item{Label: name, Detail: "= " + t.String(), Insert: name, Kind: KType}, -1)
	}
	out := make([]cand, 0, len(best))
	for _, c := range best {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].dist != out[j].dist {
			return out[i].dist < out[j].dist
		}
		return out[i].it.Label < out[j].it.Label
	})
	items := make([]Item, len(out))
	for i, c := range out {
		items[i] = c.it
	}
	return items
}
