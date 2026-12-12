package sense

// ---------------------------------------------------------------- a missing ";"
//
// In Java, C# and Rust a statement ends with ";". When a line ends where a
// statement can end and the next line begins a new statement, the ";" was
// forgotten: the first thing the compiler would say, found without one.
// Only the plain case is told. Whatever may go on over the lines (an
// operator, a call chain, a query, the head "if (x)" of a statement, a
// "where" clause ...) is let through, so a valid file is never marked.

var (
	// words that cannot end a statement: more must follow
	noEnd = set("where in is as and or not with when extends implements throws permits new return throw else do try finally await yield async " +
		"static public private protected final abstract const readonly override virtual partial sealed internal unsafe mut ref move dyn impl fn pub use mod " +
		"struct enum class interface trait type namespace package import using lock case default goto delete typeof out params operator explicit implicit " +
		"extern volatile transient synchronized native strictfp get set init add remove record let loop match for foreach while if switch catch fixed unless to transitive module open opens exports requires provides uses")
	// words that cannot begin a statement: they go on the one before
	cont = set("else catch finally where in is as and or not with when extends implements throws permits select orderby group join into ascending descending " +
		"by on equals instanceof of get set init add remove")
	// the word before "(" in the head of a statement that goes on in the next line
	headWord = set("if for while foreach switch catch using lock synchronized fixed when unless elif match")
	modifier = set("public private protected static final abstract const readonly override virtual partial sealed internal unsafe volatile transient synchronized native strictfp extern async new pub mut ref")
	// the words that start a statement that is meaningful alone: "break", "return x"
	stmtWord = set("return throw break continue yield goto await delete")
	// keywords (tKw) that end a statement
	endKw = set("true false null this self Self super base break continue")
	// keywords (tKw) that begin a statement or a declaration
	beginKw = set("return if for while do switch try throw break continue foreach using lock new this var let const final static public private protected void " +
		"int long double float boolean bool char byte short string class interface enum struct fn impl mod pub use match loop unsafe yield assert super self goto " +
		"abstract synchronized readonly override virtual internal sealed partial delete typeof async await extern record")
)

// missingSemicolons adds an error where a ";" is missing. a.t holds one tNL
// at the end of each line.
func (a *an) missingSemicolons() {
	t := a.t
	var stack []byte // the open brackets around the current token: ( [ {
	first := 0       // the first token of the current line
	skipFrom := 0    // inside a Rust macro_rules! body: its tokens are anything
	macro := false
	for i, x := range t {
		switch {
		case x.k == tIdent && x.s == "macro_rules" && a.sp.fam == famRust:
			macro = true
		case x.is("(") || x.is("[") || x.is("{"):
			stack = append(stack, x.s[0])
			if macro && x.is("{") || macro && x.is("(") {
				skipFrom, macro = len(stack), false
			}
		case x.is(")") || x.is("]") || x.is("}"):
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			if skipFrom > len(stack) {
				skipFrom = 0
			}
		}
		if x.k != tNL {
			continue
		}
		start := first
		first = i + 1
		if start >= i || len(stack) == 0 || stack[len(stack)-1] != '{' || skipFrom > 0 {
			continue // an empty line, or not in a block of statements
		}
		if !a.endsStatement(t, start, i-1) {
			continue
		}
		j := nextIdx(t, i+1)
		if j < 0 {
			continue
		}
		n := t[j]
		switch {
		case a.beginsStatement(n):
			if k := nextIdx(t, j+1); n.s == "to" && k >= 0 && t[k].k == tIdent {
				continue // module-info: "exports a.b\n to c.d;"
			}
		case n.is("}") && a.sp.fam == famC && returnsLine(t[start]):
			// "return x" with the block closed in the next line
		default:
			continue
		}
		last := t[i-1]
		a.r.Diags = append(a.r.Diags, Diag{Pos: last.pos + tokLen(last), Error: true, Msg: "';' が必要です"})
	}
}

// nextIdx: the index of the first token from i that is not a line end, -1
// if there is none.
func nextIdx(t []tok, i int) int {
	for ; i < len(t); i++ {
		if t[i].k != tNL {
			return i
		}
	}
	return -1
}

// returnsLine: a statement that ends its block ("return x", "break").
func returnsLine(x tok) bool {
	return x.s == "return" || x.s == "throw" || x.s == "break" || x.s == "continue"
}

