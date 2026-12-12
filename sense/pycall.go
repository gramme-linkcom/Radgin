package sense

// ---------------------------------------------------------------- Python: what a builtin gives for what it is given

// pyElem: what a loop over the expression would give.
func (r *Result) pyElem(it []tok, sc *Scope, depth int) string {
	t, c := r.infer(it, sc, depth+1)
	et, ec := r.element(t, c, depth+1, false)
	if et == "" && ec != nil && ec.className() != "" {
		et = mkTyp(ec.className())
	}
	return et
}

// pyCall: the type a call of a builtin or a collections class gives when it
// depends on its arguments (sorted(a) is a list of what a holds); "" when
// the dictionary says all there is to say.
func (r *Result) pyCall(name string, args []tok, sc *Scope, depth int) string {
	var items [][]tok // the positional arguments
	for _, it := range splitBrackets(args) {
		if len(it) > 0 && indexTop(it, "=") < 0 {
			items = append(items, it)
		}
	}
	if len(items) == 0 {
		return ""
	}
	switch name {
	case "sorted", "list", "reversed":
		return mkTyp("list", r.pyElem(items[0], sc, depth))
	case "set", "frozenset":
		return mkTyp("set", r.pyElem(items[0], sc, depth))
	case "tuple":
		return mkTyp("tuple", r.pyElem(items[0], sc, depth))
	case "deque", "Counter":
		return mkTyp(name, r.pyElem(items[0], sc, depth))
	case "max", "min":
		if len(items) == 1 {
			return r.pyElem(items[0], sc, depth)
		}
		t, _ := r.infer(items[0], sc, depth+1)
		return t
	case "enumerate":
		return mkTyp("list", mkTyp("tuple", "t:int", r.pyElem(items[0], sc, depth)))
	case "zip":
		var parts []string
		for _, it := range items {
			parts = append(parts, r.pyElem(it, sc, depth))
		}
		return mkTyp("list", mkTyp("tuple", parts...))
	case "map":
		if len(items) >= 2 && len(items[0]) == 1 && items[0][0].k == tIdent {
			switch f := items[0][0].s; f {
			case "int", "float", "str", "bool":
				return mkTyp("list", "t:"+f)
			}
		}
		return "t:list"
	case "filter":
		if len(items) >= 2 {
			return mkTyp("list", r.pyElem(items[1], sc, depth))
		}
	case "defaultdict":
		if len(items[0]) == 1 && items[0][0].k == tIdent {
			switch f := items[0][0].s; f {
			case "list", "set", "dict", "int", "str", "float", "deque", "tuple":
				return "t:defaultdict<," + "t:" + f + ">" // the keys are not known
			}
		}
	}
	return ""
}
