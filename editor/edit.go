package editor

import (
	"strings"
	"time"
	"unicode"
)

// ---------------------------------------------------------------- editing core

func (e *CodeEditor) Selection() (int, int) {
	if e.caret < e.anchor {
		return e.caret, e.anchor
	}
	return e.anchor, e.caret
}

func (e *CodeEditor) hasSel() bool { return e.caret != e.anchor }

func (e *CodeEditor) pushUndo(kind string, at int) {
	if e.inMulti {
		return // one step for all the carets (eachCaret)
	}
	now := time.Now()
	coalesce := kind != "other" && kind == e.lastKind && now.Sub(e.lastTime) < time.Second && !e.hasSel()
	e.lastKind, e.lastTime = kind, now
	if coalesce {
		return
	}
	e.undo = append(e.undo, snapshot{caret: e.caret, anchor: e.anchor})
	if len(e.undo) > 400 {
		e.undo = e.undo[1:]
	}
	e.redo = nil
}

func (e *CodeEditor) restore(from, to *[]snapshot) {
	if len(*from) == 0 {
		return
	}
	s := (*from)[len(*from)-1]
	*from = (*from)[:len(*from)-1]
	back := snapshot{caret: e.caret, anchor: e.anchor}
	e.extra = nil
	e.replaying = true
	for i := len(s.steps) - 1; i >= 0; i-- {
		st := s.steps[i]
		e.applyP(st.start, st.start+st.newN, st.old, st.oldN)
		back.steps = append(back.steps, undoStep{start: st.start, old: st.new, new: st.old, oldN: st.newN, newN: st.oldN})
	}
	e.replaying = false
	*to = append(*to, back)
	e.caret, e.anchor = e.Buf.clamp(s.caret), e.Buf.clamp(s.anchor)
	e.lastKind = ""
	e.snip, e.comp = nil, nil
	e.changed()
}

// edit replaces [start,end) with s and leaves the caret after the insertion.
func (e *CodeEditor) edit(start, end int, s string, kind string) {
	start, end = e.Buf.clamp(start), e.Buf.clamp(end)
	if start > end {
		start, end = end, start
	}
	e.osuEdit(start, end, s, kind)
	e.pushUndo(kind, start)
	rs := []rune(s)
	e.apply(start, end, rs)
	e.caret = start + len(rs)
	e.anchor = e.caret
	e.changed()
}

// apply replaces [start,end) with rs, moving line decorations and snippet
// fields along; it leaves undo, caret and change notification to the caller.
func (e *CodeEditor) apply(start, end int, rs []rune) {
	e.applyWith(start, end, len(rs), func() int { return e.replaceRec(start, end, rs) })
}

// applyP is apply for pieces of the buffer (undo and redo).
func (e *CodeEditor) applyP(start, end int, ps []piece, n int) {
	e.applyWith(start, end, n, func() int { return e.Buf.replaceP(start, end, ps, n) })
}

func (e *CodeEditor) applyWith(start, end, n int, replace func() int) {
	l0, l1 := e.Buf.lineOf(start), e.Buf.lineOf(end)
	atLineStart := start == e.Buf.lineStart(l0)
	v0, n0 := e.Buf.Version, e.Buf.lineCount()
	delta := replace()
	e.noteEdit(start + n)
	if len(e.brDepth) > l0+1 {
		e.brDepth = e.brDepth[:l0+1]
	}
	e.lexEdited(v0, n0, l0, l1, delta)
	e.editFolds(l0, l1, delta)
	above := atLineStart && start == end && delta > 0 // lines put in front of l0
	if delta != 0 {
		pivot := l0
		if above {
			pivot = l0 - 1 // inserting lines above: decorations on l0 move down
		}
		e.shiftLines(pivot, l1, delta)
	}
	if len(e.tools) > 0 {
		e.moveToolMarks(l0, l1, delta, above)
	}
	if e.snip != nil && !e.mirroring {
		e.snip.shift(start, end, n)
	}
}

// replaceRec changes the buffer and adds the change to the current undo step.
func (e *CodeEditor) replaceRec(start, end int, rs []rune) int {
	start, end = e.Buf.clamp(start), e.Buf.clamp(end)
	if start > end {
		start, end = end, start
	}
	d := e.Buf.replace(start, end, rs)
	if !e.replaying {
		if len(e.undo) == 0 {
			e.undo = append(e.undo, snapshot{caret: e.caret, anchor: e.anchor})
		}
		u := &e.undo[len(e.undo)-1]
		u.steps = append(u.steps, undoStep{start: start, old: e.Buf.lastOld, new: e.Buf.lastNew, oldN: end - start, newN: len(rs)})
	}
	return d
}

