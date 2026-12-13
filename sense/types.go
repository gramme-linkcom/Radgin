package sense

import (
	"strconv"
	"strings"
)

// ---------------------------------------------------------------- types with arguments
//
// A type is "t:Name", and when the written type has arguments they follow in
// <>, each one a type itself: "t:List<t:Cat>", "t:map<t:String,t:Cat>",
// "t:array<t:int>". The dictionary writes what a method returns in plain
// words, with $0 $1 for the receiver's arguments: "get(i) -> $0" on a List
// returns its first argument, "keySet() -> Set<$0>" a Set of it.

// typBase is the type without its arguments ("t:List<t:Cat>" -> "t:List").
func typBase(typ string) string {
	if i := strings.IndexByte(typ, '<'); i >= 0 {
		return typ[:i]
	}
	return typ
}

// typArgs are the arguments of a type, outermost only; nil without any.
func typArgs(typ string) []string {
	i := strings.IndexByte(typ, '<')
	if i < 0 || !strings.HasSuffix(typ, ">") {
		return nil
	}
	return splitTypes(typ[i+1:len(typ)-1], ',')
}

// splitTypes splits s at sep, not inside <>.
func splitTypes(s string, sep byte) []string {
	var out []string
	d, from := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '<':
			d++
		case '>':
			d--
		case sep:
			if d == 0 {
				out = append(out, s[from:i])
				from = i + 1
			}
		}
	}
	return append(out, s[from:])
}

// mkTyp builds "t:name<args>"; an empty name makes an unknown type.
func mkTyp(name string, args ...string) string {
	if name == "" {
		return ""
	}
	for len(args) > 0 && args[len(args)-1] == "" { // nothing known of the last ones
		args = args[:len(args)-1]
	}
	if len(args) == 0 {
		return "t:" + name
	}
	return "t:" + name + "<" + strings.Join(args, ",") + ">"
}

// arg is the n-th argument of typ, "" when there is none.
func typArg(typ string, n int) string {
	if a := typArgs(typ); n < len(a) {
		return a[n]
	}
	return ""
}

// fromPlain reads a type the dictionary writes in plain words ("List<$0>",
// "Map.Entry<$0,$1>", "$1") with args standing for $0 $1 ...
func fromPlain(s string, args []string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if s[0] == '$' && len(s) == 2 && s[1] >= '0' && s[1] <= '9' {
		if n := int(s[1] - '0'); n < len(args) {
			return args[n]
		}
		return ""
	}
	i := strings.IndexByte(s, '<')
	if i < 0 || !strings.HasSuffix(s, ">") {
		return "t:" + s
	}
	var in []string
	for _, p := range splitTypes(s[i+1:len(s)-1], ',') {
		in = append(in, fromPlain(p, args))
	}
	return mkTyp(s[:i], in...)
}

// substRet turns the return type e.ret of a dictionary entry into one
// without markers, for the receiver's typ. Plain names pass through.
func substRet(ret string, recv string) string {
	if !strings.ContainsAny(ret, "$<") {
		return ret
	}
	return strings.TrimPrefix(fromPlain(ret, typArgs(recv)), "t:")
}

// typeLabel is a type as people write it ("List<Cat>").
func typeLabel(typ string) string {
	return strings.ReplaceAll(typ, "t:", "")
}

// ---------------------------------------------------------------- reading a written type

// tparse reads a written type from tokens. half is set when the current
// token is a ">>" of which one ">" is used.
type tparse struct {
	t    []tok
	i    int
	half bool
	fam  int
	self string // what "Self" stands for (Rust)
}

func (p *tparse) cur() tok {
	if p.i < len(p.t) {
		return p.t[p.i]
	}
	return tok{k: tNL}
}

// close consumes one ">" (also half a ">>").
func (p *tparse) close() bool {
	switch c := p.cur(); {
	case c.is(">") && !p.half:
		p.i++
		return true
	case c.is(">>"):
		if p.half {
			p.i++
			p.half = false
		} else {
			p.half = true
		}
		return true
	}
	return false
}

// typeAt reads the type that starts at t[i] in the language family fam;
// it gives the type ("" when it is not one) and the index after it.
func typeAt(fam int, t []tok, i int, self string) (string, int) {
	p := &tparse{t: t, i: i, fam: fam, self: self}
	typ := p.typ(0)
	if p.half {
		p.i++
	}
	return typ, p.i
}

