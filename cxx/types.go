package cxx

import "strings"

// Type is a parsed type expression such as vector<pair<int, ll>>.
type Type struct {
	Name string // "vector", "long long", "P"; "__arr" for C arrays, "__iter" for iterators
	Args []*Type
	Ptr  int // levels of '*'
}

func (t *Type) String() string {
	if t == nil {
		return ""
	}
	var b strings.Builder
	switch t.Name {
	case "__arr":
		b.WriteString(t.arg(0).String() + "[]")
	case "__iter":
		b.WriteString("iterator")
	default:
		b.WriteString(t.Name)
		if len(t.Args) > 0 {
			b.WriteByte('<')
			for i, a := range t.Args {
				if i > 0 {
					b.WriteString(", ")
				}
				b.WriteString(a.String())
			}
			b.WriteByte('>')
		}
	}
	b.WriteString(strings.Repeat("*", t.Ptr))
	return b.String()
}

func (t *Type) arg(i int) *Type {
	if t == nil || i >= len(t.Args) {
		return nil
	}
	return t.Args[i]
}

var notType = setOf("return if else while for do switch case default break continue goto new delete throw try catch " +
	"using namespace typedef template typename sizeof alignof operator public private protected true false nullptr " +
	"this enum friend virtual explicit static_assert decltype and or not co_return co_await co_yield")

var qualifiers = setOf("const static constexpr inline mutable volatile register struct class extern thread_local typename")

var builtinWords = setOf("unsigned signed short long int char double float bool void wchar_t char8_t char16_t char32_t")

func setOf(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// parseType reads a type at toks[i]. It returns the index after it.
func parseType(toks []tok, i int) (*Type, int, bool) {
	n := len(toks)
	for i < n && toks[i].kind == 'i' && qualifiers[toks[i].s] {
		i++
	}
	if i >= n || toks[i].kind != 'i' || notType[toks[i].s] {
		return nil, i, false
	}
	t := &Type{}
	if builtinWords[toks[i].s] {
		var words []string
		for i < n && toks[i].kind == 'i' && builtinWords[toks[i].s] {
			words = append(words, toks[i].s)
			i++
		}
		t.Name = strings.Join(words, " ")
	} else {
		name := toks[i].s
		i++
		for i+1 < n && toks[i].s == "::" && toks[i+1].kind == 'i' {
			name += "::" + toks[i+1].s
			i += 2
		}
		t.Name = strings.TrimPrefix(name, "std::")
		if i < n && toks[i].s == "<" {
			i++
			for depth := 0; ; depth++ {
				if depth > 8 || i >= n {
					return nil, i, false
				}
				var a *Type
				var ok bool
				if toks[i].kind == 'n' {
					a, i, ok = &Type{Name: toks[i].s}, i+1, true
				} else {
					a, i, ok = parseType(toks, i)
				}
				if !ok || i >= n {
					return nil, i, false
				}
				t.Args = append(t.Args, a)
				if toks[i].s == "," {
					i++
					continue
				}
				if toks[i].s == ">" {
					i++
					break
				}
				return nil, i, false
			}
		}
		// nested names: vector<int>::iterator, map<K, V>::value_type
		for i+1 < n && toks[i].s == "::" && toks[i+1].kind == 'i' {
			var nt *Type
			switch toks[i+1].s {
			case "iterator", "const_iterator", "reverse_iterator", "const_reverse_iterator":
				nt = &Type{Name: "__iter", Args: []*Type{elemOf(t)}}
			case "value_type", "reference", "const_reference":
				nt = elemOf(t)
			case "size_type":
				nt = &Type{Name: "size_t"}
			case "key_type":
				nt = t.arg(0)
			case "mapped_type":
				nt = t.arg(1)
			}
			if nt == nil {
				break
			}
			t = &Type{Name: nt.Name, Args: nt.Args, Ptr: nt.Ptr}
			i += 2
		}
	}
	for i < n {
		switch {
		case toks[i].s == "*":
			t.Ptr++
		case toks[i].s == "&", toks[i].s == "const" && toks[i].kind == 'i':
		default:
			return t, i, true
		}
		i++
	}
	return t, i, true
}

// parseTypeString parses a type written in the member tables.
func parseTypeString(s string) *Type {
	t, _, ok := parseType(lex([]rune(s), -1), 0)
	if !ok {
		return &Type{Name: s}
	}
	return t
}

// subst replaces the placeholder names T, K, V, E with concrete types.
func subst(t *Type, env map[string]*Type) *Type {
	if t == nil {
		return nil
	}
	if r, ok := env[t.Name]; ok && r != nil && len(t.Args) == 0 {
		c := *r
		c.Ptr += t.Ptr
		return &c
	}
	c := &Type{Name: t.Name, Ptr: t.Ptr}
	for _, a := range t.Args {
		c.Args = append(c.Args, subst(a, env))
	}
	return c
}
