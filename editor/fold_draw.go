package editor

import (
	"image"
	"unicode/utf8"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"radgin/theme"
)

// ---------------------------------------------------------------- drawing folds

// drawFoldChevron draws the arrow in the gutter next to the text for the line
// at y: pointing down while the block is open, right while it is folded.
func (e *CodeEditor) drawFoldChevron(gtx layout.Context, y int, open bool) {
	s := float32(gtx.Dp(3))
	cx := float32(e.gutterW - gtx.Dp(9))
	cy := float32(y) + float32(e.lineH)/2
	col := theme.Fg4
	if !open {
		col = theme.Fg2 // a folded line is easier to see than an open one
	}
	theme.StrokePath(gtx, col, float32(gtx.Dp(1))*1.3, func(p *clip.Path) {
		if open {
			p.MoveTo(f32.Pt(cx-s, cy-s/2))
			p.LineTo(f32.Pt(cx, cy+s/2))
			p.LineTo(f32.Pt(cx+s, cy-s/2))
		} else {
			p.MoveTo(f32.Pt(cx-s/2, cy-s))
			p.LineTo(f32.Pt(cx+s/2, cy))
			p.LineTo(f32.Pt(cx-s/2, cy+s))
		}
	})
}

// drawFoldPill draws the "…" after the first line of a folded block, with the
// closing bracket that went with it, and remembers where it is.
func (e *CodeEditor) drawFoldPill(gtx layout.Context, x, y, line int, f fold) {
	label := "…"
	if f.closer != "" {
		label += " " + f.closer
	}
	x += int(e.charW)
	w := int(float32(utf8.RuneCountInString(label)+2) * e.charW)
	r := image.Rect(x, y+gtx.Dp(3), x+w, y+e.lineH-gtx.Dp(3))
	paint.FillShape(gtx.Ops, theme.Alpha(theme.Fg, 0x22), clip.UniformRRect(r, gtx.Dp(3)).Op(gtx.Ops))
	theme.At(gtx, x+int(e.charW), y+(e.lineH-e.textH)/2, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Max.X = 1 << 20
		return theme.Label(gtx, e.f.Shaper, e.f.Mono, e.FontSize, theme.Fg3, label)
	})
	e.pills = append(e.pills, pill{r, line})
}

// clickPill opens the fold whose mark is at pt.
func (e *CodeEditor) clickPill(pt image.Point) bool {
	for _, p := range e.pills {
		if pt.In(p.rect) {
			return e.Unfold(p.line)
		}
	}
	return false
}