func (p *tparse) typ(depth int) string {
	if depth > 6 {
		return ""
	}
	switch p.fam {
	case famGo:
		return p.goTyp(depth)
	case famRust:
		return p.rustTyp(depth)
	case famJS:
		return p.tsTyp(depth)
	case famPy:
		return p.pyTyp(depth)
	}
	return p.cTyp(depth)
}

// args reads "<A, B>" (after the '<') up to the closing '>'.
func (p *tparse) args(depth int) []string {
	var out []string
	for p.i < len(p.t) {
		out = append(out, p.typ(depth+1))
		switch {
		case p.cur().is(","):
			p.i++
			continue
		case p.close():
			return out
		}
		// something else (a lifetime, a bound): skip to the next ',' or '>'
		for p.i < len(p.t) && !p.cur().is(",") && !p.cur().is(">") && !p.cur().is(">>") && p.cur().k != tNL {
			p.i++
		}
		if p.cur().is(",") {
			p.i++
			continue
		}
		p.close()
		return out
	}
	return out
}

// qualified reads "a.b.C" and gives the last name (the package is not a
// part of the dictionary's names, the outer class of a nested one is).
func (p *tparse) qualified(sep string) string {
	name := ""
	for p.i < len(p.t) {
		c := p.cur()
		if c.k != tIdent && c.k != tKw {
			break
		}
		if name != "" && name[len(name)-1] != '.' {
			break
		}
		name += c.s
		p.i++
		if p.cur().is(sep) && p.i+1 < len(p.t) && (p.t[p.i+1].k == tIdent || p.t[p.i+1].k == tKw) {
			name += "."
			p.i++
			continue
		}
		break
	}
	// drop the leading packages and namespaces ("java.util.List" -> "List",
	// "System.Text.StringBuilder" -> "StringBuilder")
	for {
		d := strings.IndexByte(name, '.')
		if d <= 0 || !(name[0] >= 'a' && name[0] <= 'z' || csNamespace[name[:d]]) {
			break
		}
		name = name[d+1:]
	}
	return name
}

// ---- Java, C#, Kotlin

func (p *tparse) cTyp(depth int) string {
	c := p.cur()
	if c.is("?") { // a wildcard: List<? extends Cat>
		p.i++
		if p.cur().is("extends") || p.cur().is("super") {
			p.i++
			return p.cTyp(depth + 1)
		}
		return ""
	}
	if c.k != tIdent && c.k != tKw {
		return ""
	}
	if c.k == tKw && !cTypeKw[c.s] {
		return ""
	}
	name := p.qualified(".")
	switch name {
	case "var", "val", "dynamic", "auto", "void", "":
		name = ""
	case "string":
		name = "String"
	}
	var args []string
	if p.cur().is("<") {
		p.i++
		args = p.args(depth)
	}
	typ := mkTyp(name, args...)
	for {
		switch {
		case p.cur().is("?"): // C# int?
			p.i++
		case p.cur().is("[") && p.i+1 < len(p.t) && p.t[p.i+1].is("]"):
			p.i += 2
			typ = mkTyp("array", typ)
		case p.cur().is("[") && p.i+2 < len(p.t) && p.t[p.i+1].is(","): // C# int[,]
			p.i = match(p.t, p.i) + 1
			typ = mkTyp("array", typ)
		case p.cur().is("..."):
			p.i++
			typ = mkTyp("array", typ)
		default:
			return typ
		}
	}
}

// ---- Go

