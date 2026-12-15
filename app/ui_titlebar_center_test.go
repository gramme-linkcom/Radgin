package main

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
)

// The command box sits in the middle of the window, as in VS Code (it was in
// the middle of the gap between the menus and the buttons, well to the right).
func TestCommandBoxCentred(t *testing.T) {
	u := memUI()
	var r input.Router
	now := time.Now()
	frame := func() {
		var ops op.Ops
		now = now.Add(500 * time.Millisecond)
		gtx := layout.Context{Ops: &ops, Source: r.Source(), Now: now, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(1920, 40))}
		u.titleBar(gtx)
		r.Frame(gtx.Ops)
	}
	opens := func(x float32) bool {
		u.pal.open = false
		p := f32.Pt(x, 20)
		r.Queue(pointer.Event{Kind: pointer.Move, Position: p, Source: pointer.Mouse},
			pointer.Event{Kind: pointer.Press, Position: p, Buttons: pointer.ButtonPrimary, Source: pointer.Mouse},
			pointer.Event{Kind: pointer.Release, Position: p, Source: pointer.Mouse})
		frame()
		frame()
		return u.pal.open
	}
	frame()
	// 460 wide around 960: 730..1190
	for _, x := range []float32{740, 960, 1180} {
		if !opens(x) {
			t.Errorf("a click at %v did not open the palette", x)
		}
	}
	for _, x := range []float32{700, 1220} {
		if opens(x) {
			t.Errorf("a click at %v opened the palette", x)
		}
	}
}
