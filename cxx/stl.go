package cxx

// member is one completable member of a type.
type member struct {
	name      string
	params    string // "" for a field; "()" etc. for methods
	ret       *Type
	method    bool
	overloads []overload // standard-library methods: every signature
}

// elemOf is what iterating over t yields.
func elemOf(t *Type) *Type {
	if t == nil {
		return nil
	}
	switch t.Name {
	case "string":
		return &Type{Name: "char"}
	case "bitset":
		return &Type{Name: "bool"}
	case "map", "multimap", "unordered_map", "unordered_multimap":
		return &Type{Name: "pair", Args: []*Type{t.arg(0), t.arg(1)}}
	case "__iter", "__arr", "vector", "deque", "list", "set", "multiset", "unordered_set", "unordered_multiset",
		"array", "priority_queue", "queue", "stack", "valarray", "span", "optional":
		return t.arg(0)
	}
	return nil
}

// indexOf is the type of t[i].
func indexOf(t *Type) *Type {
	if t == nil {
		return nil
	}
	if t.Ptr > 0 {
		c := *t
		c.Ptr--
		return &c
	}
	switch t.Name {
	case "map", "unordered_map":
		return t.arg(1)
	case "vector", "deque", "array", "string", "bitset", "__arr", "valarray", "span":
		return elemOf(t)
	}
	return nil
}

func envFor(t *Type) map[string]*Type {
	e := elemOf(t)
	env := map[string]*Type{"T": e, "E": e, "self": t, "iter": {Name: "__iter", Args: []*Type{e}}}
	switch t.Name {
	case "map", "multimap", "unordered_map", "unordered_multimap":
		env["K"], env["V"] = t.arg(0), t.arg(1)
	case "pair":
		env["T"], env["V"] = t.arg(0), t.arg(1)
	}
	return env
}
