package core

import (
	"encoding/xml"
	"io"
	"radgin/i18n"
	"sort"
	"strings"
	"unicode/utf8"
)

// ---------------------------------------------------------------- positions

// posMap turns a byte offset of a text into its line and column (1-based,
// the column counts characters).
type posMap struct {
	src    string
	starts []int
}

func newPosMap(src string) *posMap {
	m := &posMap{src: src, starts: []int{0}}
	for i := 0; i < len(src); i++ {
		if src[i] == '\n' {
			m.starts = append(m.starts, i+1)
		}
	}
	return m
}

func (m *posMap) at(off int) (line, col int) {
	off = max(0, min(off, len(m.src)))
	l := sort.Search(len(m.starts), func(i int) bool { return m.starts[i] > off }) - 1
	return l + 1, utf8.RuneCountInString(m.src[m.starts[l]:off]) + 1
}

func (m *posMap) diag(off int, sev, msg string) Diagnostic {
	l, c := m.at(off)
	return Diagnostic{Line: l, Col: c, Severity: sev, Message: msg}
}

// ---------------------------------------------------------------- XML

// lintXML finds the first well-formedness mistake of an XML text (the
// standard library's strict reader).
func lintXML(src string) []Diagnostic {
	if strings.TrimSpace(src) == "" {
		return []Diagnostic{}
	}
	d := xml.NewDecoder(strings.NewReader(src))
	d.Strict = true
	d.CharsetReader = func(label string, in io.Reader) (io.Reader, error) { return in, nil } // the text is read as it is
	for {
		_, err := d.Token()
		if err == io.EOF {
			return []Diagnostic{}
		}
		if err != nil {
			m := newPosMap(src)
			msg, line := err.Error(), 0
			if se, ok := err.(*xml.SyntaxError); ok {
				msg, line = xmlMsg(se.Msg), se.Line
			}
			l, c := m.at(max(int(d.InputOffset())-1, 0))
			if line > 0 && line != l { // the reader had read on past the line of the mistake
				l, c = line, 1
			}
			return []Diagnostic{{Line: l, Col: c, Severity: "error", Message: "XML: " + msg}}
		}
	}
}

func xmlMsg(m string) string {
	switch {
	case m == "unexpected EOF":
		return i18n.T("ファイルが途中で終わっています（閉じていないタグがあります）")
	case strings.HasPrefix(m, "element <") && strings.Contains(m, "> closed by </"):
		return m + i18n.T("（開始タグと終了タグが対応していません）")
	case strings.HasPrefix(m, "unexpected end element </"):
		return m + i18n.T("（対応する開始タグがありません）")
	case strings.HasPrefix(m, "invalid character entity"):
		return m + i18n.T("（'&' は &amp; と書きます）")
	}
	return m
}

// ---------------------------------------------------------------- HTML
//
// HTML is forgiving, so what is told here is a warning: the end tags that
// match nothing and the elements left open, as a browser would silently put
// right. Tags whose end tag may be left out (li, p, td ...) are let be.

var (
	htmlVoid = setOf("area base br col embed hr img input link meta param source track wbr keygen command menuitem basefont bgsound frame")
	htmlRaw  = setOf("script style textarea title xmp plaintext noscript")
	// end tag optional: not told when left open or closed by what follows
	htmlOptional = setOf("html head body p li dt dd tr td th thead tbody tfoot colgroup caption option optgroup rt rp")
	// start tags that end an open <p>
	htmlEndsP = setOf("address article aside blockquote details div dl fieldset figcaption figure footer form h1 h2 h3 h4 h5 h6 header hgroup hr main menu nav ol p pre section table ul")
)

func setOf(words string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(words) {
		m[w] = true
	}
	return m
}

type htmlOpen struct {
	name string
	off  int
}