func nextToken(t []tok, i int) *tok {
	for ; i < len(t); i++ {
		if t[i].k != tNL {
			return &t[i]
		}
	}
	return nil
}

func tokLen(x tok) int {
	return max(len([]rune(x.s)), 1)
}

// endsStatement: the line t[first..last] could be a whole statement as it is.
func (a *an) endsStatement(t []tok, first, last int) bool {
	x, y := t[first], t[last]
	// an attribute, an annotation, a preprocessor line
	if x.k == tPunct && (x.s == "@" || x.s == "#" || x.s == "[") {
		return false
	}
	switch {
	case y.k == tKw:
		if !endKw[y.s] {
			return false
		}
	case y.k == tIdent || y.k == tNum || y.k == tStr:
		if noEnd[y.s] {
			return false
		}
	case y.is(")") || y.is("]") || y.is("++") || y.is("--"):
	case y.is("?") && a.sp.fam == famRust:
	default:
		return false
	}
	if y.is(")") {
		// only a call ends a statement: "if (x)" goes on in the next line, so
		// does a cast "(T)" and "= (a + b)" before its operand. The "(" may
		// be on an earlier line.
		depth := 0
		for j := last; j >= 0; j-- {
			switch {
			case t[j].is(")"):
				depth++
			case t[j].is("("):
				if depth--; depth == 0 {
					if j == 0 {
						return false
					}
					p := t[j-1]
					if headWord[p.s] || isAnnotation(t, j-1) {
						return false
					}
					if p.is("!") && j >= 2 && t[j-2].k == tIdent { // a Rust macro: println!(...)
						return true
					}
					return p.k == tIdent || p.is(">") || p.is("]") || endKw[p.s]
				}
			}
		}
		return false
	}
	if y.is("]") && attributeEnd(t, last) {
		return false
	}
	// "private static final double" / "S1 = 1" on the next line: a type and
	// the modifiers before it are not a statement
	if bareLine(t, first, last) {
		return false
	}
	return true
}

// isAnnotation: the name at j (before a "(") belongs to an annotation:
// "@Foo(...)", "@a.b.Foo(...)".
func isAnnotation(t []tok, j int) bool {
	for j >= 2 && t[j-1].is(".") && t[j-2].k == tIdent {
		j -= 2
	}
	return j >= 1 && t[j-1].is("@")
}

// attributeEnd: the "]" at j closes an attribute ("[Foo(1)]" in C#,
// "#[derive(Debug)]" in Rust), which stands where a statement could begin.
func attributeEnd(t []tok, j int) bool {
	depth := 0
	for ; j >= 0; j-- {
		switch {
		case t[j].is("]"):
			depth++
		case t[j].is("["):
			if depth--; depth == 0 {
				if j == 0 {
					return true
				}
				p := t[j-1]
				return p.k == tNL || p.is(";") || p.is("{") || p.is("}") || p.is("#") || p.is("]")
			}
		}
	}
	return false
}

// bareLine: names and modifiers only, with at most one that is not a
// modifier: the front of a declaration whose name is on the next line.
func bareLine(t []tok, first, last int) bool {
	words := 0
	for j := first; j <= last; j++ {
		if t[j].is("<") && words == 0 && j > first { // "public static <T extends X> T": type parameters
			for depth := 0; j <= last; j++ {
				if t[j].is("<") {
					depth++
				} else if t[j].is(">") {
					if depth--; depth == 0 {
						break
					}
				} else if t[j].is(">>") {
					if depth -= 2; depth <= 0 {
						break
					}
				}
			}
			continue
		}
		switch x := t[j]; {
		case x.k == tIdent || x.k == tKw:
			if modifier[x.s] {
				continue
			}
			if stmtWord[x.s] {
				return false
			}
			words++
		case x.is(".") || x.is(",") || x.is("<") || x.is(">") || x.is("[") || x.is("]") || x.is("?") || x.is("&") || x.is("*"):
		default:
			return false
		}
	}
	return words < 2
}

// beginsStatement: x can only begin a new statement or declaration.
func (a *an) beginsStatement(x tok) bool {
	switch x.k {
	case tKw:
		return beginKw[x.s]
	case tIdent:
		return !cont[x.s] && !(x.s == "let" && a.sp.fam == famC)
	}
	return false
}
