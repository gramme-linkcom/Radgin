package core

import (
	"radgin/i18n"
	"strings"
	"unicode"
)

// ---------------------------------------------------------------- PowerShell and SQL
//
// For these two only the shape is checked: strings, comments and brackets
// that are not closed or do not pair up.

type bracketScan struct {
	src   string
	i     int
	m     *posMap
	ds    []Diagnostic
	depth int
}

func newBracketScan(src string) *bracketScan {
	return &bracketScan{src: src, m: newPosMap(src), ds: []Diagnostic{}}
}

func (b *bracketScan) add(off int, msg string) {
	if len(b.ds) < 20 {
		b.ds = append(b.ds, b.m.diag(off, "error", msg))
	}
}

func lintPowerShell(src string) []Diagnostic {
	b := newBracketScan(src)
	b.code(0, 0)
	return b.ds
}

var psClose = map[byte]byte{'(': ')', '{': '}', '[': ']'}

// code reads PowerShell code from b.i up to the closing bracket closer (0:
// the end of the text); open is where that bracket was opened. It gives
// false when the reading cannot go on.
func (b *bracketScan) code(closer byte, open int) bool {
	s := b.src
	if b.depth++; b.depth > 300 {
		b.i = len(s)
		return false
	}
	defer func() { b.depth-- }()
	for b.i < len(s) {
		c := s[b.i]
		switch {
		case c == '`':
			b.i += 2
		case c == '<' && strings.HasPrefix(s[b.i:], "<#"):
			e := strings.Index(s[b.i+2:], "#>")
			if e < 0 {
				b.add(b.i, i18n.T("コメント <# が閉じていません（#> が必要です）"))
				b.i = len(s)
				return false
			}
			b.i += 2 + e + 2
		case c == '#' && (b.i == 0 || strings.IndexByte(" \t\r\n;(){},|", s[b.i-1]) >= 0):
			for b.i < len(s) && s[b.i] != '\n' {
				b.i++
			}
		case c == '@' && b.i+1 < len(s) && (s[b.i+1] == '"' || s[b.i+1] == '\'') && hereStart(s, b.i+2):
			q := s[b.i+1]
			e := strings.Index(s[b.i:], "\n"+string(q)+"@")
			if e < 0 {
				b.add(b.i, i18n.Tf("ヒアストリング @%[1]c が閉じていません（%[1]c@ が必要です）", q))
				b.i = len(s)
				return false
			}
			b.i += e + 3
		case c == '\'':
			start := b.i
			b.i++
			for {
				e := strings.IndexByte(s[b.i:], '\'')
				if e < 0 {
					b.add(start, i18n.T("文字列 ' が閉じていません"))
					b.i = len(s)
					return false
				}
				b.i += e + 1
				if b.i < len(s) && s[b.i] == '\'' { // '' is a quote in the string
					b.i++
					continue
				}
				break
			}
		case c == '"':
			if !b.double() {
				return false
			}
		case c == '$' && b.i+1 < len(s) && s[b.i+1] == '{': // ${name with ( or } in it}
			e := strings.IndexByte(s[b.i:], '}')
			if e < 0 {
				b.add(b.i, i18n.T("'${' が閉じていません"))
				b.i = len(s)
				return false
			}
			b.i += e + 1
		case c == '(' || c == '{' || c == '[':
			at := b.i
			b.i++
			if !b.code(psClose[c], at) {
				return false
			}
		case c == ')' || c == '}' || c == ']':
			if closer == 0 {
				b.add(b.i, i18n.Tf("'%s' に対応する開き括弧がありません", string(c)))
				b.i++
				continue
			}
			if c != closer {
				b.add(b.i, i18n.Tf("'%s' で閉じる必要があります（'%s' があります）", string(closer), string(c)))
				b.i = len(s)
				return false
			}
			b.i++
			return true
		default:
			b.i++
		}
	}
	if closer != 0 {
		o := byte('(')
		for k, v := range psClose {
			if v == closer {
				o = k
			}
		}
		b.add(open, i18n.Tf("'%s' が閉じていません", string(o)))
	}
	return false
}

// hereStart: after the @" at s[:j] only blanks come before the line end.
func hereStart(s string, j int) bool {
	for ; j < len(s); j++ {
		switch s[j] {
		case ' ', '\t', '\r':
		case '\n':
			return true
		default:
			return false
		}
	}
	return true
}

