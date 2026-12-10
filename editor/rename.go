package editor

// ---------------------------------------------------------------- rename (F2): every use of a name in the file

// IdentAtCaret is the name under the caret, or "".
func (e *CodeEditor) IdentAtCaret() string {
	rs := e.Buf.Runes()
	i, j := e.caret, e.caret
	for i > 0 && isIdent(rs[i-1]) {
		i--
	}
	for j < len(rs) && isIdent(rs[j]) {
		j++
	}
	if i == j || !isIdentStart(rs[i]) {
		return ""
	}
	return string(rs[i:j])
}

// identUses finds name as a whole word, outside strings and comments.
func identUses(lang *LangDef, rs []rune, name string) []int {
	nr := []rune(name)
	var out []int
	cs := codeSpans(lang, rs)
	for i := 0; i+len(nr) <= len(rs); i++ {
		if !cs[i] || (i > 0 && isIdent(rs[i-1])) {
			continue
		}
		ok := true
		for k, r := range nr {
			if rs[i+k] != r {
				ok = false
				break
			}
		}
		if ok && (i+len(nr) == len(rs) || !isIdent(rs[i+len(nr)])) {
			out = append(out, i)
			i += len(nr) - 1
		}
	}
	return out
}

// codeSpans marks the runes that are code (not in strings or comments).
func codeSpans(lang *LangDef, rs []rune) []bool {
	code := make([]bool, len(rs))
	line := "//"
	block := [2]string{"/*", "*/"}
	if lang != nil && lang.Name == "Python" {
		line, block = "#", [2]string{"", ""}
	}
	at := func(i int, s string) bool {
		if s == "" || i+len(s) > len(rs) {
			return false
		}
		return string(rs[i:i+len(s)]) == s
	}
	for i := 0; i < len(rs); i++ {
		switch r := rs[i]; {
		case at(i, line):
			for i < len(rs) && rs[i] != '\n' {
				i++
			}
		case at(i, block[0]):
			for i += 2; i < len(rs) && !at(i, block[1]); i++ {
			}
			i++
		case r == '"' || r == '\'' || r == '`':
			for i++; i < len(rs) && rs[i] != r && (rs[i] != '\n' || r == '`'); i++ {
				if rs[i] == '\\' {
					i++
				}
			}
		default:
			code[i] = true
		}
	}
	return code
}

// RenameCount is how many uses of the name at the caret Rename would change.
func (e *CodeEditor) RenameCount(name string) int {
	return len(identUses(e.Language(), e.Buf.Runes(), name))
}

// Rename changes every use of old in the file to new, as one undo step.
func (e *CodeEditor) Rename(old, new string) int {
	m := identUses(e.Language(), e.Buf.Runes(), old)
	if len(m) == 0 || old == new {
		return 0
	}
	e.pushUndo("other", 0)
	e.lastKind = ""
	rs, n := []rune(new), len([]rune(old))
	for i := len(m) - 1; i >= 0; i-- {
		e.apply(m[i], m[i]+n, rs)
	}
	e.caret = e.Buf.clamp(e.caret)
	e.anchor = e.caret
	e.snip, e.comp = nil, nil
	e.changed()
	return len(m)
}

// Runes is the whole text as runes (a copy).
func (b *Buffer) Runes() []rune { return b.slice(0, b.Len()) }

// ReplaceAllText puts text in place of the whole buffer as one undo step
// (the caret stays near where it was).
func (e *CodeEditor) ReplaceAllText(text string) {
	c := e.caret
	e.pushUndo("other", 0)
	e.lastKind = ""
	e.apply(0, e.Buf.Len(), []rune(text))
	e.caret = e.Buf.clamp(c)
	e.anchor = e.caret
	e.extra = nil
	e.snip, e.comp = nil, nil
	e.changed()
}
