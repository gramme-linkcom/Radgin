package main

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"radgin/core"
)

// Back from a PDF tab, typed text goes at the caret: the editor tells the
// IME where its caret is again (it had forgotten while the PDF had focus).
// A PDF tab is never "unsaved".
func TestTypingAfterPDFTab(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "doc.pdf")
	writePDF(t, p, 3)
	u := &UI{mode: modeGen, f: loadFonts("", ""), cfg: core.Settings{FontSize: 15}}
	code := u.newTab(filepath.Join(dir, "a.cpp"))
	code.ed.SetFileBytes([]byte("line1\nline2\nline3\nline4\n"))
	code.saved = code.ed.Buf.Version
	pdf := u.openPDFTab(p)
	defer pdf.pdf.close()
	u.gen.tabs = []*genTab{code, pdf}
	var r input.Router
	now := time.Now()
	frame := func() {
		var ops op.Ops
		now = now.Add(16 * time.Millisecond)
		gtx := layout.Context{Ops: &ops, Source: r.Source(), Now: now, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(900, 600))}
		u.editorArea(gtx)
		r.Frame(gtx.Ops)
	}
	u.selectTab(0)
	frame()
	frame()
	code.ed.PlaceCaret(len("line1\nline2\nli"))
	frame()
	frame()
	u.selectTab(1)
	waitPDF(t, pdf.pdf)
	frame()
	frame()
	u.selectTab(0)
	frame()
	frame()
	before := code.ed.Caret()
	st := r.EditorState()
	r.Queue(key.EditEvent{Range: key.Range{Start: st.Selection.Start, End: st.Selection.End}, Text: "x"})
	frame()
	frame()
	if got := code.ed.Buf.String(); got != "line1\nline2\nlixne3\nline4\n" || code.ed.Caret() != before+1 {
		t.Fatalf("typed at the wrong place: %q, caret %d", got, code.ed.Caret())
	}
	if pdf.dirty() {
		t.Fatal("a PDF tab shows as unsaved")
	}
}
