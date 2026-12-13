package editor

import (
	"radgin/i18n"
	"strings"
	"unicode"
)

// ---------------------------------------------------------------- the outline: a file's functions and classes
//
// Read from the text line by line, without a full parse: definitions start
// lines in every language we know, so a few patterns find nearly all of
// them, cheaply, on every change.

// Symbol is a definition: what it is, where, and how deep (0 top level).
type Symbol struct {
	Name  string
	Kind  string // 関数, クラス, メソッド, 構造体, 型, 名前空間, 見出し
	Line  int    // 0-based
	End   int    // its last line
	Depth int
}

var notFuncs = map[string]bool{"if": true, "for": true, "while": true, "switch": true, "return": true, "catch": true,
	"sizeof": true, "else": true, "do": true, "case": true, "new": true, "delete": true, "using": true, "decltype": true,
	"static_assert": true, "typeof": true, "foreach": true, "lock": true, "using namespace": true, "elif": true, "match": true}

func identAt(s string, i int) string {
	j := i
	for j < len(s) && (s[j] == '_' || unicode.IsLetter(rune(s[j])) || unicode.IsDigit(rune(s[j]))) {
		j++
	}
	return s[i:j]
}

// wordAfter is the name that follows keyword kw (and a space) in s.
func wordAfter(s, kw string) (string, bool) {
	i := strings.Index(" "+s, " "+kw+" ")
	if i < 0 {
		return "", false
	}
	rest := strings.TrimLeft(s[i+len(kw):], " ")
	n := identAt(rest, 0)
	return n, n != ""
}

// Outline lists the definitions in text, written in lang.
func Outline(lang *LangDef, text string) []Symbol {
	lines := strings.Split(text, "\n")
	name := ""
	if lang != nil {
		name = lang.Name
	}
	switch name {
	case "Python":
		return outlinePy(lines)
	case "Markdown":
		return outlineMD(lines)
	}
	return outlineBraces(name, lines)
}

func outlinePy(lines []string) []Symbol {
	var out []Symbol
	var stack []int // the indents of the open classes and functions
	for i, l := range lines {
		t := strings.TrimLeft(l, " \t")
		ind := len(l) - len(t)
		kind := ""
		switch {
		case strings.HasPrefix(t, "def ") || strings.HasPrefix(t, "async def "):
			kind = i18n.N("関数")
		case strings.HasPrefix(t, "class "):
			kind = i18n.N("クラス")
		default:
			continue
		}
		for len(stack) > 0 && stack[len(stack)-1] >= ind {
			stack = stack[:len(stack)-1]
		}
		kw := "def"
		if kind == "クラス" {
			kw = "class"
		}
		n, ok := wordAfter(t, kw)
		if !ok {
			continue
		}
		if kind == "関数" && len(stack) > 0 && len(out) > 0 {
			kind = i18n.N("メソッド")
		}
		end := i
		for k := i + 1; k < len(lines); k++ {
			tk := strings.TrimLeft(lines[k], " \t")
			if strings.TrimSpace(tk) == "" || strings.HasPrefix(tk, "#") {
				continue
			}
			if len(lines[k])-len(tk) <= ind {
				break
			}
			end = k
		}
		out = append(out, Symbol{Name: n, Kind: kind, Line: i, End: end, Depth: len(stack)})
		stack = append(stack, ind)
	}
	return out
}

func outlineMD(lines []string) []Symbol {
	var out []Symbol
	fence := false
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "```") {
			fence = !fence
		}
		if fence || !strings.HasPrefix(t, "#") {
			continue
		}
		n := len(t) - len(strings.TrimLeft(t, "#"))
		if n > 6 || len(t) == n || t[n] != ' ' {
			continue
		}
		out = append(out, Symbol{Name: strings.TrimSpace(t[n:]), Kind: i18n.N("見出し"), Line: i, End: len(lines) - 1, Depth: n - 1})
	}
	for a := range out {
		for b := a + 1; b < len(out); b++ {
			if out[b].Depth <= out[a].Depth {
				out[a].End = out[b].Line - 1
				break
			}
		}
	}
	return out
}

