package editor

import (
	"image"
	"strings"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"radgin/core"
	"radgin/theme"
)

// Enter in a snippet field ends the snippet: one line break, at the caret
// (not mirrored into the other field), and backspace takes it back.
func TestSnipEnterEndsSnippet(t *testing.T) {
	e := NewCodeEditor(theme.LoadFonts("", ""))
	e.Lang = LangCpp
	e.SetText("")
	var r input.Router
	now := time.Now()
	frame := func() {
		now = now.Add(50 * time.Millisecond)
		var ops op.Ops
		gtx := layout.Context{Ops: &ops, Source: r.Source(), Now: now, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(800, 400))}
		e.Layout(gtx)
		r.Frame(gtx.Ops)
	}
	e.Focus()
	frame()
	frame()
	e.expandSnippet(0, 0, "${v}.begin(), ${v}.end()")
	frame()
	keyp := func(n key.Name) {
		r.Queue(key.Event{Name: n, State: key.Press})
		frame()
		r.Queue(key.Event{Name: n, State: key.Release})
		frame()
	}
	for range 13 {
		keyp(key.NameReturn)
	}
	e.SetDiagnostics([]core.Diagnostic{{Line: 14, Col: 1, Severity: "error", Message: "x"}})
	frame()
	if want := strings.Repeat("\n", 13) + ".begin(), v.end()"; e.Text() != want || e.snip != nil {
		t.Fatalf("after enters: %q", e.Text())
	}
	for range 13 {
		keyp(key.NameDeleteBackward)
	}
	if e.Text() != ".begin(), v.end()" {
		t.Fatalf("after backspaces: %q", e.Text())
	}
}
