package editor

import "unicode"

// ReplaceText makes the document s, changing only what differs (so the
// caret, the folds, the marks and the undo step stay small): a formatter's
// result, a replace in all files. It is one undo step, and reports whether
// anything changed.
func (e *CodeEditor) ReplaceText(s string) bool {
	old := e.Buf.Runes()
	nw := []rune(s)
	p := 0
	for p < len(old) && p < len(nw) && old[p] == nw[p] {
		p++
	}
	q := 0
	for q < len(old)-p && q < len(nw)-p && old[len(old)-1-q] == nw[len(nw)-1-q] {
		q++
	}
	if p+q >= len(old) && p+q >= len(nw) {
		return false
	}
	caret, anchor := e.caret, e.anchor
	e.pushUndo("other", e.caret)
	e.apply(p, len(old)-q, nw[p:len(nw)-q])
	e.caret, e.anchor = keepPlace(old, nw, caret), keepPlace(old, nw, anchor)
	e.extra = nil
	e.snip, e.comp = nil, nil
	e.changed()           // tells the app (lint, language server, ...)
	e.scrollCaret = false // the view stays where it is
	return true
}

// keepPlace is where the place off of old is in nw: after the same number of
// visible characters (a formatter moves blanks, not letters).
func keepPlace(old, nw []rune, off int) int {
	off = min(max(off, 0), len(old))
	n := 0
	for _, r := range old[:off] {
		if !unicode.IsSpace(r) {
			n++
		}
	}
	// blanks just before the place on its line: keep them if they are still there
	lead := 0
	for i := off - 1; i >= 0 && (old[i] == ' ' || old[i] == '\t'); i-- {
		lead++
	}
	i := 0
	for seen := 0; i < len(nw) && seen < n; i++ {
		if !unicode.IsSpace(nw[i]) {
			seen++
		}
	}
	for ; lead > 0 && i < len(nw) && (nw[i] == ' ' || nw[i] == '\t'); lead-- {
		i++
	}
	return i
}
