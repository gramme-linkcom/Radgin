package main

import (
	"image"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

// Dragging the bottom panel's bar moves it with the mouse, also when a
// frame brings several moves at once (it used to overshoot and shake).
func TestBottomSplitterDrag(t *testing.T) {
	u := &UI{}
	u.term.h = 200
	var r input.Router
	const avail = 600
	frame := func() {
		var ops op.Ops
		gtx := layout.Context{Ops: &ops, Source: r.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(800, avail))}
		u.term.shownH = min(max(u.term.h, 80), avail-80) // as withBottomPanel does
		st := op.Offset(image.Pt(0, avail-u.term.shownH-1)).Push(gtx.Ops)
		u.bottomSplitter(gtx, avail)
		st.Pop()
		r.Frame(gtx.Ops)
	}
	ev := func(k pointer.Kind, y float32) pointer.Event {
		return pointer.Event{Kind: k, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(100, y)}
	}
	frame()
	y := float32(avail - 200 - 1)
	r.Queue(ev(pointer.Press, y))
	frame()
	for _, step := range []float32{-30, -30, -40} {
		// three moves in one frame
		r.Queue(ev(pointer.Move, y+step/3), ev(pointer.Move, y+2*step/3), ev(pointer.Move, y+step))
		y += step
		frame()
	}
	r.Queue(ev(pointer.Release, y))
	frame()
	if u.term.h != 300 {
		t.Fatalf("height %d, want 300", u.term.h)
	}
}