func (e *CodeEditor) shiftLines(pivot, l1, delta int) {
	mv := func(l int) int {
		switch {
		case l <= pivot:
			return l
		case l > l1:
			return l + delta
		}
		return max(pivot, 0)
	}
	nb := map[int]bool{}
	for l := range e.bps {
		nb[mv(l)] = true
	}
	e.bps = nb
	if len(e.bpInfo) > 0 {
		ni := map[int]BPInfo{}
		for l, b := range e.bpInfo {
			ni[mv(l)] = b
		}
		e.bpInfo = ni
	}
	if e.debugLine >= 0 {
		e.debugLine = mv(e.debugLine)
	}
	for i := range e.diags {
		e.diags[i].line = mv(e.diags[i].line)
	}
}

func (s *snipSession) shift(start, end, ins int) {
	delta := ins - (end - start)
	for i := range s.fields {
		f := &s.fields[i]
		switch {
		case start >= f.start && end <= f.end:
			f.end += delta
		case end <= f.start:
			f.start += delta
			f.end += delta
		case start >= f.end:
		default:
			if start < f.start {
				f.start = start
			}
			f.end = max(f.start, max(start+ins, f.end+delta))
		}
	}
	if s.final >= 0 && s.final >= end {
		s.final += delta
	} else if s.final >= start {
		s.final = start + ins
	}
}

func (e *CodeEditor) changed() {
	e.scrollCaret = true
	e.blinkStart = time.Now()
	e.wantCol = -1
	e.mirrorSnippet()
	if e.OnChange != nil {
		e.OnChange()
	}
}

func (e *CodeEditor) moveTo(off int, extend bool) {
	e.caret = e.Buf.clamp(off)
	if !extend {
		e.anchor = e.caret
	}
	e.scrollCaret = true
	e.blinkStart = time.Now()
}

func (e *CodeEditor) insertTyped(s string) {
	a, b := e.Selection()
	e.edit(a, b, s, "type")
}

// ---------------------------------------------------------------- typing helpers

var pairs = map[rune]rune{'(': ')', '[': ']', '{': '}', '"': '"', '\'': '\''}

func (e *CodeEditor) at(off int) rune {
	return e.Buf.at(off)
}

func (e *CodeEditor) typeChar(s string) {
	rs := []rune(s)
	if len(rs) != 1 || e.composition.Start >= 0 {
		e.insertTyped(s)
		return
	}
	r := rs[0]
	next, prev := e.at(e.caret), e.at(e.caret-1)
	if closer, ok := pairs[r]; ok && e.hasSel() {
		a, b := e.Selection()
		inner := e.Buf.str(a, b)
		e.edit(a, b, string(r)+inner+string(closer), "other")
		e.anchor, e.caret = a+1, a+1+len([]rune(inner))
		return
	}
	if !e.hasSel() {
		// skip over an auto-inserted closer
		if (r == ')' || r == ']' || r == '}' || r == '"' || r == '\'') && next == r {
			e.moveTo(e.caret+1, false)
			e.lastKind = "type"
			return
		}
		if r == '}' {
			// dedent a line holding only whitespace
			l := e.Buf.lineOf(e.caret)
			ls := e.Buf.lineStart(l)
			before := e.Buf.slice(ls, e.caret)
			if len(before) >= tabWidth && strings.TrimSpace(string(before)) == "" {
				e.edit(e.caret-tabWidth, e.caret, "}", "type")
				return
			}
		}
		if closer, ok := pairs[r]; ok {
			nextOK := next == 0 || unicode.IsSpace(next) || strings.ContainsRune(")]};,", next)
			quote := r == '"' || r == '\''
			if nextOK && (!quote || !(isIdent(prev) || prev == r)) {
				e.edit(e.caret, e.caret, string([]rune{r, closer}), "type")
				e.moveTo(e.caret-1, false)
				return
			}
		}
	}
	e.insertTyped(s)
}

func (e *CodeEditor) newline() {
	a, b := e.Selection()
	l := e.Buf.lineOf(a)
	ls := e.Buf.lineStart(l)
	indent := string(leadingWS(e.Buf.slice(ls, a)))
	if len(indent) > a-ls {
		indent = indent[:a-ls]
	}
	prev, next := e.at(a-1), e.at(b)
	if prev == '{' || prev == '(' || prev == '[' {
		inner := indent + strings.Repeat(" ", tabWidth)
		if (prev == '{' && next == '}') || (prev == '(' && next == ')') || (prev == '[' && next == ']') {
			e.edit(a, b, "\n"+inner+"\n"+indent, "other")
			e.moveTo(a+1+len([]rune(inner)), false)
			return
		}
		e.edit(a, b, "\n"+inner, "other")
		return
	}
	e.edit(a, b, "\n"+indent, "other")
}

