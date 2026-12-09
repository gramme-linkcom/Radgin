package editor

import (
	"image"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"radgin/core"
	"radgin/theme"
)

// Resting the mouse on a wavy underline shows the line's problems; the box
// stays while the mouse is on it and after a click in it, until a click in
// the code; its button copies the messages.
func TestProblemHover(t *testing.T) {
	e := NewCodeEditor(theme.LoadFonts("", ""))
	e.Lang = LangPy
	e.SetText("x = 1\ny = undefined_name + 2\n")
	e.SetToolDiagnostics("ruff", "Ruff", []core.Diagnostic{
		{Line: 2, Col: 5, Severity: "error", Message: "F821 Undefined name `undefined_name`"},
		{Line: 2, Col: 1, Severity: "warning", Message: "E999 something else"},
	})
	var r input.Router
	now := time.Now()
	frame := func(d time.Duration) {
		now = now.Add(d)
		var ops op.Ops
		gtx := layout.Context{Ops: &ops, Source: r.Source(), Now: now, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(800, 400))}
		e.Layout(gtx)
		r.Frame(gtx.Ops)
	}
	move := func(p image.Point) {
		r.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(float32(p.X), float32(p.Y))})
		frame(0)
	}
	click := func(p image.Point) {
		pt := f32.Pt(float32(p.X), float32(p.Y))
		r.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: pt},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: pt})
		frame(0)
	}
	frame(0)
	frame(0)
	// the middle of line 2's underline
	at := func(line, col int) image.Point {
		return image.Pt(e.textX+int(float32(col)*e.charW+e.charW/2), e.padTop()+line*e.lineH+e.lineH/2)
	}
	move(at(1, 9))
	frame(time.Second)
	h := &e.hov
	if len(h.probs) != 3 || h.probs[0].sev != "error" {
		t.Fatalf("problems: %+v", h.probs)
	}
	if got := h.sel.Text(); got != probText(h.probs) || got[:9] != "Ruff: F82" {
		t.Fatalf("text: %q", got)
	}
	box := h.box
	if box.Empty() {
		t.Fatal("no box drawn")
	}
	// onto the box: it stays; a click in it pins it
	move(box.Min.Add(image.Pt(box.Dx()-4, box.Dy()-4)))
	frame(time.Second)
	if !h.shown() {
		t.Fatal("closed with the mouse on it")
	}
	click(box.Min.Add(image.Pt(box.Dx()-4, box.Dy()-4)))
	move(at(0, 0)) // off the word and the box
	frame(time.Second)
	if !h.shown() || !h.pinned {
		t.Fatal("a pinned box closed")
	}
	// the copy button: right of the heading, on its first row
	var copied string
	for x := box.Min.X + 30; x < box.Max.X && copied == ""; x += 6 {
		click(image.Pt(x, box.Min.Y+16))
		if _, b, ok := r.WriteClipboard(); ok {
			copied = string(b)
		}
	}
	if copied != h.sel.Text() {
		t.Fatalf("copied %q", copied)
	}
	click(at(0, 30)) // a click in the code closes it
	frame(time.Second)
	if h.shown() {
		t.Fatal("still open after a click in the code")
	}
}