// double reads a "..." string (b.i is at its quote), whose $( ) holds code.
func (b *bracketScan) double() bool {
	s := b.src
	start := b.i
	b.i++
	for b.i < len(s) {
		switch c := s[b.i]; {
		case c == '`':
			b.i += 2
		case c == '"':
			b.i++
			if b.i < len(s) && s[b.i] == '"' { // "" is a quote in the string
				b.i++
				continue
			}
			return true
		case c == '$' && b.i+1 < len(s) && s[b.i+1] == '(':
			at := b.i + 1
			b.i += 2
			if !b.code(')', at) {
				return false
			}
		default:
			b.i++
		}
	}
	b.add(start, i18n.T("文字列 \" が閉じていません"))
	return false
}

// ---------------------------------------------------------------- SQL

// lintSQL reads the text twice: a backslash is an escape in MySQL and an
// ordinary character in standard SQL ('C:\'), so a mistake is reported only
// if the text is wrong either way.
func lintSQL(src string) []Diagnostic {
	plain := sqlScan(src, false)
	if len(plain) == 0 {
		return plain
	}
	if len(sqlScan(src, true)) == 0 {
		return []Diagnostic{}
	}
	return plain
}

func sqlScan(src string, escapes bool) []Diagnostic {
	b := newBracketScan(src)
	s := src
	var parens []int
	for b.i < len(s) {
		c := s[b.i]
		switch {
		case c == '-' && strings.HasPrefix(s[b.i:], "--"), c == '#' && b.sqlHashComment():
			for b.i < len(s) && s[b.i] != '\n' {
				b.i++
			}
		case c == '/' && strings.HasPrefix(s[b.i:], "/*"):
			e := strings.Index(s[b.i+2:], "*/")
			if e < 0 {
				b.add(b.i, i18n.T("コメント /* が閉じていません"))
				return b.ds
			}
			b.i += 2 + e + 2
		case c == '\'' || c == '"' || c == '`':
			if !b.sqlQuote(c, escapes) {
				return b.ds
			}
		case c == '$' && sqlDollarTag(s[b.i:]) != "":
			tag := sqlDollarTag(s[b.i:])
			e := strings.Index(s[b.i+len(tag):], tag)
			if e < 0 {
				b.add(b.i, i18n.Tf("ドル引用符 %s が閉じていません", tag))
				return b.ds
			}
			b.i += len(tag) + e + len(tag)
		case c == '[': // [identifier] (T-SQL): its brackets are not code
			if e := strings.IndexAny(s[b.i:min(len(s), b.i+130)], "]\n"); e > 0 && s[b.i+e] == ']' { // an identifier is short
				b.i += e + 1
			} else {
				b.i++
			}
		case c == '(':
			parens = append(parens, b.i)
			b.i++
		case c == ')':
			if len(parens) == 0 {
				b.add(b.i, i18n.T("')' に対応する '(' がありません"))
			} else {
				parens = parens[:len(parens)-1]
			}
			b.i++
		case c == ';':
			if len(parens) > 0 { // a statement ends inside a bracket
				b.add(parens[len(parens)-1], i18n.T("'(' が閉じていません"))
				parens = parens[:0]
			}
			b.i++
		default:
			b.i++
		}
	}
	for _, p := range parens {
		b.add(p, i18n.T("'(' が閉じていません"))
		break
	}
	return b.ds
}

// sqlHashComment: a "#" that begins a MySQL comment: at the start of a line
// and followed by a blank (T-SQL's #temp and PostgreSQL's #> are not).
func (b *bracketScan) sqlHashComment() bool {
	s := b.src
	if b.i+1 < len(s) && s[b.i+1] != ' ' && s[b.i+1] != '\t' {
		return false
	}
	for j := b.i - 1; j >= 0 && s[j] != '\n'; j-- {
		if s[j] != ' ' && s[j] != '\t' {
			return false
		}
	}
	return true
}

// sqlQuote skips a quoted string or identifier (b.i is at the quote). The
// quote doubled stays in it.
func (b *bracketScan) sqlQuote(q byte, escapes bool) bool {
	s := b.src
	j := b.i + 1
	for j < len(s) {
		switch {
		case escapes && s[j] == '\\':
			j += 2
			continue
		case s[j] == q:
			if j+1 < len(s) && s[j+1] == q {
				j += 2
				continue
			}
			b.i = j + 1
			return true
		}
		j++
	}
	b.add(b.i, i18n.Tf("文字列 %c が閉じていません", q))
	return false
}

// sqlDollarTag: the "$$" or "$name$" that opens a PostgreSQL string, "" if
// the text at the start of s is none.
func sqlDollarTag(s string) string {
	for j := 1; j < len(s); j++ {
		switch r := rune(s[j]); {
		case s[j] == '$':
			return s[:j+1]
		case r == '_' || unicode.IsLetter(r) || j > 1 && unicode.IsDigit(r):
		default:
			return ""
		}
	}
	return ""
}
