package main

import (
	"image"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"

	"radgin/editor"
	"radgin/theme"
)

// ---------------------------------------------------------------- Markdown preview, as VS Code's Ctrl+Shift+V
//
// For a Markdown tab, the editor area splits: the source on the left and
// the rendered page on the right, redrawn as you type.

type mdPreviewUI struct {
	on   bool
	list layout.List
}

func (u *UI) toggleMDPreview() {
	p := &u.mdPrev
	if !p.on && !isMDTab(u.curTab()) {
		u.status(tr("Markdown ファイル (.md) を開いてから使ってください"), msgNormal)
		return
	}
	p.on = !p.on
}

func isMDTab(t *genTab) bool {
	return t != nil && t.ed != nil && t.nb == nil && t.hex == nil && t.data == nil && t.pdf == nil && t.diff == nil &&
		t.ed.Lang == editor.LangMarkdown
}

// mdPreviewArea is the editor area with the preview beside it.
func (u *UI) mdPreviewArea(gtx layout.Context) layout.Dimensions {
	t := u.curTab()
	size := gtx.Constraints.Max
	half := size.X / 2
	func() {
		gtx := gtx
		gtx.Constraints = layout.Exact(image.Pt(half, size.Y))
		u.editorArea(gtx)
	}()
	theme.Fill(gtx, image.Rect(half, 0, half+1, size.Y), theme.Line)
	r := image.Rect(half+1, 0, size.X, size.Y)
	defer op.Offset(r.Min).Push(gtx.Ops).Pop()
	gtx.Constraints = layout.Exact(r.Size())
	defer clip.Rect{Max: r.Size()}.Push(gtx.Ops).Pop()
	theme.Fill(gtx, image.Rectangle{Max: r.Size()}, theme.Bg1)
	src := t.ed.Text()
	l := &u.mdPrev.list
	l.Axis = layout.Vertical
	d := l.Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
		return layout.Inset{Left: 28, Right: 28, Top: 20, Bottom: 40}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if len(src) == 0 {
				return theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg4, tr("（空のファイル）"))
			}
			return u.renderMarkdown(gtx, src)
		})
	})
	scrollIndicator(gtx, l, r.Size())
	return d
}
