package editor

import (
	"image"

	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"radgin/theme"
)

// scrollbar is the editor's vertical scrollbar, drawn over the right edge
// of the text as VS Code does: drag the thumb, or press the track to jump
// there and keep dragging.
type scrollbar struct {
	drag  bool
	grab  float32 // where in the thumb it was taken
	hover bool
}

func (e *CodeEditor) layoutScrollbar(gtx layout.Context, size image.Point) {
	if e.Fit {
		return
	}
	s := &e.sbar
	total := float64(e.Buf.lineCount()*e.lineH + e.padTop())
	maxScroll := max(0, total-float64(e.viewH)+float64(e.lineH)*4)
	if maxScroll <= 0 || size.Y <= 0 {
		s.drag = false
		return
	}
	w := gtx.Dp(14)
	trackH := float32(size.Y)
	thumbH := max(float32(gtx.Dp(24)), trackH*trackH/float32(total+float64(e.lineH)*4))
	thumbH = min(thumbH, trackH)
	thumbY := float32(e.scrollY/maxScroll) * (trackH - thumbH)
	setFrom := func(y float32) {
		if trackH > thumbH {
			e.scrollY = min(max(float64((y-s.grab)/(trackH-thumbH))*maxScroll, 0), maxScroll)
			e.closeComp()
			e.hov.reset()
			gtx.Execute(op.InvalidateCmd{}) // draw the new position now
		}
	}
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: s, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel | pointer.Enter | pointer.Leave})
		if !ok {
			break
		}
		pe, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch pe.Kind {
		case pointer.Enter:
			s.hover = true
		case pointer.Leave:
			s.hover = false
		case pointer.Press:
			if pe.Buttons != pointer.ButtonPrimary {
				continue
			}
			s.drag = true
			y := pe.Position.Y
			if y >= thumbY && y < thumbY+thumbH {
				s.grab = y - thumbY
			} else {
				s.grab = thumbH / 2 // jump: the thumb's middle comes under the pointer
				setFrom(y)
			}
		case pointer.Drag:
			if s.drag {
				setFrom(pe.Position.Y)
			}
		case pointer.Release, pointer.Cancel:
			s.drag = false
		}
	}
	thumbY = float32(e.scrollY/maxScroll) * (trackH - thumbH)
	r := image.Rect(size.X-w, 0, size.X, size.Y)
	st := clip.Rect(r).Push(gtx.Ops)
	event.Op(gtx.Ops, s)
	pointer.CursorDefault.Add(gtx.Ops)
	st.Pop()
	if s.hover || s.drag {
		theme.Fill(gtx, r, theme.Alpha(theme.Fg, 0x0c))
	}
	c := theme.Alpha(theme.Fg, 0x30)
	switch {
	case s.drag:
		c = theme.Alpha(theme.Fg, 0x60)
	case s.hover:
		c = theme.Alpha(theme.Fg, 0x48)
	}
	pad := gtx.Dp(3)
	theme.FillRound(gtx, image.Rect(size.X-w+pad, int(thumbY), size.X-pad, int(thumbY+thumbH)), gtx.Dp(3), c)
}
