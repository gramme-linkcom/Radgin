package core

import (
	"radgin/i18n"
	"regexp"
	"strings"
	"unicode/utf8"
)

// ---------------------------------------------------------------- TOML
//
// A reader for TOML 1.0 (toml.io/en/v1.0.0) that only checks: the keys, the
// values and the tables, and that no key or table is defined twice. It stops
// at the first mistake in a line, and goes on with the next line.

var (
	tomlInt      = regexp.MustCompile(`^[+-]?(0|[1-9](_?[0-9])*)$`)
	tomlHexOctBn = regexp.MustCompile(`^0(x[0-9A-Fa-f](_?[0-9A-Fa-f])*|o[0-7](_?[0-7])*|b[01](_?[01])*)$`)
	tomlFloat    = regexp.MustCompile(`^[+-]?(0|[1-9](_?[0-9])*)(\.[0-9](_?[0-9])*)?([eE][+-]?[0-9](_?[0-9])*)?$`)
	tomlDate     = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	tomlTime     = regexp.MustCompile(`^\d{2}:\d{2}:\d{2}(\.\d+)?$`)
	tomlDateTime = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}[Tt ]\d{2}:\d{2}:\d{2}(\.\d+)?([Zz]|[+-]\d{2}:\d{2})?$`)
)

// tnode is a table (or an array of tables, an inline table, a value) of the
// document, to find what is defined twice.
type tnode struct {
	kids     map[string]*tnode
	kind     byte // 't' table, 'a' array of tables, 'i' inline table, 'v' value (also a static array)
	explicit bool // defined by a [header]
	dotted   bool // made by a dotted key
	last     *tnode
}

func newT(kind byte) *tnode { return &tnode{kind: kind, kids: map[string]*tnode{}} }

type tomlErr struct {
	line, col int
	msg       string
}

type tomlP struct {
	src  []string // the lines
	ln   int      // the current line (0-based)
	s    string   // its text
	i    int      // the byte offset in s
	root *tnode
	cur  *tnode
}

func (p *tomlP) fail(msg string) {
	panic(tomlErr{p.ln + 1, utf8.RuneCountInString(p.s[:min(p.i, len(p.s))]) + 1, msg})
}

// lintTOML finds the mistakes of a TOML text, one at most per line.
func lintTOML(src string) (ds []Diagnostic) {
	ds = []Diagnostic{}
	p := &tomlP{src: strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n"), root: newT('t')}
	p.cur = p.root
	for p.ln = 0; p.ln < len(p.src); p.ln++ {
		func() {
			defer func() {
				if e := recover(); e != nil {
					te, ok := e.(tomlErr)
					if !ok {
						panic(e)
					}
					ds = append(ds, Diagnostic{Line: te.line, Col: te.col, Severity: "error", Message: "TOML: " + te.msg})
				}
			}()
			p.s, p.i = p.src[p.ln], 0
			p.statement()
		}()
		if len(ds) >= 30 {
			break
		}
	}
	return ds
}

func (p *tomlP) ws() {
	for p.i < len(p.s) && (p.s[p.i] == ' ' || p.s[p.i] == '\t') {
		p.i++
	}
}

func (p *tomlP) eol() {
	p.ws()
	if p.i < len(p.s) && p.s[p.i] != '#' {
		p.fail(i18n.T("行の終わりに余計な文字があります"))
	}
}

func (p *tomlP) statement() {
	p.ws()
	if p.i >= len(p.s) || p.s[p.i] == '#' {
		return
	}
	if p.s[p.i] == '[' {
		p.header()
		return
	}
	path := p.key()
	p.ws()
	if p.i >= len(p.s) || p.s[p.i] != '=' {
		p.fail(i18n.T("'=' が必要です"))
	}
	p.i++
	p.ws()
	n := p.value()
	p.eol()
	p.assign(p.cur, path, n)
}

// assign puts a value at the dotted key path below table t.
func (p *tomlP) assign(t *tnode, path []string, v *tnode) {
	for _, k := range path[:len(path)-1] {
		c := t.kids[k]
		switch {
		case c == nil:
			c = newT('t')
			c.dotted = true
			t.kids[k] = c
		case c.kind == 'a':
			p.fail(i18n.Tf("'%s' は配列として定義済みです", k))
		case c.kind != 't' || c.explicit:
			p.fail(i18n.Tf("'%s' は定義済みです", k))
		}
		t = c
	}
	k := path[len(path)-1]
	if t.kids[k] != nil {
		p.fail(i18n.Tf("キー '%s' が重複しています", k))
	}
	t.kids[k] = v
}

func (p *tomlP) header() {
	array := strings.HasPrefix(p.s[p.i:], "[[")
	p.i++
	if array {
		p.i++
	}
	p.ws()
	path := p.key()
	p.ws()
	closer := "]"
	if array {
		closer = "]]"
	}
	if !strings.HasPrefix(p.s[p.i:], closer) {
		p.fail(i18n.Tf("'%s' が必要です", closer))
	}
	p.i += len(closer)
	p.eol()
	t := p.root
	for _, k := range path[:len(path)-1] {
		c := t.kids[k]
		switch {
		case c == nil:
			c = newT('t')
			t.kids[k] = c
		case c.kind == 'a':
			c = c.last
		case c.kind != 't':
			p.fail(i18n.Tf("'%s' は表ではありません", k))
		}
		t = c
	}
	k := path[len(path)-1]
	c := t.kids[k]
	if array {
		if c == nil {
			c = newT('a')
			t.kids[k] = c
		} else if c.kind != 'a' {
			p.fail(i18n.Tf("'%s' は配列の表ではありません", k))
		}
		c.last = newT('t')
		c.last.explicit = true
		p.cur = c.last
		return
	}
	switch {
	case c == nil:
		c = newT('t')
		t.kids[k] = c
	case c.kind != 't' || c.explicit || c.dotted:
		p.fail(i18n.Tf("表 [%s] が重複しています", strings.Join(path, ".")))
	}
	c.explicit = true
	p.cur = c
}

// key reads a bare, quoted or dotted key.
func (p *tomlP) key() []string {
	var path []string
	for {
		p.ws()
		if p.i >= len(p.s) {
			p.fail(i18n.T("キーがありません"))
		}
		switch c := p.s[p.i]; {
		case c == '"':
			path = append(path, p.basicString())
		case c == '\'':
			path = append(path, p.literalString())
		default:
			j := p.i
			for j < len(p.s) && (p.s[j] >= 'a' && p.s[j] <= 'z' || p.s[j] >= 'A' && p.s[j] <= 'Z' || p.s[j] >= '0' && p.s[j] <= '9' || p.s[j] == '_' || p.s[j] == '-') {
				j++
			}
			if j == p.i {
				p.fail(i18n.T("キーに使えない文字です"))
			}
			path = append(path, p.s[p.i:j])
			p.i = j
		}
		p.ws()
		if p.i < len(p.s) && p.s[p.i] == '.' {
			p.i++
			continue
		}
		return path
	}
}

func (p *tomlP) basicString() string {
	p.i++ // "
	var b strings.Builder
	for p.i < len(p.s) {
		switch c := p.s[p.i]; {
		case c == '"':
			p.i++
			return b.String()
		case c == '\\':
			p.escape()
		case c < 0x20 && c != '\t' || c == 0x7f:
			p.fail(i18n.T("文字列に使えない制御文字があります"))
		default:
			b.WriteByte(c)
			p.i++
		}
	}
	p.fail(i18n.T("文字列が閉じていません"))
	return ""
}

// escape reads the escape sequence at p.i (a backslash).
func (p *tomlP) escape() {
	p.i++
	if p.i >= len(p.s) {
		p.fail(i18n.T("エスケープが途中で終わっています"))
	}
	switch c := p.s[p.i]; c {
	case 'b', 't', 'n', 'f', 'r', '"', '\\', 'e':
		p.i++
	case 'u', 'U', 'x':
		n := map[byte]int{'u': 4, 'U': 8, 'x': 2}[c]
		for k := 1; k <= n; k++ {
			if p.i+k >= len(p.s) || !strings.ContainsRune("0123456789abcdefABCDEF", rune(p.s[p.i+k])) {
				p.fail(i18n.Tf("\\%c の後に %d 桁の16進数が必要です", c, n))
			}
		}
		p.i += n + 1
	default:
		p.fail(i18n.Tf("使えないエスケープ \\%c です", c))
	}
}

func (p *tomlP) literalString() string {
	p.i++
	j := strings.IndexByte(p.s[p.i:], '\'')
	if j < 0 {
		p.fail(i18n.T("文字列が閉じていません"))
	}
	s := p.s[p.i : p.i+j]
	for k := 0; k < len(s); k++ {
		if s[k] < 0x20 && s[k] != '\t' || s[k] == 0x7f {
			p.i += k
			p.fail(i18n.T("文字列に使えない制御文字があります"))
		}
	}
	p.i += j + 1
	return s
}

// multiline reads a """...""" or ”'...”' string that starts at p.i, over
// as many lines as it takes.
func (p *tomlP) multiline(q byte) {
	startLn := p.ln
	p.i += 3
	for {
		for p.i < len(p.s) {
			c := p.s[p.i]
			switch {
			case c == q && strings.HasPrefix(p.s[p.i:], strings.Repeat(string(q), 3)):
				p.i += 3
				for p.i < len(p.s) && p.s[p.i] == q { // up to two more quotes may end it
					p.i++
				}
				return
			case c == '\\' && q == '"':
				if strings.TrimSpace(p.s[p.i+1:]) == "" { // a line ending backslash
					p.i = len(p.s)
					continue
				}
				p.escape()
			case c < 0x20 && c != '\t' || c == 0x7f:
				p.fail(i18n.T("文字列に使えない制御文字があります"))
			default:
				p.i++
			}
		}
		if p.ln+1 >= len(p.src) {
			p.ln, p.s, p.i = startLn, p.src[startLn], 0
			p.fail(i18n.T("複数行の文字列が閉じていません"))
		}
		p.ln++
		p.s, p.i = p.src[p.ln], 0
	}
}

// value reads a value and returns its place in the document.
func (p *tomlP) value() *tnode {
	if p.i >= len(p.s) {
		p.fail(i18n.T("値がありません"))
	}
	switch c := p.s[p.i]; {
	case c == '"':
		if strings.HasPrefix(p.s[p.i:], `"""`) {
			p.multiline('"')
		} else {
			p.basicString()
		}
		return newT('v')
	case c == '\'':
		if strings.HasPrefix(p.s[p.i:], `'''`) {
			p.multiline('\'')
		} else {
			p.literalString()
		}
		return newT('v')
	case c == '[':
		p.i++
		for {
			p.skipBlank()
			if p.i < len(p.s) && p.s[p.i] == ']' {
				p.i++
				return newT('v')
			}
			p.value()
			p.skipBlank()
			if p.i < len(p.s) && p.s[p.i] == ',' {
				p.i++
				continue
			}
			if p.i < len(p.s) && p.s[p.i] == ']' {
				p.i++
				return newT('v')
			}
			p.fail(i18n.T("配列の ',' か ']' が必要です"))
		}
	case c == '{':
		p.i++
		t := newT('i')
		p.ws()
		if p.i < len(p.s) && p.s[p.i] == '}' {
			p.i++
			return t
		}
		for {
			path := p.key()
			p.ws()
			if p.i >= len(p.s) || p.s[p.i] != '=' {
				p.fail(i18n.T("'=' が必要です"))
			}
			p.i++
			p.ws()
			v := p.value()
			p.assignInline(t, path, v)
			p.ws()
			if p.i < len(p.s) && p.s[p.i] == ',' {
				p.i++
				p.ws()
				if p.i < len(p.s) && p.s[p.i] == '}' {
					p.fail(i18n.T("インラインテーブルの最後に ',' は置けません"))
				}
				continue
			}
			if p.i < len(p.s) && p.s[p.i] == '}' {
				p.i++
				return t
			}
			p.fail(i18n.T("インラインテーブルの ',' か '}' が必要です（1 行で書きます）"))
		}
	}
	// a number, a boolean or a date: up to a delimiter
	j := p.i
	for j < len(p.s) && !strings.ContainsRune(" \t,]}#", rune(p.s[j])) {
		j++
	}
	w := p.s[p.i:j]
	if w == "" {
		p.fail(i18n.T("値がありません"))
	}
	if j < len(p.s) && p.s[j] == ' ' && (tomlDate.MatchString(w)) && j+1 < len(p.s) && p.s[j+1] >= '0' && p.s[j+1] <= '9' { // a date and a time with a space
		k := j + 1
		for k < len(p.s) && !strings.ContainsRune(" \t,]}#", rune(p.s[k])) {
			k++
		}
		w, j = p.s[p.i:k], k
	}
	if !tomlScalar(w) {
		p.fail(i18n.Tf("値 '%s' を読めません（文字列は \" で囲みます）", w))
	}
	p.i = j
	return newT('v')
}

func tomlScalar(w string) bool {
	switch w {
	case "true", "false", "inf", "+inf", "-inf", "nan", "+nan", "-nan":
		return true
	}
	return tomlInt.MatchString(w) || tomlHexOctBn.MatchString(w) || tomlFloat.MatchString(w) ||
		tomlDate.MatchString(w) || tomlTime.MatchString(w) || tomlDateTime.MatchString(w)
}

// skipBlank skips white space, comments and line ends inside an array.
func (p *tomlP) skipBlank() {
	for {
		p.ws()
		if p.i < len(p.s) && p.s[p.i] != '#' {
			return
		}
		if p.ln+1 >= len(p.src) {
			p.i = len(p.s)
			p.fail(i18n.T("配列が閉じていません"))
		}
		p.ln++
		p.s, p.i = p.src[p.ln], 0
	}
}

func (p *tomlP) assignInline(t *tnode, path []string, v *tnode) {
	for _, k := range path[:len(path)-1] {
		c := t.kids[k]
		if c == nil {
			c = newT('t')
			c.dotted = true
			t.kids[k] = c
		} else if c.kind != 't' || c.explicit {
			p.fail(i18n.Tf("'%s' は定義済みです", k))
		}
		t = c
	}
	k := path[len(path)-1]
	if t.kids[k] != nil {
		p.fail(i18n.Tf("キー '%s' が重複しています", k))
	}
	t.kids[k] = v
}
