package main

import (
	"fmt"
	"image"
	"image/color"

	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/unit"

	"radgin/theme"
)

// ---------------------------------------------------------------- status bar

func (u *UI) statusBar(gtx layout.Context) layout.Dimensions {
	h := gtx.Dp(24)
	gtx.Constraints.Min.Y, gtx.Constraints.Max.Y = h, h
	lbl := func(s string, mono bool, col color.NRGBA) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			f, sz := u.f.UI, unit.Sp(11.5)
			if mono {
				f, sz = u.f.Mono, 11
			}
			w := func(gtx layout.Context) layout.Dimensions { return theme.Label(gtx, u.f.Shaper, f, sz, col, s) }
			d := theme.Measure(gtx, w)
			theme.At(gtx, 0, (h-d.Size.Y)/2, w)
			return layout.Dimensions{Size: image.Pt(d.Size.X, h)}
		}
	}
	mode, modeBg, modeFg := tr("競プロ"), theme.Bg0, theme.Fg2
	if u.mode == modeGen {
		mode = tr("汎用")
	}
	if u.dbg.active && u.mode == modeCP {
		mode, modeBg, modeFg = tr("デバッグ"), theme.Amber, theme.Ink
	}
	msgC := theme.Fg3
	switch u.msgKind {
	case msgBad:
		msgC = theme.WA
	case msgGood:
		msgC = theme.AC
	}
	msg := u.msg
	ed := u.cur()
	if dm, isErr := ed.DiagAtCaret(); dm != "" {
		msg, msgC = dm, theme.WA
		if !isErr {
			msg, msgC = dm, theme.TLE
		}
	}
	file := tr("無題")
	if u.S.Path != "" {
		file = u.S.Path
	}
	if u.S.Dirty {
		file = "● " + file
	}
	right := fmt.Sprintf("TL %d ms", u.cfg.TimeLimitMs)
	if u.mode == modeGen {
		file, right = "", ""
		if t := u.curTab(); t != nil {
			file = t.path
			if file == "" {
				file = t.name()
			}
			if t.dirty() {
				file = "● " + file
			}
			eol := "LF"
			if t.crlf {
				eol = "CRLF"
			}
			right = t.ed.Language().Name + "   " + encName(t) + "   " + eol
			if s := u.lspState(t); s != "" {
				right = t.ed.Language().Name + "   " + s + "   " + encName(t) + "   " + eol
			}
		}
	}
	ln, col := ed.CaretPos()
	pos := fmt.Sprintf("Ln %d, Col %d", ln, col)
	if u.mode == modeGen && u.curTab() == nil {
		pos = ""
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			f := u.f.UI
			if u.dbg.active {
				f = u.f.UIBold
			}
			d := theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions { return theme.Label(gtx, u.f.Shaper, f, 11.5, modeFg, mode) })
			w := d.Size.X + gtx.Dp(20)
			theme.Fill(gtx, image.Rect(0, 0, w, h), modeBg)
			if !u.dbg.active {
				theme.Fill(gtx, image.Rect(w-1, 0, w, h), theme.Line)
			}
			theme.At(gtx, gtx.Dp(10), (h-d.Size.Y)/2, func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, f, 11.5, modeFg, mode)
			})
			return layout.Dimensions{Size: image.Pt(w, h)}
		}),
		hspace(12),
		layout.Rigid(lbl(file, true, theme.Fg2)),
		hspace(16),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			d := lbl(msg, false, msgC)(gtx)
			d.Size.X = gtx.Constraints.Max.X
			return d
		}),
		hspace(12),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			s := u.rgxStatusText()
			if s == "" {
				return layout.Dimensions{}
			}
			d := lbl(s, false, theme.Amber)(gtx)
			d.Size.X += gtx.Dp(16)
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			er, wa := u.problemCounts()
			if u.bProblems.Clicked(gtx) {
				u.showProblems()
			}
			c := theme.Fg3
			switch {
			case er > 0:
				c = theme.WA
			case wa > 0:
				c = theme.TLE
			}
			d := u.bProblems.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(gtx.Ops)
				return lbl(fmt.Sprintf(tr("エラー %d  警告 %d"), er, wa), true, c)(gtx)
			})
			d.Size.X += gtx.Dp(16)
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			s, full := u.gpuText()
			if s == "" {
				return layout.Dimensions{}
			}
			c := theme.Fg3
			if full {
				c = theme.Amber
			}
			if u.bGPU.Clicked(gtx) {
				u.gpuOpen.Store(!u.gpuOpen.Load())
			}
			d := u.bGPU.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(gtx.Ops)
				return lbl(s+" ▴", true, c)(gtx)
			})
			d.Size.X += gtx.Dp(16)
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if u.cfg.FontSize == defaultFontSize {
				return layout.Dimensions{}
			}
			return lbl(fmt.Sprintf(tr("ズーム %d%%   "), zoomPercent(u.cfg.FontSize)), true, theme.Fg3)(gtx)
		}),
		layout.Rigid(lbl(right, true, theme.Fg3)),
		hspace(16),
		layout.Rigid(lbl(pos, true, theme.Fg3)),
		hspace(10),
		layout.Rigid(u.livePreviewButton),
	)
}

// livePreviewButton is at the bottom right for a Typst or Markdown tab: it
// turns the preview beside the editor on and off, and is lit while it is on.
func (u *UI) livePreviewButton(gtx layout.Context) layout.Dimensions {
	if u.mode != modeGen {
		return layout.Dimensions{}
	}
	t := u.curTab()
	var on bool
	var toggle func()
	switch {
	case isTypstTab(t):
		on, toggle = t.typ != nil && t.typ.on, u.toggleTypstPreview
	case isMDTab(t):
		on, toggle = u.mdPrev.on, u.toggleMDPreview
	default:
		return layout.Dimensions{}
	}
	if u.bLivePrev.Clicked(gtx) {
		toggle()
	}
	h := gtx.Dp(24)
	gtx.Constraints.Min.Y, gtx.Constraints.Max.Y = h, h
	return u.bLivePrev.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		fg := theme.Fg2
		label := tr("ライブ プレビュー")
		w := func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 11.5, fg, label)
		}
		d := theme.Measure(gtx, w)
		width := d.Size.X + gtx.Dp(24)
		bg := theme.Bg0
		switch {
		case on:
			bg, fg = theme.Amber, theme.Ink
		case u.bLivePrev.Hovered():
			bg = theme.Bg3
		}
		theme.Fill(gtx, image.Rect(0, 0, width, h), bg)
		theme.At(gtx, gtx.Dp(12), (h-d.Size.Y)/2, w)
		return layout.Dimensions{Size: image.Pt(width, h)}
	})
}
