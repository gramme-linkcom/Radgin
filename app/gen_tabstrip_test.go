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
	"radgin/editor"
	"radgin/theme"
)

// Dragging a tab: a small move is still a click; past it the tab is the
// current one and a copy follows the pointer while the others make room at
// its slot, but the order changes only on release; Esc puts it back; the
// wheel and holding a tab at an end scroll a long row.
func TestDraggingATab(t *testing.T) {
	u := &UI{mode: modeGen, f: loadFonts("", "")}
	for i := 0; i < 4; i++ {
		u.gen.tabs = append(u.gen.tabs, &genTab{ed: editor.NewCodeEditor(nil), untitled: i + 1})
	}
	u.gen.cur = 3
	a, b, c, d := u.gen.tabs[0], u.gen.tabs[1], u.gen.tabs[2], u.gen.tabs[3]
	var r input.Router
	width := 2000
	now := time.Now()
	frame := func() {
		var ops op.Ops
		now = now.Add(16 * time.Millisecond)
		gtx := layout.Context{Ops: &ops, Source: r.Source(), Now: now, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(width, 300))}
		u.tabStrip(gtx)
		u.globalKeys(gtx)
		r.Frame(gtx.Ops)
	}
	ev := func(k pointer.Kind, x, y float32) {
		r.Queue(pointer.Event{Kind: k, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(x, y)})
		frame()
		frame()
	}
	order := func() string {
		s := ""
		for _, t := range u.gen.tabs {
			s += string(rune('a' + t.untitled - 1))
		}
		return s
	}
	shown := func() string { // the order on screen, the slot in capitals
		s := ""
		for _, t := range u.tabOrder() {
			l := rune('a' + t.untitled - 1)
			if u.gen.tabDrag.active(t) {
				l -= 'a' - 'A'
			}
			s += string(l)
		}
		return s
	}
	frame()

	x0 := float32(a.tabX + 20)
	ev(pointer.Press, x0, 10)
	ev(pointer.Move, x0+3, 12) // within the threshold: still a click
	if u.gen.tabDrag.moved {
		t.Fatal("a 3px move counted as a drag")
	}
	ev(pointer.Move, x0+20, 40) // down into the editor: a drag
	if !u.gen.tabDrag.moved || u.gen.cur != 0 {
		t.Fatalf("not dragging the shown tab: %v cur %d", u.gen.tabDrag.moved, u.gen.cur)
	}
	if shown() != "Abcd" {
		t.Fatal("slot", shown())
	}
	// the copy's left edge (20px left of the pointer) just past the middle of
	// b, the first of the others
	ev(pointer.Move, float32(b.tabW/2+25), 15)
	if shown() != "bAcd" || order() != "abcd" {
		t.Fatalf("shown %s, order %s", shown(), order())
	}
	ev(pointer.Move, float32(d.tabX+d.tabW+300), 15) // past the end
	if shown() != "bcdA" {
		t.Fatal("at the end:", shown())
	}
	ev(pointer.Release, float32(d.tabX+d.tabW+300), 15)
	if order() != "bcda" || u.gen.tabs[u.gen.cur] != a || u.gen.tabDrag.t != nil {
		t.Fatalf("after the drop: %s cur %d", order(), u.gen.cur)
	}

	// Esc: back where it was
	x0 = float32(c.tabX + 20)
	ev(pointer.Press, x0, 10)
	ev(pointer.Move, 5, 10)
	if shown() != "Cbda" {
		t.Fatal("slot", shown())
	}
	r.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	frame()
	ev(pointer.Release, 5, 10)
	if order() != "bcda" {
		t.Fatal("moved after Esc:", order())
	}

	// a narrow strip: the wheel scrolls it, and so does a tab held at its end
	width = b.tabW + 40
	frame()
	r.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(10, 10), Scroll: f32.Pt(0, 60)})
	frame()
	if u.gen.tabScroll != 60 {
		t.Fatal("wheel:", u.gen.tabScroll)
	}
	r.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(10, 10), Scroll: f32.Pt(0, -500)})
	frame()
	if u.gen.tabScroll != 0 {
		t.Fatal("wheel back:", u.gen.tabScroll)
	}
	ev(pointer.Press, 10, 10)
	ev(pointer.Move, float32(width-2), 10)
	for i := 0; i < 200 && u.gen.tabScroll < 200; i++ {
		frame()
	}
	if u.gen.tabScroll < 200 {
		t.Fatal("no scrolling at the end:", u.gen.tabScroll)
	}
	ev(pointer.Release, float32(width-2), 10)
	if u.gen.tabs[len(u.gen.tabs)-1] != b {
		t.Fatal("not dropped at the far end:", order())
	}
}

// RADGIN_SHOT=dir: a tab held over the editor, its slot in the row
func TestShotTabDrag(t *testing.T) {
	u := &UI{mode: modeGen, f: loadFonts("", "")}
	for _, p := range []string{"main.cpp", "solve.py", "util.go", "README.md"} {
		tab := &genTab{path: filepath.Join("C:/work", p), ed: editor.NewCodeEditor(nil)}
		tab.ed.Lang = editor.LangFor(p)
		u.gen.tabs = append(u.gen.tabs, tab)
	}
	size := image.Pt(1100, 260)
	draw := func(gtx layout.Context) {
		theme.Fill(gtx, image.Rectangle{Max: size}, theme.Bg0)
		gtx.Constraints = layout.Exact(image.Pt(size.X, gtx.Dp(34)))
		u.tabStrip(gtx)
	}
	var ops op.Ops
	draw(layout.Context{Ops: &ops, Metric: unit.Metric{PxPerDp: 1.5, PxPerSp: 1.5}, Constraints: layout.Exact(size)})
	d := &u.gen.tabDrag
	a := u.gen.tabs[0]
	*d = tabDrag{t: a, moved: true, grab: f32.Pt(40, 20), at: f32.Pt(float32(u.gen.tabs[2].tabX+30), 95)}
	d.slot = u.dropSlot()
	shot(t, "tabdrag", size, draw)
}
