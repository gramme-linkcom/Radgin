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

// The side panel's bar (competitive-programming window) and the file tree's
// bar follow the mouse exactly while the bar itself moves under it; the side
// panel's used to measure from the bar, and its edge shook.
func TestSideBarsDrag(t *testing.T) {
	const W, H = 1000, 600
	run := func(name string, after bool, size0 int, layoutBar func(u *UI, gtx layout.Context), shown func(u *UI, s int), size func(u *UI) int, dx float32, want int) {
		u := &UI{}
		u.sideMin, u.sideMax = 300, 640
		u.gen.treeMin, u.gen.treeMax = 150, 500
		shown(u, size0)
		var r input.Router
		frame := func() {
			var ops op.Ops
			gtx := layout.Context{Ops: &ops, Source: r.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
				Constraints: layout.Exact(image.Pt(W, H))}
			shown(u, size(u))
			barX := size(u) // the file tree's bar sits at its width,
			if after {      // the side panel's before it
				barX = W - size(u) - 1
			}
			st := op.Offset(image.Pt(barX, 0)).Push(gtx.Ops)
			layoutBar(u, gtx)
			st.Pop()
			r.Frame(gtx.Ops)
		}
		ev := func(k pointer.Kind, x float32) pointer.Event {
			return pointer.Event{Kind: k, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(x, 100)}
		}
		frame()
		x := float32(size0)
		if after {
			x = float32(W - size0 - 1)
		}
		r.Queue(ev(pointer.Press, x))
		frame()
		for _, step := range []float32{dx / 4, dx / 4, dx / 2} {
			r.Queue(ev(pointer.Move, x+step/3), ev(pointer.Move, x+2*step/3), ev(pointer.Move, x+step)) // several moves in a frame
			x += step
			frame()
			frame() // a frame with nothing new must not move it
		}
		r.Queue(ev(pointer.Release, x))
		frame()
		if got := size(u); got != want {
			t.Errorf("%s: size %d, want %d", name, got, want)
		}
	}
	run("side panel", true, 400, func(u *UI, gtx layout.Context) { u.splitter(gtx) },
		func(u *UI, s int) { u.sideShown = min(max(s, u.sideMin), u.sideMax); u.sideW = u.sideShown },
		func(u *UI) int { return u.sideW }, -100, 500)
	run("file tree", false, 250, func(u *UI, gtx layout.Context) { u.treeSplitter(gtx) },
		func(u *UI, s int) {
			u.gen.treeShown = min(max(s, u.gen.treeMin), u.gen.treeMax)
			u.gen.treeW = u.gen.treeShown
		},
		func(u *UI) int { return u.gen.treeW }, 80, 330)
}
