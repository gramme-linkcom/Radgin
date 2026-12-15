package main

import (
	"image"
	"os"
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

// A click on a file in the explorer opens it and leaves the keys with the
// explorer, so Delete asks to delete it. After working in the code, a press
// on the explorer's empty part brings the keys back to the row chosen last.
// (The explorer had no FocusFilter, so Gio dropped its focus every frame and
// Delete did nothing.)
func TestTreeDeleteKey(t *testing.T) {
	a, _, _ := wsDirs(t)
	// not t.TempDir: the engine may still be building the C++ header in
	// here when the test ends, and a failed clean-up would fail the test
	dir, _ := os.MkdirTemp("", "radgin-treekeys")
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("APPDATA", dir)
	t.Setenv("LOCALAPPDATA", dir)
	eng := core.New()
	defer eng.Close()
	u := newUI(nil, eng, loadFonts("", ""), nil)
	// newUI follows the system language; on an English machine that would
	// leave the later tests in English
	t.Cleanup(func() { i18n.Set("ja") })
	u.mode = modeGen
	u.setRoot(a)
	var r input.Router
	now := time.Now()
	frame := func() {
		var ops op.Ops
		now = now.Add(500 * time.Millisecond) // no two clicks make a double click
		gtx := layout.Context{Ops: &ops, Source: r.Source(), Now: now, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(1000, 700))}
		u.Layout(gtx)
		r.Frame(gtx.Ops)
	}
	click := func(x, y float32) {
		p := f32.Pt(x, y)
		r.Queue(pointer.Event{Kind: pointer.Move, Position: p, Source: pointer.Mouse})
		r.Queue(pointer.Event{Kind: pointer.Press, Position: p, Buttons: pointer.ButtonPrimary, Source: pointer.Mouse})
		r.Queue(pointer.Event{Kind: pointer.Release, Position: p, Source: pointer.Mouse})
		frame()
		frame()
	}
	del := func() {
		r.Queue(key.Event{Name: key.NameDeleteForward, State: key.Press})
		frame()
		frame()
	}
	for i := 0; i < 3; i++ {
		frame()
	}
	found := false
	for y := float32(30); y < 400 && !found; y += 6 {
		click(80, y)
		found = strings.HasSuffix(u.gen.sel, "x.go")
	}
	if !found {
		t.Fatalf("x.go's row not found (sel %q)", u.gen.sel)
	}
	if !r.Source().Focused(&u.gen.menu.keys) {
		t.Fatal("the explorer lost the keys after the click")
	}
	del()
	if u.confirm == nil {
		t.Fatal("Delete after a click on a file did nothing")
	}
	u.confirm = nil
	frame()
	click(600, 300) // into the code
	if ed := u.cur(); ed == nil || !r.Source().Focused(ed) {
		t.Fatalf("a click in the code did not give it the keys (tree %v)", r.Source().Focused(&u.gen.menu.keys))
	}
	click(80, 650) // the explorer's empty part
	del()
	if u.confirm == nil || !strings.HasSuffix(u.gen.sel, "x.go") {
		t.Fatalf("Delete after coming back did nothing (sel %q)", u.gen.sel)
	}
}