func lintHTML(src string) []Diagnostic {
	ds := []Diagnostic{}
	m := newPosMap(src)
	var stack []htmlOpen
	add := func(off int, sev, msg string) {
		if len(ds) < 50 {
			ds = append(ds, m.diag(off, sev, msg))
		}
	}
	topIs := func(names ...string) bool {
		if len(stack) == 0 {
			return false
		}
		for _, n := range names {
			if stack[len(stack)-1].name == n {
				return true
			}
		}
		return false
	}
	i := 0
	for i < len(src) {
		j := strings.IndexByte(src[i:], '<')
		if j < 0 {
			break
		}
		i += j
		rest := src[i:]
		switch {
		case strings.HasPrefix(rest, "<!--"):
			e := strings.Index(rest[4:], "-->")
			if e < 0 {
				add(i, "error", i18n.T("コメントが閉じていません"))
				i = len(src)
				continue
			}
			i += 4 + e + 3
		case strings.HasPrefix(rest, "<![CDATA["):
			e := strings.Index(rest, "]]>")
			if e < 0 {
				i = len(src)
				continue
			}
			i += e + 3
		case strings.HasPrefix(rest, "<!") || strings.HasPrefix(rest, "<?"):
			e := strings.IndexByte(rest, '>')
			if e < 0 {
				i = len(src)
				continue
			}
			i += e + 1
		case strings.HasPrefix(rest, "</") && len(rest) > 2 && isAlpha(rest[2]):
			k := 2
			for k < len(rest) && !strings.ContainsRune(" \t\r\n/>", rune(rest[k])) {
				k++
			}
			name := strings.ToLower(rest[2:k])
			e := strings.IndexByte(rest[k:], '>')
			if e < 0 {
				add(i, "error", i18n.Tf("終了タグ </%s が閉じていません", name))
				i = len(src)
				continue
			}
			at := i
			i += k + e + 1
			found := -1
			for s := len(stack) - 1; s >= 0; s-- {
				if stack[s].name == name {
					found = s
					break
				}
			}
			if found < 0 {
				if name != "p" && name != "br" && !htmlVoid[name] {
					add(at, "warning", i18n.Tf("</%s> に対応する開始タグがありません", name))
				}
				continue
			}
			for s := len(stack) - 1; s > found; s-- {
				if !htmlOptional[stack[s].name] {
					add(stack[s].off, "warning", i18n.Tf("<%s> が閉じられていません（</%s> で閉じています）", stack[s].name, name))
				}
			}
			stack = stack[:found]
		case len(rest) > 1 && isAlpha(rest[1]):
			k := 1
			for k < len(rest) && !strings.ContainsRune(" \t\r\n/>", rune(rest[k])) {
				k++
			}
			name := strings.ToLower(rest[1:k])
			// the attributes, up to the ">" that is not in quotes
			selfClose, end := false, -1
			var quote byte
			qAt := 0
			for p := k; p < len(rest); p++ {
				c := rest[p]
				switch {
				case quote != 0:
					if c == quote {
						quote = 0
					}
				case c == '"' || c == '\'':
					if p > 0 && rest[p-1] == '=' {
						quote, qAt = c, p
					}
				case c == '>':
					end = p
					selfClose = p > 0 && rest[p-1] == '/'
				}
				if end >= 0 {
					break
				}
			}
			if end < 0 {
				if quote != 0 {
					add(i+qAt, "error", i18n.T("属性の引用符が閉じていません"))
				} else {
					add(i, "error", i18n.Tf("タグ <%s が閉じていません（'>' がありません）", name))
				}
				i = len(src)
				continue
			}
			at := i
			i += end + 1
			switch {
			case name == "p" || htmlEndsP[name]:
				if topIs("p") {
					stack = stack[:len(stack)-1]
				}
			case name == "li":
				if topIs("li") {
					stack = stack[:len(stack)-1]
				}
			case name == "dt" || name == "dd":
				if topIs("dt", "dd") {
					stack = stack[:len(stack)-1]
				}
			case name == "tr":
				for topIs("td", "th", "tr") {
					stack = stack[:len(stack)-1]
				}
			case name == "td" || name == "th":
				for topIs("td", "th") {
					stack = stack[:len(stack)-1]
				}
			case name == "thead" || name == "tbody" || name == "tfoot":
				for topIs("td", "th", "tr", "thead", "tbody", "tfoot") {
					stack = stack[:len(stack)-1]
				}
			case name == "option":
				if topIs("option") {
					stack = stack[:len(stack)-1]
				}
			}
			if htmlVoid[name] || selfClose {
				continue
			}
			if htmlRaw[name] {
				e := indexFold(src[i:], "</"+name)
				if e < 0 {
					add(at, "warning", i18n.Tf("<%s> が閉じられていません", name))
					i = len(src)
					continue
				}
				i += e // the end tag is read next
			}
			stack = append(stack, htmlOpen{name, at})
		default:
			i++
		}
	}
	for _, o := range stack {
		if !htmlOptional[o.name] {
			add(o.off, "warning", i18n.Tf("<%s> が閉じられていません", o.name))
		}
	}
	sort.SliceStable(ds, func(a, b int) bool {
		return ds[a].Line < ds[b].Line || ds[a].Line == ds[b].Line && ds[a].Col < ds[b].Col
	})
	return ds
}

