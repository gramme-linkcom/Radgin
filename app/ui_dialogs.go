package main

import (
	"image"
	"image/color"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"radgin/theme"
)

// ---------------------------------------------------------------- dialogs

func (u *UI) modal(gtx layout.Context, width unit.Dp, content layout.Widget) {
	size := gtx.Constraints.Max
	u.block.layout(gtx, image.Rectangle{Max: size})
	theme.Fill(gtx, image.Rectangle{Max: size}, color.NRGBA{R: 8, G: 8, B: 10, A: 0xa0})
	if !u.zen { // the title bar under the dimming still moves the window
		dragArea(gtx, image.Pt(size.X, gtx.Dp(40)))
	}
	w := min(gtx.Dp(width), size.X-gtx.Dp(60))
	g := gtx
	g.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, size.Y-gtx.Dp(80))}
	m := op.Record(gtx.Ops)
	d := content(g)
	call := m.Stop()
	x, y := (size.X-w)/2, max(gtx.Dp(40), (size.Y-d.Size.Y)/2)
	st := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
	r := image.Rect(0, 0, w, d.Size.Y)
	theme.FillRound(gtx, r.Add(image.Pt(0, gtx.Dp(10))).Inset(-gtx.Dp(4)), gtx.Dp(12), color.NRGBA{A: 0x50})
	theme.FillRound(gtx, r, gtx.Dp(8), theme.Bg2)
	theme.StrokeRound(gtx, r, gtx.Dp(8), 1, theme.Line2)
	call.Add(gtx.Ops)
	st.Pop()
}

func (u *UI) confirmDialog(gtx layout.Context) {
	c := u.confirm
	if c.bNo.Clicked(gtx) {
		u.confirm = nil
		return
	}
	submit := false
	if c.input != nil {
		_, submit = editorChanged(gtx, c.input)
		if !c.focused {
			c.focused = true
			gtx.Execute(key.FocusCmd{Tag: c.input})
		}
	}
	if c.bYes.Clicked(gtx) || submit {
		u.confirm = nil
		c.yes()
		return
	}
	if c.alt != nil && c.bAlt.Clicked(gtx) {
		u.confirm = nil
		c.alt()
		return
	}
	yesText := c.yesText
	if yesText == "" {
		yesText = "OK"
	}
	u.modal(gtx, 400, func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(20).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, 13, theme.Fg, c.msg)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if c.input == nil {
						return layout.Dimensions{}
					}
					return layout.Inset{Top: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return u.field(gtx, c.input, fieldOpt{size: 13, padY: 6})
					})
				}),
				vspace(20),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Spacing: layout.SpaceStart}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return u.button(gtx, &c.bNo, btnOpt{text: tr("キャンセル")})
						}),
						hspace(6),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if c.alt == nil {
								return layout.Dimensions{}
							}
							d := u.button(gtx, &c.bAlt, btnOpt{text: c.altText, minW: 72})
							d.Size.X += gtx.Dp(6)
							return d
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return u.button(gtx, &c.bYes, btnOpt{kind: bkSolid, text: yesText, minW: 72})
						}),
					)
				}),
			)
		})
	})
}
