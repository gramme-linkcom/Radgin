package editor

import (
	"image"
	"time"
)

// Where the editor is in the window, learnt from the pointer: the window
// (UI) and the editor both see the same move, in their own coordinates.
// Something dropped on the editor from elsewhere (a path from the file
// tree) can then go where it was dropped.

// NoteWindowPointer tells the editor where the pointer was in the window
// at frame time at; if the editor saw the same move, it learns its place.
func (e *CodeEditor) NoteWindowPointer(win image.Point, at time.Time) {
	if e.hov.on && e.hov.moved.Equal(at) {
		e.winOrigin, e.winKnown = win.Sub(e.hov.pt), true
	}
}

// AtWindow tells whether window point p is on this editor (as far as it
// knows where it is).
func (e *CodeEditor) AtWindow(p image.Point) bool {
	return e.winKnown && p.In(image.Rectangle{Min: e.winOrigin, Max: e.winOrigin.Add(image.Pt(e.viewW, e.viewH))})
}

// InsertAtWindow inserts s where window point p is in the text (at the
// caret if p is not on the editor), selects nothing, puts the caret after
// it, and asks for the focus.
func (e *CodeEditor) InsertAtWindow(p image.Point, s string) {
	off := e.caret
	if e.AtWindow(p) {
		off = e.offsetAt(p.Sub(e.winOrigin))
	}
	e.closeComp()
	e.extra = nil
	e.edit(off, off, s, "other")
	e.Focus()
}

// OffsetAtWindowForTest is the text offset at window point p (-1 off the
// editor), for tests.
func (e *CodeEditor) OffsetAtWindowForTest(p image.Point) int {
	if !e.AtWindow(p) {
		return -1
	}
	return e.offsetAt(p.Sub(e.winOrigin))
}