func (p *tparse) goTyp(depth int) string {
	c := p.cur()
	switch {
	case c.is("*") || c.is("&"):
		p.i++
		return p.goTyp(depth + 1)
	case c.is("["):
		k := match(p.t, p.i)
		p.i = k + 1
		return mkTyp("array", p.goTyp(depth+1))
	case c.is("..."):
		p.i++
		return mkTyp("array", p.goTyp(depth+1))
	case c.is("(") || c.is("{"):
		return ""
	case c.k == tKw && c.s == "map" || c.k == tIdent && c.s == "map":
		p.i++
		if p.cur().is("[") {
			k := match(p.t, p.i)
			key, _ := typeAt(famGo, p.t[:k], p.i+1, "")
			p.i = k + 1
			return mkTyp("map", key, p.goTyp(depth+1))
		}
		return ""
	case c.k == tKw && (c.s == "chan" || c.s == "func" || c.s == "struct" || c.s == "interface"):
		return ""
	case c.k == tIdent:
		name := c.s
		p.i++
		if p.cur().is(".") && p.i+1 < len(p.t) && p.t[p.i+1].k == tIdent {
			name += "." + p.t[p.i+1].s // strings.Builder: the dictionary names it so
			p.i += 2
		}
		if p.cur().is("[") && p.i+1 < len(p.t) && !p.t[p.i+1].is("]") { // generic: Stack[int]
			k := match(p.t, p.i)
			var args []string
			for _, part := range splitAngle(p.t[p.i+1 : k]) {
				ty, _ := typeAt(famGo, part, 0, "")
				args = append(args, ty)
			}
			p.i = k + 1
			return mkTyp(name, args...)
		}
		return mkTyp(name)
	}
	return ""
}

// ---- Rust

func (p *tparse) rustTyp(depth int) string {
	for {
		switch c := p.cur(); {
		case c.is("&") || c.is("&&") || c.is("mut") || c.is("dyn") || c.is("impl") || c.is("*"):
			p.i++
			continue
		case c.k == tIdent && strings.HasPrefix(c.s, "'"):
			p.i++
			continue
		}
		break
	}
	c := p.cur()
	switch {
	case c.is("["):
		k := match(p.t, p.i)
		inner, _ := typeAt(famRust, p.t[:k], p.i+1, p.self)
		p.i = k + 1
		return mkTyp("array", inner)
	case c.is("("):
		p.i = match(p.t, p.i) + 1
		return ""
	case c.k == tIdent || c.k == tKw && c.s == "Self":
		name := c.s
		p.i++
		for p.cur().is("::") && p.i+1 < len(p.t) && p.t[p.i+1].k == tIdent { // std::collections::HashMap
			name = p.t[p.i+1].s
			p.i += 2
		}
		if name == "Self" {
			name = p.self
		}
		var args []string
		if p.cur().is("<") {
			p.i++
			args = p.args(depth)
		}
		switch name {
		case "Box", "Rc", "Arc", "RefCell", "Cell", "Mutex", "RwLock", "Cow":
			if len(args) > 0 {
				return args[0] // they are used through their content
			}
			return ""
		}
		return mkTyp(name, args...)
	}
	return ""
}

// ---- TypeScript

var tsNames = map[string]string{"string": "String", "number": "Number", "boolean": "Boolean", "bigint": "BigInt", "symbol": "Symbol"}

func (p *tparse) tsTyp(depth int) string {
	typ := p.tsAtom(depth)
	for {
		switch {
		case p.cur().is("[") && p.i+1 < len(p.t) && p.t[p.i+1].is("]"):
			p.i += 2
			typ = mkTyp("Array", typ)
		case p.cur().is("|"), p.cur().is("&"):
			p.i++
			other := p.tsAtom(depth)
			if typ == "" || typ == "t:null" || typ == "t:undefined" {
				typ = other
			}
		default:
			return typ
		}
	}
}

func (p *tparse) tsAtom(depth int) string {
	c := p.cur()
	switch {
	case c.is("("):
		k := match(p.t, p.i)
		p.i = k + 1
		return ""
	case c.is("{"):
		p.i = match(p.t, p.i) + 1
		return ""
	case c.is("["): // a tuple
		p.i = match(p.t, p.i) + 1
		return ""
	case c.k == tStr || c.k == tNum:
		p.i++
		return ""
	case c.k == tIdent || c.k == tKw:
		name := c.s
		p.i++
		for p.cur().is(".") && p.i+1 < len(p.t) && p.t[p.i+1].k == tIdent {
			name = p.t[p.i+1].s
			p.i += 2
		}
		if n, ok := tsNames[name]; ok {
			name = n
		}
		switch name {
		case "any", "unknown", "void", "never", "object", "this", "typeof", "keyof":
			return ""
		}
		var args []string
		if p.cur().is("<") {
			p.i++
			args = p.args(depth)
		}
		switch name {
		case "Promise", "Readonly", "Partial", "NonNullable", "ReadonlyArray":
			if name == "ReadonlyArray" {
				return mkTyp("Array", args...)
			}
			if len(args) > 0 {
				return args[0]
			}
			return ""
		}
		return mkTyp(name, args...)
	}
	return ""
}