func (e *CodeEditor) backspace(word bool) {
	if e.hasSel() {
		a, b := e.Selection()
		e.edit(a, b, "", "delete")
		return
	}
	if e.caret == 0 {
		return
	}
	if word {
		e.edit(e.wordLeft(e.caret), e.caret, "", "delete")
		return
	}
	prev, next := e.at(e.caret-1), e.at(e.caret)
	if c, ok := pairs[prev]; ok && c == next {
		e.edit(e.caret-1, e.caret+1, "", "delete")
		return
	}
	l := e.Buf.lineOf(e.caret)
	ls := e.Buf.lineStart(l)
	before := e.Buf.slice(ls, e.caret)
	if len(before) > 0 && strings.Trim(string(before), " ") == "" {
		n := len(before) % tabWidth
		if n == 0 {
			n = tabWidth
		}
		e.edit(e.caret-n, e.caret, "", "delete")
		return
	}
	e.edit(e.caret-1, e.caret, "", "delete")
}

func wordClass(r rune) int {
	switch {
	case isIdent(r):
		return 2
	case unicode.IsSpace(r):
		return 0
	}
	return 1
}

func (e *CodeEditor) wordLeft(off int) int {
	for off > 0 && wordClass(e.at(off-1)) == 0 && e.at(off-1) != '\n' {
		off--
	}
	if off > 0 && e.at(off-1) == '\n' {
		return off - 1
	}
	c := wordClass(e.at(off - 1))
	for off > 0 && wordClass(e.at(off-1)) == c && e.at(off-1) != '\n' {
		off--
	}
	return off
}

func (e *CodeEditor) wordRight(off int) int {
	n := e.Buf.Len()
	if off < n && e.at(off) == '\n' {
		return off + 1
	}
	c := wordClass(e.at(off))
	for off < n && wordClass(e.at(off)) == c && e.at(off) != '\n' {
		off++
	}
	for off < n && wordClass(e.at(off)) == 0 && e.at(off) != '\n' {
		off++
	}
	return off
}

func (e *CodeEditor) selectedLines() (int, int) {
	a, b := e.Selection()
	l0, l1 := e.Buf.lineOf(a), e.Buf.lineOf(b)
	if l1 > l0 && b == e.Buf.lineStart(l1) {
		l1--
	}
	return l0, l1
}

// rewriteLines replaces whole lines l0..l1 using fn and keeps a line selection.
func (e *CodeEditor) rewriteLines(l0, l1 int, fn func(line string) string) {
	start, end := e.Buf.lineStart(l0), e.Buf.lineEnd(l1)
	lines := strings.Split(e.Buf.str(start, end), "\n")
	for i := range lines {
		lines[i] = fn(lines[i])
	}
	hadSel := e.hasSel()
	caretLine, caretCol := e.Buf.lineOf(e.caret), e.caret-e.Buf.lineStart(e.Buf.lineOf(e.caret))
	oldLen := len(e.Buf.line(caretLine))
	e.edit(start, end, strings.Join(lines, "\n"), "other")
	if hadSel {
		e.anchor = e.Buf.lineStart(l0)
		e.caret = e.Buf.lineEnd(l1)
	} else {
		nl := len(e.Buf.line(caretLine))
		e.moveTo(e.Buf.lineStart(caretLine)+max(0, min(nl, caretCol+nl-oldLen)), false)
	}
}

func (e *CodeEditor) indentLines(dedent bool) {
	l0, l1 := e.selectedLines()
	pad := strings.Repeat(" ", tabWidth)
	e.rewriteLines(l0, l1, func(s string) string {
		if dedent {
			n := 0
			for n < tabWidth && n < len(s) && s[n] == ' ' {
				n++
			}
			if n == 0 && strings.HasPrefix(s, "\t") {
				n = 1
			}
			return s[n:]
		}
		if strings.TrimSpace(s) == "" {
			return s
		}
		return pad + s
	})
}

func (e *CodeEditor) toggleComment() {
	l0, l1 := e.selectedLines()
	all, minInd := true, 1<<30
	for l := l0; l <= l1; l++ {
		s := string(e.Buf.line(l))
		t := strings.TrimLeft(s, " \t")
		if t == "" {
			continue
		}
		minInd = min(minInd, len(s)-len(t))
		if !strings.HasPrefix(t, "//") {
			all = false
		}
	}
	if minInd == 1<<30 {
		return
	}
	e.rewriteLines(l0, l1, func(s string) string {
		t := strings.TrimLeft(s, " \t")
		if t == "" {
			return s
		}
		if all {
			i := len(s) - len(t)
			rest := strings.TrimPrefix(t, "//")
			rest = strings.TrimPrefix(rest, " ")
			return s[:i] + rest
		}
		return s[:minInd] + "// " + s[minInd:]
	})
}

