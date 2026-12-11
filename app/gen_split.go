package main

import (
	"image"
	"image/color"

	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"

	"radgin/theme"
)

// ---------------------------------------------------------------- the split editor: two tabs side by side
//
// Ctrl+\ (or the palette) splits: the current tab stays where it is and the
// tab used before it shows in the other pane. A press in the other pane
// makes its tab the current one (the panes keep their places). Each tab has
// its own editor, so the two panes never share a cursor; one file in both
// panes is not supported (the other pane then shows the previous tab).

type splitUI struct {
	on    bool
	other *genTab // the tab in the pane without the focus
	right bool    // the other pane is on the right
	tag   int     // presses in the other pane
	prev  *genTab // the tab used before the current one
}

func (u *UI) toggleSplit() {
	s := &u.splitEd
	if s.on {
		s.on, s.other = false, nil
		return
	}
	g := &u.gen
	if len(g.tabs) < 2 {
		u.status("分割するには、タブを 2 つ以上開いてください", msgNormal)
		return
	}
	s.other = g.tabs[(g.cur+len(g.tabs)-1)%len(g.tabs)]
	if u.splitEd.prev != nil && u.splitEd.prev != u.curTab() && u.tabIndex(u.splitEd.prev) >= 0 {
		s.other = u.splitEd.prev
	}
	s.on, s.right = true, true
}

func (u *UI) tabIndex(t *genTab) int {
	for i, x := range u.gen.tabs {
		if x == t {
			return i
		}
	}
	return -1
}

// splitArea is the editor area, split when on.
func (u *UI) splitArea(gtx layout.Context) layout.Dimensions {
	s := &u.splitEd
	if s.on && (s.other == nil || u.tabIndex(s.other) < 0 || s.other == u.curTab()) {
		// the other tab was closed, or became the current one elsewhere
		s.other = nil
		if g := &u.gen; len(g.tabs) >= 2 {
			s.other = g.tabs[(g.cur+1)%len(g.tabs)]
		}
		s.on = s.other != nil
	}
	if !s.on {
		if u.mdPrev.on && isMDTab(u.curTab()) {
			return u.mdPreviewArea(gtx)
		}
		return u.editorArea(gtx)
	}
	size := gtx.Constraints.Max
	half := size.X / 2
	cur, other := image.Rect(0, 0, half, size.Y), image.Rect(half+1, 0, size.X, size.Y)
	if !s.right {
		cur, other = other, cur
	}
	// a press in the other pane swaps the focus (checked before drawing)
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &s.tag, Kinds: pointer.Press})
		if !ok {
			break
		}
		if _, ok := ev.(pointer.Event); ok {
			t := s.other
			s.other = u.curTab()
			s.right = !s.right
			u.selectTab(u.tabIndex(t))
			cur, other = other, cur
		}
	}
	pane := func(r image.Rectangle, w layout.Widget) {
		defer op.Offset(r.Min).Push(gtx.Ops).Pop()
		gtx := gtx
		gtx.Constraints = layout.Exact(r.Size())
		w(gtx)
	}
	pane(cur, u.editorArea)
	pane(other, func(gtx layout.Context) layout.Dimensions {
		sz := gtx.Constraints.Max
		defer clip.Rect{Max: sz}.Push(gtx.Ops).Pop()
		t := s.other
		head := gtx.Dp(24)
		theme.Fill(gtx, image.Rect(0, 0, sz.X, head), theme.Bg2)
		theme.At(gtx, gtx.Dp(10), gtx.Dp(4), func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg3, t.name())
		})
		func() {
			defer op.Offset(image.Pt(0, head)).Push(gtx.Ops).Pop()
			gtx := gtx
			gtx.Constraints = layout.Exact(image.Pt(sz.X, sz.Y-head))
			if t.ed != nil && t.nb == nil && t.hex == nil && t.data == nil && t.pdf == nil && t.diff == nil {
				t.ed.Wrap = u.cfg.WordWrap
				t.ed.LiveMD = !u.cfg.NoLiveMarkdown
				t.ed.Layout(gtx)
			} else {
				theme.At(gtx, gtx.Dp(14), gtx.Dp(14), func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg3, "押すとこちらで開きます")
				})
			}
		}()
		// dim the pane without the focus a little; registered last so a
		// press reaches it as well as the editor below
		theme.Fill(gtx, image.Rectangle{Max: sz}, color.NRGBA{A: 0x30})
		event.Op(gtx.Ops, &s.tag)
		return layout.Dimensions{Size: sz}
	})
	x := half
	theme.Fill(gtx, image.Rect(x, 0, x+1, size.Y), theme.Line)
	return layout.Dimensions{Size: size}
}
