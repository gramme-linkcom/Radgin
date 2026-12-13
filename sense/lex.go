// Package sense is the light code intelligence for the languages other than
// C/C++ (which have their own in cxx): completion from the names defined in
// the file and a small dictionary of each language's standard library, and
// lint (brackets, unclosed strings, undefined and unused names). It reads the
// text only: no process runs and nothing stays in memory between calls
// except the last result, which the editor keeps.
package sense

import (
	"radgin/i18n"
	"strings"
	"unicode"
)

type kind uint8

const (
	tIdent kind = iota
	tKw
	tNum
	tStr
	tPunct
	tNL // end of a logical line (Python) or of a physical line (the others)
)

type tok struct {
	k   kind
	s   string
	pos int // rune offset
}

func (t tok) is(s string) bool { return (t.k == tPunct || t.k == tKw) && t.s == s }

// three-, two-character operators, longest first
var ops3 = []string{">>>", "...", "**=", "//=", ">>=", "<<=", "===", "!=="}
var ops2 = []string{"=>", "->", ":=", "==", "!=", "<=", ">=", "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=", "&&", "||", "**", "//", "::", "<<", ">>", "++", "--", "??", "?."}

type lexer struct {
	sp    *Spec
	src   []rune
	i     int
	toks  []tok
	diags []Diag
	lines []int         // offsets where lines start
	depth int           // open brackets (Python joins the lines inside them)
	stack []tok         // open brackets, for the lint
	jsx   bool          // JSX markup: text in it is not code, so no string or bracket lint
	uses  map[int][]tok // the names used in an f-string or template, by its offset
}

