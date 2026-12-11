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

// ---------------------------------------------------------------- the minimap: the whole file in miniature at the right
//
// Each line is a thin bar from its indent to its end, two pixels high; it
// scrolls with the text when the file is longer than the view. A press or
// drag on it scrolls the text there.

type minimap struct {
	drag bool
}

// MinimapW is the minimap's width (0 when it is off).
func (e *CodeEditor) minimapW(gtx layout.Context) int {
	if !e.Minimap || e.Fit || e.viewW < gtx.Dp(400) {
		return 0
	}
	return gtx.Dp(72)
}

func (e *CodeEditor) layoutMinimap(gtx layout.Context, size image.Point) {
	w := e.minimapW(gtx)
	if w == 0 {
		return
	}
	x0 := size.X - w - gtx.Dp(14) // left of the scrollbar
	n := e.Buf.lineCount()
	ph := max(gtx.Dp(2), 2)
	total := n * ph
	maxOff := max(total-size.Y, 0)
	maxScroll := max(0, float64(e.totalRows()*e.lineH+e.padTop())-float64(e.viewH)+float64(e.lineH)*4)
	frac := 0.0
	if maxScroll > 0 {
		frac = e.scrollY / maxScroll
	}
	off := int(frac * float64(maxOff))
	mm := &e.mm

	// scroll to a press or drag
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: mm, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
		if !ok {
			break
		}
		pe, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch pe.Kind {
		case pointer.Press:
			mm.drag = pe.Buttons == pointer.ButtonPrimary
			fallthrough
		case pointer.Drag:
			if mm.drag {
				line := (int(pe.Position.Y) + off) / ph
				e.scrollY = min(max(float64(e.lineRow(line)*e.lineH)-float64(e.viewH)/2, 0), maxScroll)
				e.closeComp()
				e.hov.reset()
				gtx.Execute(op.InvalidateCmd{})
			}
		case pointer.Release, pointer.Cancel:
			mm.drag = false
		}
	}

	defer op.Offset(image.Pt(x0, 0)).Push(gtx.Ops).Pop()
	r := image.Rect(0, 0, w, size.Y)
	defer clip.Rect(r).Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, mm)
	pointer.CursorDefault.Add(gtx.Ops)
	theme.Fill(gtx, r, theme.Bg1)
	theme.Fill(gtx, image.Rect(0, 0, 1, size.Y), theme.Alpha(theme.Line, 0x80))

	// the visible part of the text
	// (lines, not rows: the minimap does not wrap)
	topL := e.lineOfRow(int(e.scrollY) / max(e.lineH, 1))
	botL := e.lineOfRow((int(e.scrollY) + e.viewH) / max(e.lineH, 1))
	vy := topL*ph - off
	vh := max((botL-topL+1)*ph, gtx.Dp(8))
	theme.Fill(gtx, image.Rect(0, vy, w, vy+vh), theme.Alpha(theme.Fg, 0x14))

	cw := float32(w-gtx.Dp(8)) / 100 // a hundred columns fit
	first, last := off/ph, min(n-1, (off+size.Y)/ph)
	bar := theme.Alpha(theme.Fg3, 0x90)
	cl := e.Buf.lineOf(e.caret)
	for i := first; i <= last; i++ {
		st, end := e.Buf.lineStart(i), e.Buf.lineEnd(i)
		if end <= st {
			continue
		}
		rs := e.Buf.slice(st, min(end, st+100))
		ind := 0
		for ind < len(rs) && (rs[ind] == ' ' || rs[ind] == '\t') {
			if rs[ind] == '\t' {
				ind += tabWidth - 1
			}
			ind++
		}
		cols := min(end-st, 100)
		y := i*ph - off
		a := gtx.Dp(4) + int(float32(min(ind, cols))*cw)
		b := gtx.Dp(4) + int(float32(cols)*cw)
		if b > a {
			theme.Fill(gtx, image.Rect(a, y, b, y+ph-1), bar)
		}
		if m, ok := e.GitMarks[i]; ok {
			c := theme.RGB(0x1b81a8)
			if m == 'a' {
				c = theme.RGB(0x587c0c)
			} else if m == 'd' {
				c = theme.RGB(0x94151b)
			}
			theme.Fill(gtx, image.Rect(0, y, gtx.Dp(3), y+ph), c)
		}
		if i == cl {
			theme.Fill(gtx, image.Rect(0, y, w, y+ph), theme.Alpha(theme.Amber, 0x70))
		}
	}
}
