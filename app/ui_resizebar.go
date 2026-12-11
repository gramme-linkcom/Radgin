package main

import (
	"image"

	"gioui.org/gesture"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"

	"radgin/theme"
)

// ---------------------------------------------------------------- the bars that resize a panel
//
// A bar between two panels, dragged to change the size of one of them (the
// side panel in a competitive-programming window, the file tree, the bottom
// panel). The bar moves while the panel changes size, and a pointer position
// measured from the bar moves with it: each frame then corrects the last
// and the edge shakes. So the positions are measured from the panel's far
// edge, which stays where it is, and the size is the one at the press plus
// how far the pointer has gone since.

// resizeBar is one such bar's state.
type resizeBar struct {
	drag  gesture.Drag
	grab  float32 // where the pointer was at the press, from the far edge
	start int     // the panel's size at the press
}

func axisPos(axis gesture.Axis, p image.Point) int {
	if axis == gesture.Vertical {
		return p.Y
	}
	return p.X
}

// Update reads the bar's drags and returns the panel's new size, limited to
// lo..hi, when it moved. shown is the panel's size now; after says the
// panel lies after the bar (right of it, or below it), else before it.
func (b *resizeBar) Update(gtx layout.Context, axis gesture.Axis, shown int, after bool, lo, hi int) (size int, moved bool) {
	for {
		ev, ok := b.drag.Update(gtx.Metric, gtx.Source, axis)
		if !ok {
			return
		}
		p := ev.Position.X
		if axis == gesture.Vertical {
			p = ev.Position.Y
		}
		switch ev.Kind {
		case pointer.Press:
			b.grab, b.start = p, shown
		case pointer.Drag:
			d := p - b.grab
			if after {
				d = -d // the far edge is behind the pointer's way: going on shrinks the panel
			}
			size, moved = min(max(b.start+int(d), lo), max(hi, lo)), true
		}
	}
}

// Layout draws the bar's line (amber while dragged) and its grab area,
// which reaches a few pixels to both sides, and returns its size: 1 across
// and length along.
func (b *resizeBar) Layout(gtx layout.Context, axis gesture.Axis, length, shown int, after bool) layout.Dimensions {
	c := theme.Line
	if b.drag.Dragging() {
		c = theme.Amber
	}
	// the grab area's space starts at the panel's far edge: after the bar
	// that is shown further on, before it shown back
	off := -shown
	if after {
		off = shown
	}
	dim, area, shift := image.Pt(1, length), image.Rect(-off-gtx.Dp(3), 0, -off+gtx.Dp(4), length), image.Pt(off, 0)
	if axis == gesture.Vertical {
		dim, area, shift = image.Pt(length, 1), image.Rect(0, -off-gtx.Dp(3), length, -off+gtx.Dp(4)), image.Pt(0, off)
	}
	theme.Fill(gtx, image.Rectangle{Max: dim}, c)
	of := op.Offset(shift).Push(gtx.Ops)
	st := clip.Rect(area).Push(gtx.Ops)
	b.drag.Add(gtx.Ops)
	if axis == gesture.Vertical {
		pointer.CursorRowResize.Add(gtx.Ops)
	} else {
		pointer.CursorColResize.Add(gtx.Ops)
	}
	st.Pop()
	of.Pop()
	return layout.Dimensions{Size: dim}
}
