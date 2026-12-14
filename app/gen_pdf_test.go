package main

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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

// writePDF writes a small PDF of n pages, each saying its number.
func writePDF(t *testing.T, path string, n int) {
	var b strings.Builder
	var offs []int
	obj := func(s string) {
		offs = append(offs, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(offs), s)
	}
	b.WriteString("%PDF-1.4\n")
	kids := make([]string, n)
	for i := range kids {
		kids[i] = fmt.Sprintf("%d 0 R", 4+2*i)
	}
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), n))
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	for i := 0; i < n; i++ {
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents %d 0 R /Resources << /Font << /F1 3 0 R >> >> >>", 5+2*i))
		s := fmt.Sprintf("BT /F1 48 Tf 72 680 Td (Page %d) Tj ET 0 0 1 RG 4 w 72 600 m 540 600 l S BT /F1 14 Tf 72 560 Td (Radgin PDF viewer test - the quick brown fox.) Tj ET", i+1)
		obj(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(s), s))
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offs)+1, x)
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

func waitPDF(t *testing.T, v *pdfView) {
	for i := 0; !v.ready(); i++ {
		if i > 1000 {
			t.Fatal("the PDF never loaded")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if v.err != "" {
		if runtime.GOOS != "windows" {
			t.Skip(v.err)
		}
		t.Fatal(v.err)
	}
}

// pdfFrame lays the viewer out until every page in view is drawn.
func pdfFrame(t *testing.T, u *UI, tab *genTab, r *input.Router, size image.Point) {
	gtx := layout.Context{Ops: new(op.Ops), Now: time.Now(), Metric: unit.Metric{PxPerDp: 1.5, PxPerSp: 1.5},
		Constraints: layout.Exact(size), Source: r.Source()}
	for i := 0; ; i++ {
		gtx.Ops.Reset()
		u.pdfView(gtx, tab)
		r.Frame(gtx.Ops)
		v := tab.pdf
		v.mu.Lock()
		done := len(v.want) > 0
		for p := range v.want {
			if pg := v.pages[p]; pg == nil || pg.busy || pg.w != v.want[p] {
				done = false
			}
		}
		v.mu.Unlock()
		if done {
			return
		}
		if i > 300 {
			t.Fatal("the pages were never drawn")
		}
		time.Sleep(20 * time.Millisecond)
		gtx.Now = time.Now()
	}
}

func TestPDFViewer(t *testing.T) {
	p := filepath.Join(t.TempDir(), "doc.pdf")
	writePDF(t, p, 12)
	u := &UI{f: loadFonts("", ""), cfg: core.Settings{FontSize: 15}}
	tab, err := u.loadTab(p)
	if err != nil || tab.pdf == nil {
		t.Fatal("not opened as a PDF", err)
	}
	defer tab.pdf.close()
	waitPDF(t, tab.pdf)
	v := tab.pdf
	if n := v.pageCount(); n != 12 {
		t.Fatalf("pages = %d, want 12", n)
	}
	if s := v.doc.sizes[0]; s.W < 611 || s.W > 613 || s.H < 791 || s.H > 793 {
		t.Fatalf("page size = %v, want 612×792", s)
	}
	r := new(input.Router)
	size := image.Pt(800, 600)
	pdfFrame(t, u, tab, r, size)
	if v.cur != 0 || len(v.pages) > 3 {
		t.Fatalf("cur=%d, %d pages kept", v.cur, len(v.pages))
	}
	// the wheel scrolls down…
	for i := 0; i < 30; i++ {
		r.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(400, 300), Scroll: f32.Pt(0, 200)})
		pdfFrame(t, u, tab, r, size)
	}
	if v.cur < 3 {
		t.Fatalf("after scrolling cur = %d", v.cur)
	}
	v.mu.Lock()
	kept := len(v.pages)
	_, far := v.pages[0]
	v.mu.Unlock()
	if kept > 4 || far {
		t.Fatalf("pages out of view were kept: %d (page 1 kept: %v)", kept, far)
	}
	// …and Ctrl+wheel zooms
	z := v.zoom
	r.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(400, 300), Scroll: f32.Pt(0, -100), Modifiers: key.ModShortcut})
	pdfFrame(t, u, tab, r, size)
	if v.zoom <= z {
		t.Fatalf("zoom %v → %v", z, v.zoom)
	}
	// keys: Ctrl+0 back to fit, End to the last page
	r.Queue(key.FocusEvent{Focus: true})
	for _, e := range []key.Event{{Name: "0", Modifiers: key.ModShortcut}, {Name: key.NameEnd}} {
		e.State = key.Press
		r.Queue(e)
		pdfFrame(t, u, tab, r, size)
	}
	if v.zoom != 1 || v.cur != 11 {
		t.Fatalf("zoom=%v cur=%d, want 1 and 11", v.zoom, v.cur)
	}
}

