package editor

import (
	"strings"
	"unicode"
)

// ---------------------------------------------------------------- Typst
//
// A .typ file is markup with code in it: "#let", "#set text(size: 12pt)",
// "#figure(image("a.png"))". The colouring is by line (no state beyond an
// open block comment or raw block), so a code block that spans lines is
// coloured as markup on its later lines: close enough, and nothing runs.

var (
	typstKeywords = words("let set show import include if else for while in return break continue context and or not none auto true false as")
	typstFuncs    = words("heading text par page align block box grid table figure image list enum terms link ref cite bibliography outline footnote strong emph raw math equation lorem numbering counter state query pad stack rect square circle ellipse line polygon path curve v h pagebreak colbreak columns place move scale rotate repeat rgb luma cmyk color gradient pattern datetime duration calc str int float bool array dictionary range type repr panic assert eval read json yaml toml csv xml bytes version regex label metadata layout measure hide upper lower smallcaps strike underline overline sub super highlight quote title document sym emoji lower upper")

	LangTypst = &LangDef{Name: "Typst", typst: true,
		lineComments: []string{"//"}, blockStart: "/*", blockEnd: "*/", quotes: "\"",
		keywords: typstKeywords, types: typstFuncs}
)

func isTypstIdent(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-'
}

func lexTypst(line []rune, st uint8, out []span) ([]span, uint8) {
	n := len(line)
	p := 0 // the start of the text not yet pushed (it is plain)
	put := func(s, e int, k tokKind) {
		if e <= s {
			return
		}
		if s > p {
			out = append(out, span{p, s, tkIdent})
		}
		out = append(out, span{s, e, k})
		p = e
	}
	at := func(i int) rune {
		if i >= 0 && i < n {
			return line[i]
		}
		return 0
	}
	find := func(i int, s string) int { // the index just past s, from i; -1 when absent
		rs := []rune(s)
	outer:
		for ; i+len(rs) <= n; i++ {
			for k, r := range rs {
				if line[i+k] != r {
					continue outer
				}
			}
			return i + len(rs)
		}
		return -1
	}
	i := 0
	switch st {
	case lsBlock: // inside /* ... */
		j := find(0, "*/")
		if j < 0 {
			put(0, n, tkComment)
			return out, lsBlock
		}
		put(0, j, tkComment)
		i = j
	case lsFence: // inside a ``` block
		put(0, n, tkString)
		if strings.HasPrefix(strings.TrimSpace(string(line)), "```") {
			return out, lsNormal
		}
		return out, lsFence
	}
	// the start of a line: a heading, or a list marker
	k := i
	for k < n && (line[k] == ' ' || line[k] == '\t') {
		k++
	}
	if i == 0 && at(k) == '=' {
		e := k
		for e < n && line[e] == '=' {
			e++
		}
		if e == n || line[e] == ' ' || line[e] == '\t' {
			put(k, n, tkKeyword)
			return out, lsNormal
		}
	}
	if i == 0 && (at(k) == '-' || at(k) == '+' || at(k) == '/') && at(k+1) == ' ' {
		put(k, k+1, tkPunct)
		i = k + 1
	}

	// what each open bracket holds: 'c' code, 'm' markup. Outside any, markup.
	var stack []byte
	codeLine := false // after #let, #set, #if ...: the rest of the line is code
	code := func() bool {
		if len(stack) > 0 {
			return stack[len(stack)-1] == 'c'
		}
		return codeLine
	}
	pending := false // a '#' expression was just read: a bracket after it holds its arguments
	for i < n {
		r := line[i]
		isCode := code()
		next := at(i + 1)
		switch {
		case r == '/' && next == '/' && at(i-1) != ':':
			put(i, n, tkComment)
			return out, lsNormal
		case r == '/' && next == '*':
			j := find(i+2, "*/")
			if j < 0 {
				put(i, n, tkComment)
				return out, lsBlock
			}
			put(i, j, tkComment)
			i = j
		case r == '`':
			if next == '`' && at(i+2) == '`' {
				j := find(i+3, "```")
				if j < 0 {
					put(i, n, tkString)
					return out, lsFence
				}
				put(i, j, tkString)
				i = j
			} else {
				j := find(i+1, "`")
				if j < 0 {
					j = n
				}
				put(i, j, tkString)
				i = j
			}
		case r == '"' && (isCode || pending || len(stack) > 0):
			j := i + 1
			for j < n && line[j] != '"' {
				if line[j] == '\\' {
					j++
				}
				j++
			}
			if j < n {
				put(i, j+1, tkString)
				i = j + 1
			} else {
				i++
			}
		case r == '$':
			j := i + 1
			for j < n && line[j] != '$' {
				if line[j] == '\\' {
					j++
				}
				j++
			}
			j = min(j+1, n)
			put(i, j, tkType)
			i = j
		case r == '#' && !isCode:
			j := i + 1
			for j < n && isTypstIdent(line[j]) {
				j++
			}
			word := string(line[i+1 : j])
			switch {
			case j == i+1: // "#(", "#{", "#[": code starts at the bracket
				put(i, i+1, tkKeyword)
				pending = true
			case typstKeywords[word]:
				put(i, j, tkKeyword)
				codeLine = true
			case at(j) == '(' || at(j) == '[':
				put(i, j, tkFunc)
				pending = true
			default:
				put(i, j, tkType)
				// a method chain: #x.len(), #p.name
				for at(j) == '.' && unicode.IsLetter(at(j+1)) {
					e := j + 1
					for e < n && isTypstIdent(line[e]) {
						e++
					}
					if at(e) == '(' {
						put(j, e, tkFunc)
						pending = true
					} else {
						put(j, e, tkType)
					}
					j = e
				}
			}
			i = j
		case r == '@' && unicode.IsLetter(next) && !isCode:
			j := i + 1
			for j < n && (isTypstIdent(line[j]) || line[j] == ':' && unicode.IsLetter(at(j+1))) {
				j++
			}
			put(i, j, tkPreproc)
			i = j
		case r == '<' && unicode.IsLetter(next) && !isCode:
			j := i + 1
			for j < n && isTypstIdent(line[j]) {
				j++
			}
			if at(j) == '>' {
				put(i, j+1, tkPreproc)
				i = j + 1
			} else {
				i++
			}
		case r == '(' || r == '{':
			if isCode || pending {
				stack = append(stack, 'c')
			}
			pending = false
			i++
		case r == '[':
			if isCode || pending {
				stack = append(stack, 'm')
			}
			pending = false
			i++
		case r == ')' || r == '}' || r == ']':
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
				if len(stack) == 0 && at(i+1) == '[' { // #f(x)[body]
					pending = true
				}
			}
			i++
		case isCode && (unicode.IsLetter(r) || r == '_'):
			j := i
			for j < n && isTypstIdent(line[j]) {
				j++
			}
			word := string(line[i:j])
			switch {
			case typstKeywords[word]:
				put(i, j, tkKeyword)
			case at(j) == '(':
				put(i, j, tkFunc)
			case at(j) == ':' && at(j+1) != ':':
				put(i, j, tkType) // a named argument: size: 12pt
			case typstFuncs[word]:
				put(i, j, tkType)
			}
			i = j
		case isCode && unicode.IsDigit(r):
			j := i
			for j < n && (unicode.IsDigit(line[j]) || line[j] == '.' || unicode.IsLetter(line[j]) || line[j] == '%') {
				j++
			}
			put(i, j, tkNumber)
			i = j
		default:
			if !(r == ' ' || r == '\t') {
				pending = false
			}
			i++
		}
	}
	if p < n {
		out = append(out, span{p, n, tkIdent})
	}
	return out, lsNormal
}
