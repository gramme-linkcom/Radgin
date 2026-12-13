package main

import (
	"image"

	"gioui.org/layout"

	"radgin/theme"
)

// ---------------------------------------------------------------- toolbar

func (u *UI) sep(gtx layout.Context) layout.Dimensions {
	h := gtx.Dp(18)
	theme.Fill(gtx, image.Rect(gtx.Dp(6), 0, gtx.Dp(6)+1, h), theme.Line2)
	return layout.Dimensions{Size: image.Pt(gtx.Dp(13), h)}
}

func (u *UI) fetchBox(gtx layout.Context) layout.Dimensions {
	if _, sub := editorChanged(gtx, &u.fetchEd); sub {
		u.fetch()
	}
	w := min(gtx.Dp(300), gtx.Constraints.Max.X)
	h := gtx.Dp(28)
	gtx.Constraints = layout.Exact(image.Pt(w, h))
	bd := theme.Line2
	if gtx.Focused(&u.fetchEd) {
		bd = theme.RGB(0x5a5850)
	}
	r := image.Rect(0, 0, w, h)
	theme.FillRound(gtx, r, gtx.Dp(4), theme.Bg1)
	layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d := theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions { return u.caption(gtx, tr("問題"), theme.Fg3) })
			theme.At(gtx, gtx.Dp(9), (h-d.Size.Y)/2, func(gtx layout.Context) layout.Dimensions { return u.caption(gtx, tr("問題"), theme.Fg3) })
			x := d.Size.X + gtx.Dp(18)
			theme.Fill(gtx, image.Rect(x-1, 0, x, h), theme.Line)
			return layout.Dimensions{Size: image.Pt(x, h)}
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = 0
			return layout.Inset{Left: 0, Right: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return u.field(gtx, &u.fetchEd, fieldOpt{hint: "abc300a / URL", mono: true, flat: true, size: 12, padY: 6})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if u.S.Problem == nil || contestOf(u.S.Problem.URL) == "" {
				return layout.Dimensions{}
			}
			theme.Fill(gtx, image.Rect(0, 0, 1, h), theme.Line)
			return u.button(gtx, &u.bList, btnOpt{kind: bkIcon, icon: theme.IconChevron, iconPx: 13, h: 28, off: u.busy})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			theme.Fill(gtx, image.Rect(0, 0, 1, h), theme.Line)
			return u.button(gtx, &u.bFetch, btnOpt{text: tr("取得"), off: u.busy})
		}),
	)
	theme.StrokeRound(gtx, r, gtx.Dp(4), 1, bd)
	u.taskPicker(gtx, w, h)
	return layout.Dimensions{Size: r.Max}
}

func (u *UI) problemLink(gtx layout.Context) layout.Dimensions {
	if u.S.Problem == nil {
		return layout.Dimensions{}
	}
	gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(300))
	return u.button(gtx, &u.bProblem, btnOpt{text: u.S.Problem.Title, icon: theme.IconExt, iconPx: 13, textSz: 12})
}
