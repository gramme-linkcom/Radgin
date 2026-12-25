package main

import (
	"image"
	"image/color"
	"time"

	"gioui.org/gesture"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"

	"radgin/theme"
)

// ---------------------------------------------------------------- the split editor: two tabs side by side (or one above the other)
//
// Ctrl+\, 表示 > エディターを左右/上下に分割 or the palette splits; the
// divider can be dragged, and its place and direction are kept in state.json.
// The current tab stays where it is and the
// tab used before it shows in the other pane. A press in the other pane
// makes its tab the current one (the panes keep their places), and so does
// choosing that tab in the tab bar. A PDF is shown in either pane. Each tab has
// its own editor, so the two panes never share a cursor; one file in both
// panes is not supported (the other pane then shows the previous tab).
//
// The × or the menu on the other pane's name closes the split (gen_tabmenu.go),
// and so does closing the file shown there.

type splitUI struct {
	on       bool
	other    *genTab      // the tab in the pane without the focus
	right    bool         // the other pane is on the right
	tag      int          // presses in the other pane
	drag     gesture.Drag // the divider
	areaSz   image.Point  // the editor area, last frame (for tab drops)
	hintZone int          // the drop hint shown, and since when (it grows in)
	hintAt   time.Time
	prev     *genTab // the tab used before the current one
}

func (u *UI) toggleSplit() {
	s := &u.splitEd
	if s.on {
		u.closeSplit()
		return
	}
	g := &u.gen
	if len(g.tabs) < 2 {
		u.status(tr("分割するには、タブを 2 つ以上開いてください"), msgNormal)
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

// splitArea is the editor area, split when on, with the hint for a tab
// dragged over it.
func (u *UI) splitArea(gtx layout.Context) layout.Dimensions {
	u.splitEd.areaSz = gtx.Constraints.Max
	d := u.splitPanes(gtx)
	u.tabDropHint(gtx)
	return d
}

func (u *UI) splitPanes(gtx layout.Context) layout.Dimensions {
	s := &u.splitEd
	if s.on && u.tabMenu.bUnsplit.Clicked(gtx) {
		u.closeSplit()
	}
	if s.on && (s.other == nil || u.tabIndex(s.other) < 0) {
		u.closeSplit() // its file was closed: the pane goes with it, as in VS Code
	}
	if s.on && s.other == u.curTab() {
		// the current tab was closed and this one took its place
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
		if u.typstTarget() != nil {
			return u.typstArea(gtx)
		}
		return u.editorArea(gtx)
	}
	size := gtx.Constraints.Max
	vert := u.S.SplitVert
	total := size.X
	axis := gesture.Horizontal
	if vert {
		total, axis = size.Y, gesture.Vertical
	}
	// dragging the divider moves it (positions are in this area's space)
	for {
		ev, ok := s.drag.Update(gtx.Metric, gtx.Source, axis)
		if !ok {
			break
		}
		if ev.Kind == pointer.Drag && total > 0 {
			p := ev.Position.X
			if vert {
				p = ev.Position.Y
			}
			u.S.SplitRatio, u.stateDirty = p/float32(total), true
		}
	}
	cut := splitCut(total, u.S.SplitRatio, gtx.Dp(120))
	first, second := image.Rect(0, 0, cut, size.Y), image.Rect(cut+1, 0, size.X, size.Y)
	bar := image.Rect(cut, 0, cut+1, size.Y)
	hit := image.Rect(cut-gtx.Dp(3), 0, cut+gtx.Dp(4), size.Y)
	if vert {
		first, second = image.Rect(0, 0, size.X, cut), image.Rect(0, cut+1, size.X, size.Y)
		bar = image.Rect(0, cut, size.X, cut+1)
		hit = image.Rect(0, cut-gtx.Dp(3), size.X, cut+gtx.Dp(4))
	}
	cur, other := first, second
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
		u.splitHead(gtx, t, image.Pt(sz.X, head))
		func() {
			defer op.Offset(image.Pt(0, head)).Push(gtx.Ops).Pop()
			gtx := gtx
			gtx.Constraints = layout.Exact(image.Pt(sz.X, sz.Y-head))
			if t.ed != nil && t.nb == nil && t.hex == nil && t.data == nil && t.pdf == nil && t.diff == nil {
				t.ed.Wrap = u.cfg.WordWrap
				t.ed.LiveMD = !u.cfg.NoLiveMarkdown
				t.ed.Layout(gtx)
			} else if t.pdf != nil { // shown (and scrolled, zoomed, dragged) in place
				u.pdfPane(gtx, t.pdf)
			} else {
				theme.At(gtx, gtx.Dp(14), gtx.Dp(14), func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg3, tr("押すとこちらで開きます"))
				})
			}
		}()
		// dim the pane without the focus a little; registered last so a
		// press reaches it as well as the editor below
		theme.Fill(gtx, image.Rectangle{Max: sz}, color.NRGBA{A: 0x30})
		// let the pointer through, so the pane below still gets it (a PDF
		// there scrolls under the wheel and knows the pointer is over it)
		// (below the name, which has its own menu)
		body := clip.Rect(image.Rect(0, head, sz.X, sz.Y)).Push(gtx.Ops)
		pass := pointer.PassOp{}.Push(gtx.Ops)
		event.Op(gtx.Ops, &s.tag)
		pass.Pop()
		body.Pop()
		u.splitCloseButton(gtx, image.Pt(sz.X, head))
		u.layoutTabMenu(gtx, false, sz.X)
		return layout.Dimensions{Size: sz}
	})
	c := theme.Line
	if s.drag.Dragging() {
		c = theme.Amber
	}
	theme.Fill(gtx, bar, c)
	// the grip is a little wider than the line, on top of both panes
	st := clip.Rect(hit).Push(gtx.Ops)
	s.drag.Add(gtx.Ops)
	if vert {
		pointer.CursorRowResize.Add(gtx.Ops)
	} else {
		pointer.CursorColResize.Add(gtx.Ops)
	}
	st.Pop()
	return layout.Dimensions{Size: size}
}

// splitCut is where the divider goes in total pixels: ratio of the way
// (the middle when unset), leaving each pane at least least pixels.
func splitCut(total int, ratio float32, least int) int {
	if ratio <= 0 || ratio >= 1 {
		ratio = 0.5
	}
	cut := int(float32(total)*ratio + 0.5)
	if total < 2*least {
		return total / 2
	}
	return max(least, min(cut, total-least))
}

// splitAs turns the split on in the given direction, or off when it is
// already shown that way.
func (u *UI) splitAs(vert bool) {
	if u.splitEd.on && u.S.SplitVert == vert {
		u.toggleSplit()
		return
	}
	u.S.SplitVert, u.stateDirty = vert, true
	if !u.splitEd.on {
		u.toggleSplit()
	}
}
