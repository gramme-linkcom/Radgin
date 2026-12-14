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

// Code and a PDF side by side: going back and forth (by pressing a pane or
// choosing its tab) moves the focus only; each tab stays in its pane, and the
// PDF is drawn in the pane without the focus too.
func TestSplitCodeAndPDFStayInPlace(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "doc.pdf")
	writePDF(t, p, 3)
	u := &UI{mode: modeGen, f: loadFonts("", ""), cfg: core.Settings{FontSize: 15}, S: &State{}}
	code := u.newTab(filepath.Join(dir, "a.cpp"))
	code.ed.SetFileBytes([]byte("int main(){}\n"))
	pdf := u.openPDFTab(p)
	defer pdf.pdf.close()
	u.gen.tabs = []*genTab{code, pdf}
	u.selectTab(0)
	u.selectTab(1) // the PDF in front, the code beside it
	u.toggleSplit()
	waitPDF(t, pdf.pdf)
	s := &u.splitEd
	var r input.Router
	now := time.Now()
	frame := func() {
		var ops op.Ops
		now = now.Add(16 * time.Millisecond)
		gtx := layout.Context{Ops: &ops, Source: r.Source(), Now: now, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(1000, 600))}
		u.splitPanes(gtx)
		r.Frame(gtx.Ops)
	}
	// where each tab is: the current one is on the left unless s.right is false
	side := func(tb *genTab) string {
		curLeft := s.right
		if (u.curTab() == tb) == curLeft {
			return "left"
		}
		return "right"
	}
	frame()
	pdfSide, codeSide := side(pdf), side(code)
	if pdfSide == codeSide {
		t.Fatalf("both on the %s", pdfSide)
	}
	// choose the code tab in the tab bar, then the PDF tab: nobody moves
	for _, tb := range []*genTab{code, pdf, code} {
		u.selectTab(u.tabIndex(tb))
		frame()
		if !s.on || u.curTab() != tb || side(pdf) != pdfSide || side(code) != codeSide {
			t.Fatalf("after choosing %s: on=%v cur=%s pdf %s (was %s), code %s (was %s)",
				tb.name(), s.on, u.curTab().name(), side(pdf), pdfSide, side(code), codeSide)
		}
	}
	// the PDF, now in the pane without the focus, is drawn there: its pages
	// are asked for
	pdf.pdf.mu.Lock()
	wanted := len(pdf.pdf.want)
	pdf.pdf.mu.Unlock()
	if s.other != pdf || wanted == 0 {
		t.Fatalf("PDF in the other pane not drawn (other=%s, pages wanted %d)", s.other.name(), wanted)
	}
}
