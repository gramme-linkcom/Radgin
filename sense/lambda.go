package sense

// ---------------------------------------------------------------- the parameter of a lambda

// lambdaFirstArg: the methods that hand each element to a lambda, written
// as the first argument: list.map(x -> ...), v.iter().filter(|x| ...).
var lambdaFirstArg = map[string]bool{
	"map": true, "filter": true, "forEach": true, "find": true, "findIndex": true, "findLast": true, "some": true, "every": true,
	"flatMap": true, "takeWhile": true, "dropWhile": true, "anyMatch": true, "allMatch": true, "noneMatch": true, "peek": true,
	"mapToInt": true, "mapToLong": true, "mapToDouble": true, "removeIf": true, "Select": true, "Where": true, "Any": true,
	"All": true, "First": true, "FirstOrDefault": true, "Last": true, "LastOrDefault": true, "SelectMany": true, "OrderBy": true,
	"OrderByDescending": true, "ThenBy": true, "GroupBy": true, "Count": true, "Sum": true, "Max": true, "Min": true,
	"TakeWhile": true, "SkipWhile": true, "ForEach": true, "Find": true, "FindAll": true, "FindIndex": true, "Exists": true,
	"RemoveAll": true, "for_each": true, "any": true, "all": true, "position": true, "take_while": true, "skip_while": true,
	"filter_map": true, "flat_map": true, "inspect": true, "max_by_key": true, "min_by_key": true, "partition": true,
}

// lambdaPrev: a token after which a lambda's parameter may stand.
func lambdaPrev(p tok) bool {
	return p.k == tPunct && (p.s == "(" || p.s == "," || p.s == "=" || p.s == "?" || p.s == ":" || p.s == "{" || p.s == ";") || p.is("return")
}

// typeLambda gives the parameter y of the lambda that starts at from the
// type of what the lambda is handed: the elements of the thing the method
// is called on (v.iter().map(|x| ..): x is one of v's elements).
func (a *an) typeLambda(y *Sym, from int, outer *Scope) {
	if y == nil || y.val != nil || y.typ != "" {
		return
	}
	t := a.t
	d := 0
	for j := from - 1; j >= 2; j-- {
		switch x := t[j]; {
		case isClose(x):
			d++
		case isOpen(x):
			if d > 0 {
				d--
				continue
			}
			if !x.is("(") || t[j-1].k != tIdent || !lambdaFirstArg[t[j-1].s] || !(t[j-2].is(".") || t[j-2].is("?.")) {
				return
			}
			k := primaryStart(t[:j-2])
			if k >= j-2 {
				return
			}
			y.val, y.valSc, y.loop = compactCopy(t[k:j-2]), outer, true
			return
		case x.is(",") && d == 0, x.k == tNL && d == 0:
			return // not the first argument
		}
	}
}
