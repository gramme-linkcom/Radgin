package main

import (
	"image"
	"os"
	"path/filepath"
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
	"radgin/i18n"
)

// Shift+drag of a file from the explorer onto the code types its path
// (relative to the code's folder) where it was dropped; without Shift the
// file opens as before.
func TestTreeShiftDropPath(t *testing.T) {
	a, _, _ := wsDirs(t) // a/x.go, a/sub/y.go
	dir, _ := os.MkdirTemp("", "radgin-droppath")
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("APPDATA", dir)
	t.Setenv("LOCALAPPDATA", dir)
	eng := core.New()
	defer eng.Close()
	u := newUI(nil, eng, loadFonts("", ""), nil)
	t.Cleanup(func() { i18n.Set("ja") })
	u.mode = modeGen
	u.setRoot(a)
	u.gen.expanded[filepath.Join(a, "sub")] = true
	main := filepath.Join(a, "main.typ")
	os.WriteFile(main, []byte("AAAA\nBBBB\nCCCC\n"), 0o644)
	u.openPath(main)
	var r input.Router
	now := time.Now()
	frame := func() {
		var ops op.Ops
		now = now.Add(500 * time.Millisecond)
		gtx := layout.Context{Ops: &ops, Source: r.Source(), Now: now, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(1000, 700))}
		u.Layout(gtx)
		r.Frame(gtx.Ops)
	}
	move := func(x, y float32) {
		r.Queue(pointer.Event{Kind: pointer.Move, Position: f32.Pt(x, y), Source: pointer.Mouse})
		frame()
	}
	for i := 0; i < 3; i++ {
		frame()
	}
	ed := u.cur()
	if ed == nil || !strings.HasSuffix(u.curTab().path, "main.typ") {
		t.Fatal("main.typ is not open")
	}
	// find y.go's row (a click selects it)
	rowY := float32(-1)
	for y := float32(30); y < 400; y += 6 {
		move(80, y)
		r.Queue(pointer.Event{Kind: pointer.Press, Position: f32.Pt(80, y), Buttons: pointer.ButtonPrimary, Source: pointer.Mouse},
			pointer.Event{Kind: pointer.Release, Position: f32.Pt(80, y), Source: pointer.Mouse})
		frame()
		if strings.HasSuffix(u.gen.sel, "y.go") {
			rowY = y
			break
		}
	}
	if rowY < 0 {
		t.Fatal("y.go's row not found")
	}
	// back to main.typ, and the pointer over its second line (the editor
	// learns where it is from the move)
	for i, tb := range u.gen.tabs {
		if strings.HasSuffix(tb.path, "main.typ") {
			u.selectTab(i)
		}
	}
	frame()
	ed = u.cur()
	var lineY float32 = -1
	for y := float32(60); y < 300; y += 2 {
		move(600, y)
		if ed.AtWindow(image.Pt(600, int(y))) {
			// the second line: one line below the text's first line
			lineY = y
			break
		}
	}
	if lineY < 0 {
		t.Fatal("the editor never learnt where it is")
	}
	// Shift+drag y.go's row onto the code, on the line "BBBB"
	target := float32(-1)
	for y := lineY; y < 400; y += 2 {
		p := image.Pt(600, int(y))
		if off := ed.OffsetAtWindowForTest(p); off >= len("AAAA\n") && off <= len("AAAA\nBBBB") {
			target = y
			break
		}
	}
	if target < 0 {
		t.Fatal("line 2 not found on screen")
	}
	tabs := len(u.gen.tabs)
	r.Queue(pointer.Event{Kind: pointer.Move, Position: f32.Pt(80, rowY), Source: pointer.Mouse},
		pointer.Event{Kind: pointer.Press, Position: f32.Pt(80, rowY), Buttons: pointer.ButtonPrimary, Source: pointer.Mouse})
	frame()
	for x := float32(100); x <= 600; x += 50 {
		r.Queue(pointer.Event{Kind: pointer.Move, Position: f32.Pt(x, rowY+(target-rowY)*(x-100)/500), Buttons: pointer.ButtonPrimary, Source: pointer.Mouse})
		frame()
	}
	r.Queue(pointer.Event{Kind: pointer.Release, Position: f32.Pt(600, target), Modifiers: key.ModShift, Source: pointer.Mouse})
	frame()
	frame()
	got := ed.Buf.String()
	if !strings.Contains(got, "sub/y.go") || !strings.HasPrefix(got, "AAAA\n") || strings.Contains(got, `\`) {
		t.Fatalf("text after the drop: %q", got)
	}
	if i := strings.Index(got, "sub/y.go"); i < len("AAAA\n") || i > len("AAAA\nBBBB") {
		t.Errorf("inserted at %d, not on line 2: %q", i, got)
	}
	if n := len(u.gen.tabs); n != tabs || u.cur() != ed {
		t.Errorf("%d tabs (were %d), or another tab in front: the file was opened instead", n, tabs)
	}
}

func TestPathFrom(t *testing.T) {
	for _, c := range [][3]string{
		{`C:\p\a\main.cpp`, `C:\p\a\lib\x.h`, "lib/x.h"},
		{`C:\p\a\main.cpp`, `C:\p\b\y.h`, "../b/y.h"},
		{``, `C:\p\b\y.h`, "C:/p/b/y.h"},
		{`C:\p\a\main.cpp`, `D:\q.h`, "D:/q.h"},
	} {
		if got := pathFrom(c[0], c[1]); got != c[2] {
			t.Errorf("pathFrom(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}