func isIdentStart(r rune) bool { return r == '_' || unicode.IsLetter(r) }
func isIdent(r rune) bool      { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

func (l *lexer) at(i int) rune {
	if i < 0 || i >= len(l.src) {
		return 0
	}
	return l.src[i]
}

func (l *lexer) has(i int, s string) bool {
	if s == "" {
		return false
	}
	for k, r := range s {
		_ = k
		if l.at(i) != r {
			return false
		}
		i++
	}
	return true
}

func (l *lexer) push(t tok) { l.toks = append(l.toks, t) }

func (l *lexer) newline() {
	l.lines = append(l.lines, l.i+1)
	if l.sp.indent && l.depth > 0 {
		return
	}
	if n := len(l.toks); n > 0 && l.toks[n-1].k != tNL {
		l.push(tok{k: tNL, pos: l.i})
	}
}

func (l *lexer) diag(pos int, err bool, msg string) {
	l.diags = append(l.diags, Diag{Pos: pos, Error: err, Msg: msg})
}

// regexOK: a '/' here starts a regular expression, not a division.
func (l *lexer) regexOK() bool {
	n := len(l.toks)
	for n > 0 && l.toks[n-1].k == tNL {
		n--
	}
	if n == 0 {
		return true
	}
	p := l.toks[n-1]
	switch p.k {
	case tIdent, tNum, tStr:
		return false
	case tKw:
		return p.s != "this" && p.s != "super" && p.s != "true" && p.s != "false" && p.s != "null"
	}
	return p.s != ")" && p.s != "]" && p.s != "}"
}

// lex reads src; with close, brackets left open get closing tokens at the end.
func lex(sp *Spec, src []rune, close bool) *lexer {
	l := &lexer{sp: sp, src: src, lines: []int{0}, toks: make([]tok, 0, len(src)/5+16)}
	if sp.fam == famJS {
		s := string(src)
		l.jsx = strings.Contains(s, "/>") || strings.Contains(s, "</")
	}
	for l.i < len(src) {
		c := src[l.i]
		switch {
		case c == '\n':
			l.newline()
			l.i++
		case c == ' ' || c == '\t' || c == '\r' || c == '\f':
			l.i++
		case c == '\\' && sp.indent && l.at(l.i+1) == '\n':
			l.lines = append(l.lines, l.i+2) // a continued line
			l.i += 2
		case l.lineComment():
			for l.i < len(src) && src[l.i] != '\n' {
				l.i++
			}
		case l.has(l.i, sp.blockStart):
			start := l.i
			l.i += len([]rune(sp.blockStart))
			for l.i < len(src) && !l.has(l.i, sp.blockEnd) {
				if src[l.i] == '\n' {
					l.lines = append(l.lines, l.i+1)
				}
				l.i++
			}
			if l.i >= len(src) {
				l.diag(start, true, i18n.T("コメントが閉じていません"))
			}
			l.i += len([]rune(sp.blockEnd))
		case unicode.IsDigit(c) || c == '.' && unicode.IsDigit(l.at(l.i+1)):
			start := l.i
			for l.i < len(src) && (isIdent(src[l.i]) || src[l.i] == '.' ||
				(src[l.i] == '+' || src[l.i] == '-') && (src[l.i-1] == 'e' || src[l.i-1] == 'E') && !strings.HasPrefix(string(src[start:min(start+2, len(src))]), "0x")) {
				l.i++
			}
			l.push(tok{k: tNum, s: string(src[start:l.i]), pos: start})
		case isIdentStart(c) || c == '$' && sp.dollarIdent:
			start := l.i
			for l.i < len(src) && (isIdent(src[l.i]) || src[l.i] == '$' && sp.dollarIdent) {
				l.i++
			}
			w := string(src[start:l.i])
			q := l.at(l.i)
			if sp.strPrefix && len(w) <= 2 && strings.Trim(w, "rRbBuUfF") == "" && strings.ContainsRune(sp.quotes, q) {
				l.str(start, strings.ContainsAny(w, "fF"), strings.ContainsAny(w, "rR"))
				continue
			}
			if sp.rawStr && w == "r" && (q == '"' || q == '#') { // Rust r"..." and r#"..."#
				l.rustRaw(start)
				continue
			}
			k := tIdent
			if sp.keywords[w] {
				k = tKw
			}
			l.push(tok{k: k, s: w, pos: start})
		case c == '@' && sp.verbatim && l.at(l.i+1) == '"':
			l.i++
			l.verbatimStr(l.i - 1)
		case c == '\'' && sp.lifetimes && l.at(l.i+1) != '\\' && l.at(l.i+2) != '\'':
			l.i++ // a lifetime: 'a
		case strings.ContainsRune(sp.quotes, c):
			l.str(l.i, false, false)
		case c == '/' && sp.regex && l.regexOK():
			l.regexLit()
		default:
			l.punct()
		}
	}
	if !l.jsx {
		for _, o := range l.stack {
			l.diag(o.pos, true, i18n.Tf("'%s' が閉じていません", o.s))
		}
	}
	if close {
		// the analysis sees every bracket closed (half-typed code included)
		for i := len(l.stack) - 1; i >= 0; i-- {
			l.push(tok{k: tPunct, s: closer[l.stack[i].s], pos: len(src)})
		}
	}
	if n := len(l.toks); n > 0 && l.toks[n-1].k != tNL {
		l.push(tok{k: tNL, pos: len(src)})
	}
	return l
}

func (l *lexer) lineComment() bool {
	for _, p := range l.sp.lineComments {
		if l.has(l.i, p) {
			return true
		}
	}
	return false
}

var closer = map[string]string{"(": ")", "[": "]", "{": "}"}

func (l *lexer) punct() {
	src := l.src
	start := l.i
	s := string(src[l.i])
	for _, set := range [][]string{ops3, ops2} {
		for _, o := range set {
			if l.has(l.i, o) {
				s = o
				goto found
			}
		}
	}
found:
	l.i += len([]rune(s))
	switch s {
	case "(", "[", "{":
		l.depth++
		l.stack = append(l.stack, tok{s: s, pos: start})
	case ")", "]", "}":
		l.depth = max(0, l.depth-1)
		n := len(l.stack)
		switch {
		case l.jsx:
			if n > 0 {
				l.stack = l.stack[:n-1]
			}
		case n == 0:
			l.diag(start, true, i18n.Tf("'%s' に対応する開き括弧がありません", s))
		case closer[l.stack[n-1].s] != s:
			o := l.stack[n-1]
			l.diag(start, true, i18n.Tf("'%s' を '%s' で閉じています（'%s' のはず）", o.s, s, closer[o.s]))
			l.stack = l.stack[:n-1]
		default:
			l.stack = l.stack[:n-1]
		}
	}
	l.push(tok{k: tPunct, s: s, pos: start})
}

// str reads a string starting at the quote at l.i (start is where its prefix
// begins). f-strings and JS templates keep the names used inside them.
func (l *lexer) str(start int, fstr, raw bool) {
	src := l.src
	q := src[l.i]
	triple := l.sp.triple && l.at(l.i+1) == q && l.at(l.i+2) == q
	multi := triple || q == '`' && (l.sp.template || l.sp.rawBacktick)
	interp := fstr || q == '`' && l.sp.template
	raw = raw || q == '`' && l.sp.rawBacktick
	if triple {
		l.i += 3
	} else {
		l.i++
	}
	t := tok{k: tStr, pos: start}
	closed := false
	for l.i < len(src) {
		c := src[l.i]
		if c == '\\' && !raw {
			if l.at(l.i+1) == '\n' {
				l.lines = append(l.lines, l.i+2)
			}
			l.i += 2
			continue
		}
		if c == '\n' {
			if !multi {
				break
			}
			l.lines = append(l.lines, l.i+1)
		}
		if c == q && (!triple || l.at(l.i+1) == q && l.at(l.i+2) == q) {
			if triple {
				l.i += 3
			} else {
				l.i++
			}
			closed = true
			break
		}
		if interp && (fstr && c == '{' && l.at(l.i+1) != '{' || !fstr && c == '$' && l.at(l.i+1) == '{') {
			if !fstr {
				l.i++
			}
			l.i = l.interpUses(l.i+1, start)
			continue
		}
		if interp && fstr && c == '{' {
			l.i += 2 // {{
			continue
		}
		l.i++
	}
	if !closed && !l.jsx {
		l.diag(start, true, i18n.T("文字列が閉じていません"))
	}
	t.s = string(src[start:min(l.i, len(src))])
	l.push(t)
}

// interpUses collects the names in the expression of an f-string or template
// from i to its closing brace, and returns the offset just past it.
func (l *lexer) interpUses(i, str int) int {
	src := l.src
	depth := 1
	for i < len(src) && src[i] != '\n' || i < len(src) && l.sp.template {
		c := src[i]
		switch {
		case c == '{':
			depth++
		case c == '}':
			depth--
			if depth == 0 {
				return i + 1
			}
		case c == '"' || c == '\'':
			for i++; i < len(src) && src[i] != c && src[i] != '\n'; i++ {
			}
		case isIdentStart(c) || c == '$' && l.sp.dollarIdent:
			s := i
			for i < len(src) && (isIdent(src[i]) || src[i] == '$' && l.sp.dollarIdent) {
				i++
			}
			w := string(src[s:i])
			p := s - 1
			for p >= 0 && src[p] == ' ' {
				p--
			}
			if !l.sp.keywords[w] && (p < 0 || src[p] != '.') && !(p >= 0 && src[p] == '!' && l.sp.indent) {
				if l.uses == nil {
					l.uses = map[int][]tok{}
				}
				l.uses[str] = append(l.uses[str], tok{k: tIdent, s: w, pos: s})
			}
			continue
		}
		if c == '\n' {
			l.lines = append(l.lines, i+1)
		}
		i++
	}
	return i
}

func (l *lexer) verbatimStr(start int) {
	src := l.src
	l.i++ // the quote
	for l.i < len(src) {
		if src[l.i] == '"' {
			if l.at(l.i+1) == '"' {
				l.i += 2
				continue
			}
			l.i++
			l.push(tok{k: tStr, s: string(src[start:l.i]), pos: start})
			return
		}
		if src[l.i] == '\n' {
			l.lines = append(l.lines, l.i+1)
		}
		l.i++
	}
	l.diag(start, true, i18n.T("文字列が閉じていません"))
	l.push(tok{k: tStr, pos: start})
}

func (l *lexer) rustRaw(start int) {
	src := l.src
	hashes := 0
	for l.at(l.i) == '#' {
		hashes++
		l.i++
	}
	if l.at(l.i) != '"' {
		l.push(tok{k: tIdent, s: "r", pos: start})
		return
	}
	end := "\"" + strings.Repeat("#", hashes)
	l.i++
	for l.i < len(src) && !l.has(l.i, end) {
		if src[l.i] == '\n' {
			l.lines = append(l.lines, l.i+1)
		}
		l.i++
	}
	if l.i >= len(src) {
		l.diag(start, true, i18n.T("文字列が閉じていません"))
	}
	l.i = min(len(src), l.i+len(end))
	l.push(tok{k: tStr, s: string(src[start:l.i]), pos: start})
}

func (l *lexer) regexLit() {
	src := l.src
	start := l.i
	l.i++
	class := false
	for l.i < len(src) && src[l.i] != '\n' {
		c := src[l.i]
		if c == '\\' {
			l.i += 2
			continue
		}
		if c == '[' {
			class = true
		} else if c == ']' {
			class = false
		} else if c == '/' && !class {
			l.i++
			for l.i < len(src) && isIdent(src[l.i]) {
				l.i++ // flags
			}
			l.push(tok{k: tStr, s: "/re/", pos: start})
			return
		}
		l.i++
	}
	// not a regular expression after all: a lone '/'
	l.i = start + 1
	l.push(tok{k: tPunct, s: "/", pos: start})
}
