package core

import (
	"radgin/i18n"
	"strings"
)

// ---------------------------------------------------------------- shell scripts
//
// Without ShellCheck, a reader of the shell's grammar that finds what the
// shell itself would stop at: a quote, a $( ), a here-document that is not
// closed, an if without its fi, a done without a loop, and so on (POSIX
// shell command language, and bash's [[ ]], (( )) and arrays). Nothing is
// checked beyond the structure.

type shOpen struct {
	kind string // if, loop, case, {, (
	off  int
}

type shP struct {
	src    string
	i      int
	m      *posMap
	ds     []Diagnostic
	stack  []shOpen
	heres  []shHere
	cmd    bool // the next word is where a command may begin
	skip   bool // the next word is a file or a name: no command
	cond   bool // inside [[ ]]
	inPat  bool // in a case: the patterns of a branch
	fnName bool // after "function": the name
}

type shHere struct {
	delim string
	dash  bool
	off   int
}

func (p *shP) add(off int, msg string) {
	if len(p.ds) < 20 {
		p.ds = append(p.ds, p.m.diag(off, "error", i18n.Tf("シェル: %s", msg)))
	}
}

func (p *shP) top() string {
	if len(p.stack) == 0 {
		return ""
	}
	return p.stack[len(p.stack)-1].kind
}

func (p *shP) pop() { p.stack = p.stack[:len(p.stack)-1] }

var shCloser = map[string]string{"if": "fi", "loop": "done", "case": "esac", "{": "}", "(": ")"}

// lintShell finds the structural mistakes of a shell script.
func lintShell(src string) []Diagnostic {
	p := &shP{src: src, m: newPosMap(src), ds: []Diagnostic{}, cmd: true}
	p.run()
	for k := len(p.stack) - 1; k >= 0 && len(p.ds) < 20; k-- {
		o := p.stack[k]
		name := o.kind
		if name == "loop" {
			name = "for/while"
		}
		p.add(o.off, i18n.Tf("'%s' に対応する '%s' がありません", name, shCloser[o.kind]))
	}
	return p.ds
}

func (p *shP) run() {
	s := p.src
	for p.i < len(s) {
		c := s[p.i]
		switch {
		case c == ' ' || c == '\t' || c == '\r':
			p.i++
		case c == '\\' && p.i+1 < len(s) && s[p.i+1] == '\n':
			p.i += 2
		case c == '\n':
			p.i++
			p.newline()
			if p.stopped() {
				return
			}
		case c == '#':
			for p.i < len(s) && s[p.i] != '\n' {
				p.i++
			}
		case strings.ContainsRune(";&|<>()", rune(c)):
			if !p.operator() {
				return
			}
		default:
			if !p.word() {
				return
			}
		}
	}
}

// stopped: a mistake that leaves the rest unreadable (an unclosed quote)
// has used up the text.
func (p *shP) stopped() bool { return p.i >= len(p.src) }

// newline ends a command and reads the here-documents that wait.
func (p *shP) newline() {
	p.skip = false
	if !p.cond {
		p.cmd = true
	}
	for _, h := range p.heres {
		for {
			if p.i >= len(p.src) {
				p.add(h.off, i18n.Tf("ヒアドキュメントの終端 '%s' がありません", h.delim))
				break
			}
			e := strings.IndexByte(p.src[p.i:], '\n')
			line := p.src[p.i:]
			if e >= 0 {
				line = p.src[p.i : p.i+e]
				p.i += e + 1
			} else {
				p.i = len(p.src)
			}
			line = strings.TrimSuffix(line, "\r")
			if h.dash {
				line = strings.TrimLeft(line, "\t")
			}
			if line == h.delim {
				break
			}
		}
	}
	p.heres = p.heres[:0]
}

var shOps = []string{";;&", "&>>", "<<<", "<<-", ";;", ";&", "&&", "||", "|&", "<<", ">>", ">&", "<&", "&>", "<>", ">|", ";", "&", "|", "(", ")", "<", ">"}