func TestShotPDF(t *testing.T) {
	if os.Getenv("RADGIN_SHOT") == "" {
		t.Skip("RADGIN_SHOT is not set")
	}
	p := filepath.Join(t.TempDir(), "doc.pdf")
	writePDF(t, p, 5)
	u := &UI{f: loadFonts("", ""), cfg: core.Settings{FontSize: 15}}
	tab := u.openPDFTab(p)
	defer tab.pdf.close()
	waitPDF(t, tab.pdf)
	size := image.Pt(900, 600)
	r := new(input.Router)
	pdfFrame(t, u, tab, r, size)
	shot(t, "pdf_fit", size, func(gtx layout.Context) { u.pdfView(gtx, tab) })
	tab.pdf.setZoom(0.4, 0)
	pdfFrame(t, u, tab, r, size)
	time.Sleep(200 * time.Millisecond)
	pdfFrame(t, u, tab, r, size)
	shot(t, "pdf_zoomed_out", size, func(gtx layout.Context) { u.pdfView(gtx, tab) })
}

// Grabbing the page moves it; the bars can be dragged too.
func TestPDFDragAndBars(t *testing.T) {
	p := filepath.Join(t.TempDir(), "doc.pdf")
	writePDF(t, p, 6)
	u := &UI{f: loadFonts("", ""), cfg: core.Settings{FontSize: 15}}
	tab, err := u.loadTab(p)
	if err != nil || tab.pdf == nil {
		t.Fatal("not opened as a PDF", err)
	}
	defer tab.pdf.close()
	waitPDF(t, tab.pdf)
	v := tab.pdf
	r := new(input.Router)
	size := image.Pt(800, 600)
	pdfFrame(t, u, tab, r, size)
	v.setZoom(2, 100) // wider than the view: both bars
	pdfFrame(t, u, tab, r, size)
	pdfFrame(t, u, tab, r, size)
	ev := func(k pointer.Kind, x, y float32) {
		r.Queue(pointer.Event{Kind: k, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(x, y)})
		pdfFrame(t, u, tab, r, size)
	}
	// grab the page and pull it up-left: the view moves down-right
	y0, x0 := v.y, v.hx
	ev(pointer.Press, 400, 300)
	ev(pointer.Move, 340, 220)
	ev(pointer.Release, 340, 220)
	if v.y != y0+80 || v.hx != x0+60 {
		t.Fatalf("grab: y %d→%d (want +80), hx %d→%d (want +60)", y0, v.y, x0, v.hx)
	}
	// the vertical bar: drag its thumb to the bottom
	_, _, hasV, hasH := v.bars(layout.Context{Metric: unit.Metric{PxPerDp: 1.5, PxPerSp: 1.5}}, size, 45, 555)
	if !hasV || !hasH {
		t.Fatalf("bars: vertical %v, horizontal %v", hasV, hasH)
	}
	ev(pointer.Press, 795, 60)
	ev(pointer.Move, 795, 590)
	ev(pointer.Release, 795, 590)
	if v.y < v.totalH-v.viewH-5 {
		t.Fatalf("vertical bar: y=%d of %d", v.y, v.totalH-v.viewH)
	}
	// the horizontal bar: drag its thumb to the left end
	ev(pointer.Press, 400, 595)
	ev(pointer.Move, 0, 595)
	ev(pointer.Release, 0, 595)
	if v.hx != 0 {
		t.Fatalf("horizontal bar: hx=%d", v.hx)
	}
}