// ---- Python

var pyNames = map[string]string{"List": "list", "Dict": "dict", "Set": "set", "Tuple": "tuple", "FrozenSet": "frozenset",
	"Deque": "deque", "DefaultDict": "defaultdict", "Counter": "Counter", "Sequence": "list", "Iterable": "list", "Mapping": "dict"}

func (p *tparse) pyTyp(depth int) string {
	typ := p.pyAtom(depth)
	for p.cur().is("|") { // X | None
		p.i++
		other := p.pyAtom(depth)
		if typ == "" || typ == "t:None" {
			typ = other
		}
	}
	return typ
}

func (p *tparse) pyAtom(depth int) string {
	c := p.cur()
	switch {
	case c.k == tStr: // a forward reference: "Cat"
		p.i++
		name := strings.Trim(c.s, "\"'")
		if name == "" || strings.ContainsAny(name, " []|,") {
			return ""
		}
		return mkTyp(name)
	case c.k == tIdent:
		name := c.s
		p.i++
		for p.cur().is(".") && p.i+1 < len(p.t) && p.t[p.i+1].k == tIdent {
			name = p.t[p.i+1].s // typing.List, np.ndarray
			p.i += 2
		}
		if n, ok := pyNames[name]; ok {
			name = n
		}
		if name == "None" {
			return "t:None"
		}
		if name == "Any" {
			return ""
		}
		var args []string
		if p.cur().is("[") {
			k := match(p.t, p.i)
			for _, part := range splitBrackets(p.t[p.i+1 : k]) {
				ty, _ := typeAt(famPy, part, 0, "")
				args = append(args, ty)
			}
			p.i = k + 1
		}
		switch name {
		case "Optional", "Final", "ClassVar", "Annotated", "Union":
			if len(args) > 0 {
				return args[0]
			}
			return ""
		case "type", "Type", "Callable":
			return ""
		}
		return mkTyp(name, args...)
	}
	return ""
}

// splitBrackets splits at the commas outside brackets.
func splitBrackets(t []tok) [][]tok {
	var out [][]tok
	d, s := 0, 0
	for i, x := range t {
		switch {
		case isOpen(x):
			d++
		case isClose(x):
			d--
		case d == 0 && x.is(","):
			out = append(out, t[s:i])
			s = i + 1
		}
	}
	return append(out, t[s:])
}

// csNamespace: the namespaces of the .NET library, dropped from a qualified type.
var csNamespace = map[string]bool{"System": true, "Collections": true, "Generic": true, "Linq": true, "Text": true, "IO": true,
	"Threading": true, "Tasks": true, "Numerics": true, "Globalization": true, "Diagnostics": true, "Concurrent": true, "Specialized": true}

// genericArgs reads the "<A, B>" that stands before the "(" of a call, at the
// '<' at t[i]: the types, and where the "(" is. ok is false for anything else
// (a comparison).
func genericArgs(fam int, t []tok, i int) (args []string, next int, ok bool) {
	e := angleEnd(t, i)
	if e == i || e >= len(t) || !t[e].is("(") {
		return nil, i, false
	}
	k := i + 1
	for k < e && !t[k].is(">") && !t[k].is(">>") {
		typ, n := typeAt(fam, t, k, "")
		if typ == "" || n <= k {
			return nil, i, false
		}
		args = append(args, typ)
		k = n
		if k < e && t[k].is(",") {
			k++
		}
	}
	return args, e, len(args) > 0
}

// substMethodArgs writes the type arguments of a call in place of the markers
// $M0, $M1 ... a library method returns ("" when one is not given).
func substMethodArgs(typ string, args []string) string {
	for k := 0; k < 4; k++ {
		m := "t:$M" + strconv.Itoa(k)
		if !strings.Contains(typ, m) {
			continue
		}
		if k >= len(args) {
			return ""
		}
		typ = strings.ReplaceAll(typ, m, args[k])
	}
	if strings.Contains(typ, "$M") {
		return ""
	}
	return typ
}
