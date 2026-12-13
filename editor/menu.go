package editor

import (
	"image"
	"image/color"
	"radgin/i18n"

	"gioui.org/f32"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/widget"
	"radgin/theme"
)

// ---------------------------------------------------------------- right-click menu
//
// The editor's own context menu, with what an editor needs from VS Code's:
// clipboard, selection, comment, duplicate, undo.

type editMenu struct {
	open bool
	at   image.Point
	away int
	btns [9]widget.Clickable
}

type MenuItem struct {
	Text, Kbd string
	sep       bool
	Enabled   bool
	Do        func(gtx layout.Context)
}

func (e *CodeEditor) openMenu(gtx layout.Context, p f32.Point) {
	gtx.Execute(key.FocusCmd{Tag: e})
	e.closeComp()
	// a right click outside the selection moves the caret there, as VS Code does
	off := e.offsetAt(image.Pt(int(p.X), int(p.Y)))
	if a, b := e.Selection(); off < a || off > b || a == b {
		e.moveTo(off, false)
	}
	e.menu = editMenu{open: true, at: image.Pt(int(p.X), int(p.Y))}
}

func (e *CodeEditor) MenuItems() []MenuItem {
	sel := e.hasSel()
	items := []MenuItem{
		{Text: i18n.T("切り取り"), Kbd: "Ctrl+X", Enabled: sel, Do: func(gtx layout.Context) { e.copySel(gtx, true) }},
		{Text: i18n.T("コピー"), Kbd: "Ctrl+C", Enabled: sel, Do: func(gtx layout.Context) { e.copySel(gtx, false) }},
		{Text: i18n.T("貼り付け"), Kbd: "Ctrl+V", Enabled: true, Do: func(gtx layout.Context) { gtx.Execute(clipboard.ReadCmd{Tag: e}) }},
		{Text: i18n.T("すべて選択"), Kbd: "Ctrl+A", sep: true, Enabled: true, Do: func(layout.Context) { e.anchor, e.caret = 0, e.Buf.Len() }},
		{Text: i18n.T("行コメントの切り替え"), Kbd: "Ctrl+/", sep: true, Enabled: true, Do: func(layout.Context) { e.toggleComment() }},
		{Text: i18n.T("行を複製"), Kbd: "Ctrl+D", Enabled: true, Do: func(layout.Context) { e.duplicateLine() }},
		{Text: i18n.T("元に戻す"), Kbd: "Ctrl+Z", sep: true, Enabled: len(e.undo) > 0, Do: func(layout.Context) { e.restore(&e.undo, &e.redo) }},
		{Text: i18n.T("やり直し"), Kbd: "Ctrl+Y", Enabled: len(e.redo) > 0, Do: func(layout.Context) { e.restore(&e.redo, &e.undo) }},
	}
	if e.Definition != nil {
		items[0].sep = true
		items = append([]MenuItem{{Text: i18n.T("定義へ移動"), Kbd: "F12", Enabled: true, Do: func(layout.Context) { e.goDefinition() }}}, items...)
	}
	return items
}

func (e *CodeEditor) layoutMenu(gtx layout.Context, size image.Point) {
	m := &e.menu
	if !m.open {
		return
	}
	items := e.MenuItems()
	for i, it := range items {
		if m.btns[i].Clicked(gtx) {
			m.open = false
			if it.Enabled {
				it.Do(gtx)
				e.scrollCaret = true
			}
			gtx.Execute(op.InvalidateCmd{})
			return
		}
	}
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &m.away, Kinds: pointer.Press})
		if !ok {
			break
		}
		if _, ok := ev.(pointer.Event); ok {
			m.open = false
			return
		}
	}
	for {
		ev, ok := gtx.Event(key.Filter{Focus: e, Name: key.NameEscape})
		if !ok {
			break
		}
		if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
			m.open = false
			return
		}
	}
	rowH, pad, sepH := gtx.Dp(28), gtx.Dp(4), gtx.Dp(9)
	w := gtx.Dp(240)
	h := pad * 2
	for _, it := range items {
		h += rowH
		if it.sep {
			h += sepH
		}
	}
	x := min(m.at.X, max(0, size.X-w))
	y := m.at.Y
	if y+h > size.Y {
		y = max(0, y-h)
	}
	rec := op.Record(gtx.Ops)
	big := clip.Rect(image.Rect(-1<<14, -1<<14, 1<<14, 1<<14)).Push(gtx.Ops)
	event.Op(gtx.Ops, &m.away)
	big.Pop()
	off := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
	r := image.Rect(0, 0, w, h)
	theme.FillRound(gtx, r.Add(image.Pt(0, gtx.Dp(3))), gtx.Dp(6), color.NRGBA{A: 0x60})
	theme.FillRound(gtx, r, gtx.Dp(5), theme.Bg3)
	theme.StrokeRound(gtx, r, gtx.Dp(5), 1, theme.Line2)
	yy := pad
	for i, it := range items {
		if it.sep {
			theme.Fill(gtx, image.Rect(pad+gtx.Dp(6), yy+sepH/2, w-pad-gtx.Dp(6), yy+sepH/2+1), theme.Line2)
			yy += sepH
		}
		b := &m.btns[i]
		theme.At(gtx, pad, yy, func(gtx layout.Context) layout.Dimensions {
			sz := image.Pt(w-2*pad, rowH)
			gtx.Constraints = layout.Exact(sz)
			return b.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				col := theme.Fg
				if !it.Enabled {
					col = theme.Fg4
				} else if b.Hovered() {
					theme.FillRound(gtx, image.Rectangle{Max: sz}, gtx.Dp(4), theme.RGB(0x2e2d29))
				}
				pointer.CursorPointer.Add(gtx.Ops)
				tw := func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, e.f.Shaper, e.f.UI, 13, col, it.Text)
				}
				th := theme.Measure(gtx, tw).Size.Y
				theme.At(gtx, gtx.Dp(14), (rowH-th)/2, tw)
				kw := func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, e.f.Shaper, e.f.Mono, 11, theme.Fg4, it.Kbd)
				}
				kd := theme.Measure(gtx, kw)
				theme.At(gtx, sz.X-kd.Size.X-gtx.Dp(10), (rowH-kd.Size.Y)/2, kw)
				return layout.Dimensions{Size: sz}
			})
		})
		yy += rowH
	}
	off.Pop()
	op.Defer(gtx.Ops, rec.Stop())
}