// stripLine drops strings, chars and comments from a line (block comments
// carry over through *inBlock).
func stripLine(l string, inBlock *bool) string {
	var b strings.Builder
	for i := 0; i < len(l); i++ {
		if *inBlock {
			if strings.HasPrefix(l[i:], "*/") {
				*inBlock = false
				i++
			}
			continue
		}
		c := l[i]
		switch {
		case strings.HasPrefix(l[i:], "//"):
			return b.String()
		case strings.HasPrefix(l[i:], "/*"):
			*inBlock = true
			i++
		case c == '"' || c == '\'' || c == '`':
			for i++; i < len(l) && l[i] != c; i++ {
				if l[i] == '\\' {
					i++
				}
			}
			b.WriteString(`""`)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// outlineBraces handles the languages with { } blocks: C, C++, Go, Rust,
// Java, C#, JavaScript, TypeScript.
func outlineBraces(lang string, lines []string) []Symbol {
	var out []Symbol
	depth := 0
	type blk struct{ depth, idx int }
	var open []blk // the blocks of the listed symbols still open
	inBlock := false
	pending := -1 // a definition whose { is on a later line
	for i, raw := range lines {
		l := stripLine(raw, &inBlock)
		t := strings.TrimSpace(l)
		if t != "" && !strings.HasPrefix(t, "#") {
			if s, ok := braceSymbol(lang, t); ok {
				s.Line, s.End, s.Depth = i, i, len(open)
				out = append(out, s)
				pending = len(out) - 1
			}
		}
		for _, c := range l {
			switch c {
			case '{':
				depth++
				if pending >= 0 {
					open = append(open, blk{depth, pending})
					pending = -1
				}
			case '}':
				depth = max(depth-1, 0)
				for len(open) > 0 && open[len(open)-1].depth > depth {
					out[open[len(open)-1].idx].End = i
					open = open[:len(open)-1]
				}
			case ';':
				pending = -1 // a declaration, not a definition
			}
		}
	}
	return out
}

// braceSymbol reads a definition at the start of line t.
func braceSymbol(lang, t string) (Symbol, bool) {
	for _, k := range []struct{ kw, kind string }{
		{"class", i18n.N("クラス")}, {"struct", i18n.N("構造体")}, {"interface", i18n.N("型")}, {"enum", i18n.N("型")}, {"trait", i18n.N("型")},
		{"namespace", i18n.N("名前空間")}, {"impl", i18n.N("型")}, {"union", i18n.N("構造体")}, {"record", i18n.N("クラス")},
	} {
		if n, ok := wordAfter(t, k.kw); ok && !strings.Contains(t[:strings.Index(" "+t, " "+k.kw+" ")], "(") {
			if strings.HasSuffix(t, ";") && !strings.Contains(t, "{") {
				return Symbol{}, false // a forward declaration
			}
			if k.kw == "impl" {
				// impl Trait for Type / impl Type
				if m, ok := wordAfter(t, "for"); ok {
					n = m
				}
			}
			return Symbol{Name: n, Kind: k.kind}, true
		}
	}
	switch lang {
	case "Go":
		if strings.HasPrefix(t, "func ") {
			rest := t[5:]
			kind := i18n.N("関数")
			if strings.HasPrefix(rest, "(") {
				if j := strings.IndexByte(rest, ')'); j > 0 {
					rest, kind = strings.TrimLeft(rest[j+1:], " "), i18n.N("メソッド")
				}
			}
			if n := identAt(rest, 0); n != "" {
				return Symbol{Name: n, Kind: kind}, true
			}
		}
		if n, ok := wordAfter(t, "type"); ok && strings.HasPrefix(t, "type ") {
			return Symbol{Name: n, Kind: i18n.N("型")}, true
		}
		return Symbol{}, false
	case "Rust":
		if n, ok := wordAfter(t, "fn"); ok {
			return Symbol{Name: n, Kind: i18n.N("関数")}, true
		}
		return Symbol{}, false
	case "JavaScript", "TypeScript":
		if n, ok := wordAfter(t, "function"); ok {
			return Symbol{Name: n, Kind: i18n.N("関数")}, true
		}
		for _, kw := range []string{"const", "let", "var"} {
			if n, ok := wordAfter(t, kw); ok && strings.HasPrefix(t, kw+" ") || strings.HasPrefix(t, "export "+kw+" ") {
				if n == "" {
					n, _ = wordAfter(t, kw)
				}
				if strings.Contains(t, "=>") || strings.Contains(t, "function") {
					return Symbol{Name: n, Kind: i18n.N("関数")}, true
				}
			}
		}
	}
	// C, C++, Java, C#, and methods in JS/TS classes: a name, "(", and no ";"
	if strings.HasSuffix(t, ";") || strings.HasSuffix(t, ",") || strings.HasPrefix(t, "}") || strings.HasPrefix(t, "return") {
		return Symbol{}, false
	}
	p := strings.IndexByte(t, '(')
	if p <= 0 || strings.ContainsAny(t[:p], "=+-*/<>!?:.") && !strings.Contains(t[:p], "::") && !strings.Contains(t[:p], "<") {
		return Symbol{}, false
	}
	head := strings.TrimRight(t[:p], " ")
	j := len(head)
	for j > 0 && (head[j-1] == '_' || head[j-1] == '~' || head[j-1] == ':' || unicode.IsLetter(rune(head[j-1])) || unicode.IsDigit(rune(head[j-1]))) {
		j--
	}
	n := head[j:]
	if k := strings.LastIndex(n, "::"); k >= 0 && k+2 < len(n) {
		n = n[k+2:]
	}
	if n == "" || notFuncs[n] || unicode.IsDigit(rune(n[0])) {
		return Symbol{}, false
	}
	// a call statement has nothing before the name; a definition has a type
	// (or is a constructor / JS method followed by "{")
	if j == 0 && !strings.HasSuffix(t, "{") && !strings.HasSuffix(t, ")") {
		return Symbol{}, false
	}
	if j == 0 && (lang == "C" || lang == "C++") && !strings.Contains(head, "::") && !strings.HasSuffix(t, "{") {
		return Symbol{}, false
	}
	return Symbol{Name: n, Kind: i18n.N("関数")}, true
}

// SymbolAt is the chain of definitions that contain line (outermost first).
func SymbolAt(syms []Symbol, line int) []Symbol {
	var chain []Symbol
	for _, s := range syms {
		if s.Line > line {
			break
		}
		if s.End < line {
			continue
		}
		for len(chain) > 0 && chain[len(chain)-1].Depth >= s.Depth {
			chain = chain[:len(chain)-1]
		}
		chain = append(chain, s)
	}
	return chain
}

// Symbols is the outline of the editor's text, worked out again only after
// a change.
func (e *CodeEditor) Symbols() []Symbol {
	if e.symVer != e.Buf.Version || e.syms == nil {
		if e.Buf.Len() > 4<<20 {
			return nil // a huge file: too slow to read on every change
		}
		e.syms, e.symVer = Outline(e.Language(), e.Buf.String()), e.Buf.Version
		if e.syms == nil {
			e.syms = []Symbol{}
		}
	}
	return e.syms
}

// CaretLine is the 0-based line the caret is on.
func (e *CodeEditor) CaretLine() int { return e.Buf.lineOf(e.caret) }
