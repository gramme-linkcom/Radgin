package sense

import (
	"os"
	"strconv"
	"strings"
)

// ---------------------------------------------------------------- Condition="..."
//
// MSBuild's Condition on a PropertyGroup, ItemGroup, Reference, When ...:
// '$(Configuration)' == 'Debug', Exists('..\libs'), '$(X)' != '' And ... .
// Configuration is Debug and Platform AnyCPU unless the project says
// otherwise. A condition that cannot be read counts as true, the way
// everything counted before conditions were looked at.

func (m *msbuild) cond(expr, thisDir string) bool {
	if strings.TrimSpace(expr) == "" {
		return true
	}
	p := &condParser{m: m, dir: thisDir, s: m.expand(expr, thisDir)}
	v := p.or()
	p.space()
	if p.bad || p.i < len(p.s) {
		return true
	}
	return v
}

type condParser struct {
	m   *msbuild
	dir string
	s   string
	i   int
	bad bool
}

func (p *condParser) space() {
	for p.i < len(p.s) && strings.ContainsRune(" \t\r\n", rune(p.s[p.i])) {
		p.i++
	}
}

// word reads the keyword w (and, or) when it is next.
func (p *condParser) word(w string) bool {
	p.space()
	n := len(w)
	if p.i+n <= len(p.s) && strings.EqualFold(p.s[p.i:p.i+n], w) && (p.i+n == len(p.s) || !isIdent(rune(p.s[p.i+n]))) {
		p.i += n
		return true
	}
	return false
}

func (p *condParser) or() bool {
	v := p.and()
	for p.word("or") {
		r := p.and()
		v = v || r
	}
	return v
}

func (p *condParser) and() bool {
	v := p.not()
	for p.word("and") {
		r := p.not()
		v = v && r
	}
	return v
}

func (p *condParser) not() bool {
	p.space()
	if p.i < len(p.s) && p.s[p.i] == '!' && !strings.HasPrefix(p.s[p.i:], "!=") {
		p.i++
		return !p.not()
	}
	return p.cmp()
}

func (p *condParser) cmp() bool {
	p.space()
	if p.i < len(p.s) && p.s[p.i] == '(' {
		p.i++
		v := p.or()
		p.space()
		if p.i < len(p.s) && p.s[p.i] == ')' {
			p.i++
		} else {
			p.bad = true
		}
		return v
	}
	l, lt := p.operand()
	p.space()
	for _, op := range []string{"==", "!=", "<=", ">=", "<", ">"} {
		if !strings.HasPrefix(p.s[p.i:], op) {
			continue
		}
		p.i += len(op)
		r, _ := p.operand()
		if op == "==" || op == "!=" {
			eq := strings.EqualFold(l, r)
			if a, e1 := strconv.ParseFloat(l, 64); e1 == nil {
				if b, e2 := strconv.ParseFloat(r, 64); e2 == nil {
					eq = a == b
				}
			}
			return eq == (op == "==")
		}
		a, e1 := strconv.ParseFloat(l, 64)
		b, e2 := strconv.ParseFloat(r, 64)
		if e1 != nil || e2 != nil {
			p.bad = true
			return true
		}
		switch op {
		case "<":
			return a < b
		case "<=":
			return a <= b
		case ">":
			return a > b
		}
		return a >= b
	}
	// no operator: a function's answer, or the words true / false
	switch strings.ToLower(l) {
	case "true", "on", "yes":
		return true
	case "false", "off", "no":
		return false
	}
	if !lt { // a function returned "true" or "false"
		return strings.EqualFold(l, "true")
	}
	p.bad = true
	return true
}

// operand reads 'text', a number or a word, or a function call
// (Exists('path'), HasTrailingSlash('x')); quoted tells which it was.
func (p *condParser) operand() (v string, quoted bool) {
	p.space()
	if p.i >= len(p.s) {
		p.bad = true
		return "", false
	}
	if c := p.s[p.i]; c == '\'' || c == '"' {
		j := strings.IndexByte(p.s[p.i+1:], c)
		if j < 0 {
			p.bad = true
			p.i = len(p.s)
			return "", true
		}
		v = p.s[p.i+1 : p.i+1+j]
		p.i += j + 2
		return v, true
	}
	st := p.i
	for p.i < len(p.s) && (isIdent(rune(p.s[p.i])) || strings.ContainsRune(".-+", rune(p.s[p.i]))) {
		p.i++
	}
	word := p.s[st:p.i]
	if word == "" {
		p.bad = true
		p.i = len(p.s)
		return "", false
	}
	p.space()
	if p.i < len(p.s) && p.s[p.i] == '(' { // a function
		j := strings.IndexByte(p.s[p.i:], ')')
		if j < 0 {
			p.bad = true
			p.i = len(p.s)
			return "", false
		}
		arg := strings.Trim(strings.TrimSpace(p.s[p.i+1:p.i+j]), `'"`)
		p.i += j + 1
		switch strings.ToLower(word) {
		case "exists":
			if arg == "" {
				return "false", false
			}
			_, err := os.Stat(resolvePath(arg, p.dir))
			return strconv.FormatBool(err == nil), false
		case "hastrailingslash":
			return strconv.FormatBool(strings.HasSuffix(arg, "/") || strings.HasSuffix(arg, `\`)), false
		}
		p.bad = true
		return "", false
	}
	return word, false
}
