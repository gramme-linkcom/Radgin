package main

import (
	"image"
	"slices"

	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/widget"

	"radgin/theme"
)

// ---------------------------------------------------------------- the menu of a tab
//
// A click on the name above the other pane of a split (either button), or a
// right click on a tab in the row, opens a menu that closes the split or the
// file. The name also has a × that closes the split at once.

type tabMenu struct {
	t     *genTab // the tab it is for; nil when closed
	strip bool    // opened in the tab row, not above the other pane
	at    image.Point
	away  int

	head                                   int // tag of the name above the other pane
	bUnsplit                               widget.Clickable
	mUnsplit, mSplitLR, mSplitTB, mCloseIt widget.Clickable
}

// closeSplit shows one editor again. Both files stay open as tabs.
func (u *UI) closeSplit() {
	u.splitEd.on, u.splitEd.other = false, nil
	u.tabMenu.t = nil
}

// splitWith splits the editor with t in the other pane (or, when t is the
// current tab, with the one used before it).
func (u *UI) splitWith(t *genTab, vert bool) {
	if t != u.curTab() {
		u.splitEd.prev = t
	}
	u.S.SplitVert, u.stateDirty = vert, true
	u.toggleSplit()
}

// splitHead is the name above the other pane, sz large.
func (u *UI) splitHead(gtx layout.Context, t *genTab, sz image.Point) {
	m := &u.tabMenu
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &m.head, Kinds: pointer.Press | pointer.Enter | pointer.Leave})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok && e.Kind == pointer.Press {
			m.t, m.strip, m.at = t, false, image.Pt(int(e.Position.X), sz.Y)
			gtx.Execute(op.InvalidateCmd{})
		}
	}
	theme.Fill(gtx, image.Rectangle{Max: sz}, theme.Bg2)
	theme.At(gtx, gtx.Dp(10), gtx.Dp(4), func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg3, t.name()+"  ▾")
	})
	// the × is beside the area of the name, not on it: its press is its own
	area := clip.Rect(image.Rect(0, 0, sz.X-sz.Y, sz.Y)).Push(gtx.Ops)
	event.Op(gtx.Ops, &m.head)
	pointer.CursorPointer.Add(gtx.Ops)
	area.Pop()
}

// splitCloseButton is the × at the right end of the name, on top of the
// pane's shade.
func (u *UI) splitCloseButton(gtx layout.Context, sz image.Point) {
	b := &u.tabMenu.bUnsplit
	theme.At(gtx, sz.X-sz.Y, 0, func(gtx layout.Context) layout.Dimensions {
		cs := image.Pt(sz.Y, sz.Y)
		gtx.Constraints = layout.Exact(cs)
		return b.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			col := theme.Fg3
			if b.Hovered() {
				col = theme.Fg
				theme.FillRound(gtx, image.Rectangle{Max: cs}.Inset(gtx.Dp(2)), gtx.Dp(4), theme.RGB(0x3a3a40))
			}
			pointer.CursorPointer.Add(gtx.Ops)
			off := (sz.Y - gtx.Dp(14)) / 2
			theme.At(gtx, off, off, func(gtx layout.Context) layout.Dimensions {
				theme.DrawIcon(gtx, theme.IconX, gtx.Dp(14), col)
				return layout.Dimensions{}
			})
			return layout.Dimensions{Size: cs}
		})
	})
}

// layoutTabMenu draws the menu when it was opened in this place (the tab row
// or the other pane), width wide.
func (u *UI) layoutTabMenu(gtx layout.Context, strip bool, width int) {
	m := &u.tabMenu
	if m.t == nil || m.strip != strip {
		return
	}
	open := slices.Index(u.gen.tabs, m.t) >= 0
	closeOnAway(gtx, &m.away, &open)
	if !open {
		m.t = nil
		return
	}
	t := m.t
	item := func(c *widget.Clickable, text, kbd string, f func()) menuItem {
		return menuItem{c: c, text: text, kbd: kbd, do: func(layout.Context) { m.t = nil; f() }}
	}
	var items []menuItem
	if u.splitEd.on {
		items = append(items, item(&m.mUnsplit, tr("分割を閉じる"), "Ctrl+\\", u.closeSplit))
	} else if len(u.gen.tabs) >= 2 {
		items = append(items,
			item(&m.mSplitLR, tr("エディターを左右に分割"), "", func() { u.splitWith(t, false) }),
			item(&m.mSplitTB, tr("エディターを上下に分割"), "", func() { u.splitWith(t, true) }))
	}
	closeIt := item(&m.mCloseIt, tr("ファイルを閉じる"), "", func() { u.closeTab(slices.Index(u.gen.tabs, t)) })
	closeIt.sep = len(items) > 0
	items = append(items, closeIt)
	w := gtx.Dp(260)
	off := op.Offset(image.Pt(max(min(m.at.X, width-w), 0), m.at.Y)).Push(gtx.Ops)
	u.dropdown(gtx, layout.Dimensions{}, &m.away, w, items)
	off.Pop()
}
