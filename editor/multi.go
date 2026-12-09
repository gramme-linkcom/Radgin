package editor

import (
	"sort"

	"gioui.org/io/key"
	"gioui.org/layout"
)

// ---------------------------------------------------------------- more carets (multi-cursor), as in VS Code
//
// Alt+click adds a caret, Ctrl+Alt+Up/Down adds one on the line above or
// below, Ctrl+D (with a selection) selects the next match too, and
// Ctrl+Shift+L every match. Typing, Backspace, Delete, Enter and the
// arrows, Home and End then act at every caret; Esc goes back to one.

type sel struct{ caret, anchor int }

// Carets is how many carets there are.
func (e *CodeEditor) Carets() int { return 1 + len(e.extra) }

func (e *CodeEditor) clearExtra() { e.extra = nil }

// addCaret adds a caret (and selection) unless one is already there.
func (e *CodeEditor) addCaret(caret, anchor int) {
	if caret == e.caret {
		return
	}
	for _, s := range e.extra {
		if s.caret == caret {
			return
		}
	}
	e.extra = append(e.extra, sel{caret, anchor})
}

// addCaretLine adds a caret in the same column on the line above or below
// the outermost caret.
func (e *CodeEditor) addCaretLine(dir int) {
	edge := e.caret
	for _, s := range e.extra {
		if dir < 0 && s.caret < edge || dir > 0 && s.caret > edge {
			edge = s.caret
		}
	}
	l := e.Buf.lineOf(edge)
	col := edge - e.Buf.lineStart(l)
	nl := l + dir
	if nl < 0 || nl >= e.Buf.lineCount() {
		return
	}
	off := e.Buf.lineStart(nl) + min(col, e.Buf.lineEnd(nl)-e.Buf.lineStart(nl))
	e.addCaret(off, off)
}

// selectNextMatch adds the next match of the selection as another selection.
func (e *CodeEditor) selectNextMatch() bool {
	a, b := e.Selection()
	if a == b {
		return false
	}
	text := e.Buf.slice(a, b)
	rs := e.Buf.Runes()
	last := b
	for _, s := range e.extra {
		last = max(last, max(s.caret, s.anchor))
	}
	find := func(from, to int) int {
		for i := from; i+len(text) <= to; i++ {
			if runesAt(rs, i, text) {
				return i
			}
		}
		return -1
	}
	i := find(last, len(rs))
	if i < 0 {
		i = find(0, a)
	}
	if i < 0 {
		return false
	}
	e.addCaret(i+len(text), i)
	return true
}

// selectAllMatches selects every match of the selection.
func (e *CodeEditor) selectAllMatches() {
	a, b := e.Selection()
	if a == b {
		return
	}
	text := e.Buf.slice(a, b)
	rs := e.Buf.Runes()
	for i := 0; i+len(text) <= len(rs); i++ {
		if runesAt(rs, i, text) {
			if i != a {
				e.addCaret(i+len(text), i)
			}
			i += len(text) - 1
		}
	}
}

func runesAt(rs []rune, i int, t []rune) bool {
	for k, r := range t {
		if rs[i+k] != r {
			return false
		}
	}
	return true
}

// multiKey runs a key at every caret; it reports false for keys that only
// the main caret handles (the extra carets go away).
func (e *CodeEditor) multiKey(gtx layout.Context, k key.Event) bool {
	switch k.Name {
	case key.NameEscape:
		e.clearExtra()
		return true
	case key.NameDeleteBackward, key.NameDeleteForward, key.NameReturn, key.NameEnter,
		key.NameLeftArrow, key.NameRightArrow, key.NameHome, key.NameEnd:
		if k.Modifiers.Contain(key.ModAlt) {
			return false
		}
		e.eachCaret(func() { e.command(gtx, k) })
		return true
	case key.NameUpArrow, key.NameDownArrow:
		if k.Modifiers.Contain(key.ModShortcut) || k.Modifiers.Contain(key.ModAlt) {
			return false
		}
		e.eachCaret(func() { e.command(gtx, k) })
		return true
	}
	return false
}

// multiType types s at every caret.
func (e *CodeEditor) multiType(s string) {
	e.eachCaret(func() { e.typeChar(s) })
}

// eachCaret runs f once per caret, from the last in the text to the
// first, as one undo step; carets already done move with the text.
func (e *CodeEditor) eachCaret(f func()) {
	all := append([]sel{{e.caret, e.anchor}}, e.extra...)
	sort.Slice(all, func(i, j int) bool { return all[i].caret > all[j].caret })
	e.extra = nil
	e.pushUndo("other", 0)
	e.inMulti = true
	var done []sel
	for _, s := range all {
		e.caret, e.anchor = s.caret, s.anchor
		n0 := e.Buf.Len()
		at := min(s.caret, s.anchor)
		f()
		d := e.Buf.Len() - n0
		for i := range done {
			if done[i].caret >= at {
				done[i].caret += d
			}
			if done[i].anchor >= at {
				done[i].anchor += d
			}
		}
		done = append(done, sel{e.caret, e.anchor})
	}
	e.inMulti = false
	e.lastKind = ""
	// the first caret in the text is the main one
	last := done[len(done)-1]
	e.caret, e.anchor = last.caret, last.anchor
	for _, s := range done[:len(done)-1] {
		e.addCaret(s.caret, s.anchor)
	}
}