// operator reads a control or redirection operator. It gives false when the
// rest of the text is used up.
func (p *shP) operator() bool {
	s := p.src
	at := p.i
	op := ""
	for _, o := range shOps {
		if strings.HasPrefix(s[p.i:], o) {
			op = o
			break
		}
	}
	p.i += len(op)
	switch op {
	case "<<", "<<-":
		// the delimiter word
		for p.i < len(s) && (s[p.i] == ' ' || s[p.i] == '\t') {
			p.i++
		}
		d, ok := p.rawWord()
		if !ok {
			return false
		}
		if d != "" {
			p.heres = append(p.heres, shHere{d, op == "<<-", at})
		}
	case "<", ">", ">>", ">&", "<&", "&>", "&>>", "<<<", "<>", ">|":
		if (op == "<" || op == ">") && p.i < len(s) && s[p.i] == '(' { // <(cmd), >(cmd)
			if !p.skipBalanced(p.i, '(', ')') {
				return false
			}
			return true
		}
		if !p.cond {
			p.skip = true
		}
	case ";", "&", "|", "&&", "||", "|&":
		p.skip = false
		if !p.cond {
			p.cmd = true
		}
	case ";;", ";&", ";;&":
		p.cmd = true
		if p.top() == "case" {
			p.inPat = true
		}
	case "(":
		if p.cond {
			return true
		}
		if p.i < len(s) && s[p.i] == '(' { // (( arithmetic ))
			return p.skipBalanced(at, '(', ')')
		}
		if p.inPat { // (pattern)
			return true
		}
		j := p.i
		for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
			j++
		}
		if j < len(s) && s[j] == ')' && !p.cmd { // name() { ... }
			p.i = j + 1
			p.cmd = true
			return true
		}
		p.stack = append(p.stack, shOpen{"(", at})
		p.cmd = true
	case ")":
		switch {
		case p.cond:
		case p.inPat:
			p.inPat, p.cmd = false, true
		case p.top() == "(":
			p.pop()
		default:
			p.add(at, i18n.T("')' に対応する '(' がありません"))
		}
	}
	return true
}

// skipBalanced skips from the opening bracket at j to its closing one,
// taking quotes and nesting into account.
func (p *shP) skipBalanced(j int, open, close byte) bool {
	s := p.src
	start := j
	depth := 0
	for ; j < len(s); j++ {
		switch c := s[j]; {
		case c == '\\':
			j++
		case c == '\'':
			e := strings.IndexByte(s[j+1:], '\'')
			if e < 0 {
				p.add(j, i18n.T("引用符 ' が閉じていません"))
				p.i = len(s)
				return false
			}
			j += e + 1
		case c == '"':
			e := p.dquoteEnd(j)
			if e < 0 {
				p.add(j, i18n.T("引用符 \" が閉じていません"))
				p.i = len(s)
				return false
			}
			j = e
		case c == '#' && j > 0 && (s[j-1] == ' ' || s[j-1] == '\t' || s[j-1] == '\n') && open == '(':
			for j < len(s) && s[j] != '\n' {
				j++
			}
		case c == open:
			depth++
		case c == close:
			if depth--; depth == 0 {
				p.i = j + 1
				return true
			}
		}
	}
	p.add(start, i18n.Tf("'%s' が閉じていません", string(open)))
	p.i = len(s)
	return false
}

// dquoteEnd gives the index of the " that closes the one at j, -1 if none.
func (p *shP) dquoteEnd(j int) int {
	s := p.src
	for j++; j < len(s); j++ {
		switch s[j] {
		case '\\':
			j++
		case '"':
			return j
		case '$':
			if j+1 < len(s) && (s[j+1] == '(' || s[j+1] == '{') {
				open, close := byte('('), byte(')')
				if s[j+1] == '{' {
					open, close = '{', '}'
				}
				save := p.i
				ds := len(p.ds)
				ok := p.skipBalanced(j+1, open, close)
				end := p.i
				p.i = save
				p.ds = p.ds[:ds]
				if !ok {
					return -1
				}
				j = end - 1
			}
		case '`':
			e := strings.IndexByte(s[j+1:], '`')
			if e < 0 {
				return -1
			}
			j += e + 1
		}
	}
	return -1
}

// rawWord reads a word as the text of a here-document's delimiter, with
// the quotes taken off.
func (p *shP) rawWord() (string, bool) {
	s := p.src
	var b strings.Builder
	for p.i < len(s) && !strings.ContainsRune(" \t\r\n;&|<>()", rune(s[p.i])) {
		switch c := s[p.i]; c {
		case '\'', '"':
			e := strings.IndexByte(s[p.i+1:], c)
			if e < 0 {
				p.add(p.i, i18n.T("引用符が閉じていません"))
				p.i = len(s)
				return "", false
			}
			b.WriteString(s[p.i+1 : p.i+1+e])
			p.i += e + 2
		case '\\':
			if p.i+1 < len(s) {
				b.WriteByte(s[p.i+1])
			}
			p.i += 2
		default:
			b.WriteByte(c)
			p.i++
		}
	}
	return b.String(), true
}