func (e *CodeEditor) duplicateLine() {
	l0, l1 := e.selectedLines()
	start, end := e.Buf.lineStart(l0), e.Buf.lineEnd(l1)
	txt := e.Buf.str(start, end)
	off := e.caret - start
	e.edit(end, end, "\n"+txt, "other")
	e.moveTo(end+1+off, false)
}

func (e *CodeEditor) selectWord(off int) {
	a, b := off, off
	for a > 0 && isIdent(e.at(a-1)) {
		a--
	}
	for b < e.Buf.Len() && isIdent(e.at(b)) {
		b++
	}
	e.anchor, e.caret = a, b
}

// ---------------------------------------------------------------- snippets

func (e *CodeEditor) expandSnippet(start, end int, body string) {
	l := e.Buf.lineOf(start)
	indent := string(leadingWS(e.Buf.line(l)))
	var out []rune
	var fields []snipField
	final := -1
	rb := []rune(body)
	for i := 0; i < len(rb); i++ {
		r := rb[i]
		switch {
		case r == '$' && i+1 < len(rb) && rb[i+1] == '{':
			j := i + 2
			for j < len(rb) && rb[j] != '}' {
				j++
			}
			name := string(rb[i+2 : min(j, len(rb))])
			if name == "" {
				final = len(out)
			} else {
				fields = append(fields, snipField{name: name, start: len(out), end: len(out) + len([]rune(name))})
				out = append(out, []rune(name)...)
			}
			i = j
		case r == '\t':
			out = append(out, []rune(strings.Repeat(" ", tabWidth))...)
		case r == '\n':
			out = append(out, '\n')
			out = append(out, []rune(indent)...)
		default:
			out = append(out, r)
		}
	}
	e.snip = nil
	e.edit(start, end, string(out), "other")
	if len(fields) == 0 {
		if final >= 0 {
			e.moveTo(start+final, false)
		}
		return
	}
	s := &snipSession{final: -1}
	if final >= 0 {
		s.final = start + final
	}
	seen := map[string]bool{}
	for _, f := range fields {
		f.start += start
		f.end += start
		s.fields = append(s.fields, f)
		if !seen[f.name] {
			seen[f.name] = true
			s.order = append(s.order, f.name)
		}
	}
	e.snip = s
	e.selectField()
}

func (e *CodeEditor) primaryField() *snipField {
	if e.snip == nil || e.snip.active >= len(e.snip.order) {
		return nil
	}
	name := e.snip.order[e.snip.active]
	for i := range e.snip.fields {
		if e.snip.fields[i].name == name {
			return &e.snip.fields[i]
		}
	}
	return nil
}

func (e *CodeEditor) selectField() {
	if f := e.primaryField(); f != nil {
		e.anchor, e.caret = f.start, f.end
		e.scrollCaret = true
	}
}

func (e *CodeEditor) snipNext(back bool) {
	if back {
		if e.snip.active > 0 {
			e.snip.active--
		}
		e.selectField()
		return
	}
	e.snip.active++
	if e.snip.active >= len(e.snip.order) {
		if e.snip.final >= 0 {
			e.moveTo(e.snip.final, false)
		} else if len(e.snip.fields) > 0 {
			last := e.snip.fields[len(e.snip.fields)-1]
			e.moveTo(last.end, false)
		}
		e.snip = nil
		return
	}
	e.selectField()
}

// mirrorSnippet copies the active field's text into its same-named fields.
func (e *CodeEditor) mirrorSnippet() {
	if e.snip == nil || e.mirroring {
		return
	}
	p := e.primaryField()
	if p == nil || e.caret < p.start || e.caret > p.end {
		return
	}
	txt := e.Buf.slice(p.start, p.end)
	e.mirroring = true
	defer func() { e.mirroring = false }()
	name := p.name
	for i := range e.snip.fields {
		f := &e.snip.fields[i]
		if f.name != name || f == p {
			continue
		}
		if e.Buf.str(f.start, f.end) == string(txt) {
			continue
		}
		oldEnd := f.end
		d := len(txt) - (f.end - f.start)
		e.replaceRec(f.start, f.end, txt)
		e.lexInc = false
		f.end = f.start + len(txt)
		for j := range e.snip.fields {
			g := &e.snip.fields[j]
			if g != f && g.start >= oldEnd {
				g.start += d
				g.end += d
			}
		}
		if e.snip.final >= oldEnd {
			e.snip.final += d
		}
		if e.caret >= oldEnd {
			e.caret += d
		}
		if e.anchor >= oldEnd {
			e.anchor += d
		}
	}
}

// Undo takes back the last undo step (Ctrl+Z).
func (e *CodeEditor) Undo() { e.restore(&e.undo, &e.redo) }