func isAlpha(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// indexFold is strings.Index that ignores the case of ASCII letters in sub
// (sub is lower case).
func indexFold(s, sub string) int {
	n := len(sub)
	for i := 0; i+n <= len(s); i++ {
		if s[i] == '<' && strings.EqualFold(s[i:i+n], sub) {
			return i
		}
	}
	return -1
}

// ---------------------------------------------------------------- CSS
//
// Brackets, strings and comments that are not closed, and a declaration
// with no ":" ("color red;").

func lintCSS(src string) []Diagnostic {
	ds := []Diagnostic{}
	m := newPosMap(src)
	add := func(off int, sev, msg string) {
		if len(ds) < 50 {
			ds = append(ds, m.diag(off, sev, msg))
		}
	}
	type open struct {
		c   byte
		off int
	}
	var stack []open
	segStart, segColon, segText := 0, false, false // the current statement: where it starts, a ":" in it, anything but blanks
	endSeg := func(at int, terminated bool) {
		if terminated && segText && !segColon {
			s := strings.TrimSpace(src[segStart:at])
			if s != "" && s[0] != '@' && s[0] != '$' && !strings.Contains(s, "{") && len(stack) > 0 && stack[len(stack)-1].c == '{' {
				add(segStart+len(src[segStart:at])-len(strings.TrimLeft(src[segStart:at], " \t\r\n")), "warning", i18n.T("宣言に ':' がありません"))
			}
		}
		segStart, segColon, segText = at+1, false, false
	}
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch {
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			e := strings.Index(src[i+2:], "*/")
			if e < 0 {
				add(i, "error", i18n.T("コメントが閉じていません"))
				return ds
			}
			i += 2 + e + 1
		case c == '"' || c == '\'':
			j := i + 1
			for j < len(src) && src[j] != c && src[j] != '\n' {
				if src[j] == '\\' {
					j++
				}
				j++
			}
			if j >= len(src) || src[j] != c {
				add(i, "error", i18n.T("文字列が閉じていません"))
				if j < len(src) {
					i = j
				} else {
					return ds
				}
				continue
			}
			segText = true
			i = j
		case c == '(' || c == '[' || c == '{':
			if c == '(' && i >= 3 && strings.EqualFold(src[i-3:i], "url") {
				if k := i + 1; true { // url( ... ): the inside is a name or a string
					for k < len(src) && (src[k] == ' ' || src[k] == '\t' || src[k] == '\n') {
						k++
					}
					if k < len(src) && src[k] != '"' && src[k] != '\'' {
						e := strings.IndexByte(src[k:], ')')
						if e < 0 {
							add(i, "error", i18n.T("'(' が閉じていません"))
							return ds
						}
						i = k + e
						segText = true
						continue
					}
				}
			}
			stack = append(stack, open{c, i})
			if c == '{' {
				segStart, segColon, segText = i+1, false, false
			} else {
				segText = true
			}
		case c == ')' || c == ']' || c == '}':
			want := map[byte]byte{')': '(', ']': '[', '}': '{'}[c]
			if len(stack) == 0 {
				add(i, "error", i18n.Tf("'%s' に対応する開き括弧がありません", string(c)))
				continue
			}
			top := stack[len(stack)-1]
			if top.c != want {
				add(i, "error", i18n.Tf("'%s' を '%s' で閉じています", string(top.c), string(c)))
				continue
			}
			if c == '}' {
				endSeg(i, false)
			}
			stack = stack[:len(stack)-1]
			if c == '}' {
				segStart, segColon, segText = i+1, false, false
			}
		case c == ';':
			if len(stack) > 0 && stack[len(stack)-1].c == '{' {
				endSeg(i, true)
			} else if len(stack) == 0 {
				segStart, segColon, segText = i+1, false, false
			}
		case c == ':':
			segColon, segText = true, true
		case c == '\\':
			i++
			segText = true
		case c != ' ' && c != '\t' && c != '\n' && c != '\r':
			segText = true
		}
	}
	for _, o := range stack {
		add(o.off, "error", i18n.Tf("'%s' が閉じていません", string(o.c)))
	}
	sort.SliceStable(ds, func(a, b int) bool {
		return ds[a].Line < ds[b].Line || ds[a].Line == ds[b].Line && ds[a].Col < ds[b].Col
	})
	return ds
}