// word reads a word (quotes and expansions in it) and takes what it means
// as a reserved word. It gives false when the rest is used up.
func (p *shP) word() bool {
	s := p.src
	at := p.i
	plain := true // no quote or expansion: it may be a reserved word
	for p.i < len(s) && !strings.ContainsRune(" \t\r\n;&|<>()", rune(s[p.i])) {
		switch c := s[p.i]; {
		case c == '\\':
			plain = false
			p.i += 2
			continue
		case c == '\'':
			plain = false
			e := strings.IndexByte(s[p.i+1:], '\'')
			if e < 0 {
				p.add(p.i, i18n.T("引用符 ' が閉じていません"))
				p.i = len(s)
				return false
			}
			p.i += e + 2
			continue
		case c == '"':
			plain = false
			e := p.dquoteEnd(p.i)
			if e < 0 {
				p.add(p.i, i18n.T("引用符 \" が閉じていません"))
				p.i = len(s)
				return false
			}
			p.i = e + 1
			continue
		case c == '`':
			plain = false
			e := strings.IndexByte(s[p.i+1:], '`')
			if e < 0 {
				p.add(p.i, i18n.T("バッククォート ` が閉じていません"))
				p.i = len(s)
				return false
			}
			p.i += e + 2
			continue
		case c == '$' && p.i+1 < len(s):
			plain = false
			switch s[p.i+1] {
			case '(':
				if !p.skipBalanced(p.i+1, '(', ')') {
					return false
				}
				continue
			case '{':
				if !p.skipBalanced(p.i+1, '{', '}') {
					return false
				}
				continue
			case '\'':
				j := p.i + 2
				for j < len(s) && s[j] != '\'' {
					if s[j] == '\\' {
						j++
					}
					j++
				}
				if j >= len(s) {
					p.add(p.i, i18n.T("引用符 $' が閉じていません"))
					p.i = len(s)
					return false
				}
				p.i = j + 1
				continue
			}
		case c == '=' || c == '+' && p.i+1 < len(s) && s[p.i+1] == '=':
			// name=(a b c): an array
			if c == '+' {
				p.i++
			}
			if p.i+1 < len(s) && s[p.i+1] == '(' {
				plain = false
				if !p.skipBalanced(p.i+1, '(', ')') {
					return false
				}
				continue
			}
		}
		p.i++
	}
	p.i = min(p.i, len(s))
	w := s[at:p.i]
	if p.skip {
		p.skip = false
		return true
	}
	if p.fnName {
		p.fnName, p.cmd = false, true
		return true
	}
	if p.cond {
		if w == "]]" {
			p.cond = false
		}
		return true
	}
	if p.inPat {
		if w == "esac" && plain && p.top() == "case" {
			p.pop()
			p.inPat, p.cmd = false, false
		}
		return true
	}
	if !p.cmd || !plain {
		p.cmd = false
		if p.top() == "case" && w == "in" && plain {
			p.inPat = true
		}
		return true
	}
	p.reserved(w, at)
	return true
}

// reserved handles a word where a command may begin.
func (p *shP) reserved(w string, at int) {
	switch w {
	case "if", "while", "until":
		kind := "if"
		if w != "if" {
			kind = "loop"
		}
		p.stack = append(p.stack, shOpen{kind, at})
		p.cmd = true
	case "then":
		if p.top() != "if" {
			p.add(at, i18n.T("'then' の前に 'if' がありません"))
		}
		p.cmd = true
	case "elif", "else":
		if p.top() != "if" {
			p.add(at, i18n.Tf("'%s' の前に 'if' がありません", w))
		}
		p.cmd = true
	case "fi":
		if p.top() == "if" {
			p.pop()
		} else {
			p.add(at, i18n.T("'fi' に対応する 'if' がありません"))
		}
		p.cmd = false
	case "for", "select":
		p.stack = append(p.stack, shOpen{"loop", at})
		p.cmd = false
		p.skip = true // the variable
	case "do":
		if p.top() != "loop" {
			p.add(at, i18n.T("'do' の前に 'for'/'while' がありません"))
		}
		p.cmd = true
	case "done":
		if p.top() == "loop" {
			p.pop()
		} else {
			p.add(at, i18n.T("'done' に対応する 'for'/'while' がありません"))
		}
		p.cmd = false
	case "case":
		p.stack = append(p.stack, shOpen{"case", at})
		p.cmd = false
	case "esac":
		if p.top() == "case" {
			p.pop()
		} else {
			p.add(at, i18n.T("'esac' に対応する 'case' がありません"))
		}
		p.cmd = false
	case "{":
		p.stack = append(p.stack, shOpen{"{", at})
		p.cmd = true
	case "}":
		if p.top() == "{" {
			p.pop()
		} else {
			p.add(at, i18n.T("'}' に対応する '{' がありません"))
		}
		p.cmd = false
	case "[[":
		p.cond = true
	case "function":
		p.fnName = true
	case "!", "time", "coproc":
		p.cmd = true
	default:
		// VAR=value command: still a command to come
		if k := strings.IndexByte(w, '='); k > 0 && isShName(w[:k]) {
			p.cmd = true
			return
		}
		p.cmd = false
	}
}

func isShName(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || i > 0 && c >= '0' && c <= '9') {
			return false
		}
	}
	return s != ""
}
