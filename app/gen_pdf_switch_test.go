package main

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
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

// Code and a PDF side by side, the focus in the code: Page Down with the
// pointer over the PDF scrolls the PDF (the code stays); over the code, it
// is the code's again.
func TestPageDownOverPDF(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "doc.pdf")
	writePDF(t, p, 6)
	u := &UI{mode: modeGen, f: loadFonts("", ""), cfg: core.Settings{FontSize: 15}, S: &State{}}
	code := u.newTab(filepath.Join(dir, "a.cpp"))
	src := ""
	for i := 0; i < 200; i++ {
		src += "int x;\n"
	}
	code.ed.SetFileBytes([]byte(src))
	pdf := u.openPDFTab(p)
	defer pdf.pdf.close()
	u.gen.tabs = []*genTab{code, pdf}
	u.selectTab(0)
	u.selectTab(1)
	u.toggleSplit()
	waitPDF(t, pdf.pdf)
	u.selectTab(0) // the focus to the code
	var r input.Router
	now := time.Now()
	frame := func() {
		var ops op.Ops
		now = now.Add(16 * time.Millisecond)
		gtx := layout.Context{Ops: &ops, Source: r.Source(), Now: now, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(1000, 600))}
		u.globalKeys(gtx)
		u.splitPanes(gtx)
		r.Frame(gtx.Ops)
	}
	for i := 0; i < 4; i++ {
		frame()
	}
	pdfX, codeX := float32(750), float32(250)
	if !u.splitEd.right { // the current tab (the code) is on the right
		pdfX, codeX = 250, 750
	}
	// a click in the code gives it the focus
	r.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(codeX, 100)},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(codeX, 100)})
	frame()
	frame()
	if !code.ed.Focused() || u.curTab() != code {
		t.Fatal("the code does not have the focus")
	}
	pageDown := func(x float32) {
		r.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(x, 300)})
		frame()
		frame()
		r.Queue(key.Event{Name: key.NamePageDown, State: key.Press}, key.Event{Name: key.NamePageDown, State: key.Release})
		frame()
		frame()
	}
	caret := code.ed.Caret()
	pageDown(pdfX)
	if pdf.pdf.y == 0 {
		t.Fatal("Page Down over the PDF did not scroll it")
	}
	if code.ed.Caret() != caret || !code.ed.Focused() {
		t.Errorf("the code moved (caret %d, was %d) or lost the focus", code.ed.Caret(), caret)
	}
	// the wheel over the PDF scrolls it too, the focus staying in the code
	// (the dimmed pane let no pointer through before 0.10.18)
	y0 := pdf.pdf.y
	r.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(pdfX, 300), Scroll: f32.Pt(0, 120)})
	frame()
	frame()
	if pdf.pdf.y <= y0 || !code.ed.Focused() || u.curTab() != code {
		t.Errorf("wheel over the PDF: y %d (was %d), code focused %v", pdf.pdf.y, y0, code.ed.Focused())
	}
	y := pdf.pdf.y
	pageDown(codeX)
	if pdf.pdf.y != y {
		t.Errorf("Page Down over the code scrolled the PDF")
	}
	if code.ed.Caret() == caret {
		t.Errorf("Page Down over the code did not reach the code")
	}
}
