package main

import (
	"image"
	"time"

	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/widget"
	"radgin/theme"
)

// The activity bar: the column of icons at the far left of the general
// mode, as in VS Code. Each icon shows its view in the side panel; clicking
// the view already shown hides the panel (and clicking it again brings it
// back). The settings sit at the bottom.

type activityItem struct {
	c     *widget.Clickable
	icon  theme.Icon
	label string
	view  int // sideExplorer, sideDebug, or -1 for a command
	do    func()
	ext   string // sideExtTab: the extension
}

func (u *UI) activityItems() (top, bottom []activityItem) {
	g := &u.gen
	top = []activityItem{
		{&g.bSideTabs[sideExplorer], theme.IconFiles, tr("エクスプローラー"), sideExplorer, nil, ""},
		{&g.bSideTabs[sideSearch], theme.IconSearch, tr("検索（Ctrl+Shift+F）"), sideSearch, nil, ""},
		{&g.bSideTabs[sideGit], theme.IconGit, tr("ソース管理"), sideGit, nil, ""},
		{&g.bSideTabs[sideDebug], theme.IconRunDebug, tr("実行とデバッグ"), sideDebug, nil, ""},
		{&g.bSideTabs[sideOutline], theme.IconOutline, tr("アウトライン"), sideOutline, nil, ""},
	}
	if u.rgx != nil {
		top = append(top, activityItem{&g.bSideTabs[sideExt], theme.IconExtensions, tr("拡張機能（Radgix）"), sideExt, nil, ""})
		top = append(top, u.rgxTabItems()...)
	}
	bottom = []activityItem{
		{&g.bActSettings, theme.IconGear, tr("設定"), -1, u.openSettings, ""},
	}
	return top, bottom
}

// showSide brings a view into the side panel.
func (u *UI) showSide(view int) {
	g := &u.gen
	g.sideView, g.sideExtID, g.sideHidden = view, "", false
	u.stateDirty = true
}

func (u *UI) activityBar(gtx layout.Context) layout.Dimensions {
	g := &u.gen
	w, h := gtx.Dp(48), gtx.Constraints.Max.Y
	size := image.Pt(w, h)
	top, bottom := u.activityItems()
	for _, it := range append(top, bottom...) {
		if !it.c.Clicked(gtx) {
			continue
		}
		if it.view < 0 {
			it.do()
			continue
		}
		if g.sideView == it.view && g.sideExtID == it.ext && !g.sideHidden {
			g.sideHidden = true
		} else {
			g.sideView, g.sideExtID, g.sideHidden = it.view, it.ext, false
		}
		u.stateDirty = true
	}
	theme.Fill(gtx, image.Rectangle{Max: size}, theme.Bg0)
	theme.Fill(gtx, image.Rect(w-1, 0, w, h), theme.Line)

	hovered := 0
	var tipY int
	var tip string
	item := func(i, y int, it activityItem) {
		gtx := gtx
		defer op.Offset(image.Pt(0, y)).Push(gtx.Ops).Pop()
		cs := image.Pt(w, w)
		gtx.Constraints = layout.Exact(cs)
		it.c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			pointer.CursorPointer.Add(gtx.Ops)
			on := it.view >= 0 && it.view == g.sideView && it.ext == g.sideExtID && !g.sideHidden
			col := theme.Fg3
			switch {
			case on:
				col = theme.Fg
				theme.Fill(gtx, image.Rect(0, 0, gtx.Dp(2), w), theme.Amber)
			case it.c.Hovered():
				col = theme.Fg2
			}
			px := gtx.Dp(24)
			theme.At(gtx, (w-px)/2, (w-px)/2, func(gtx layout.Context) layout.Dimensions {
				theme.DrawIcon(gtx, it.icon, px, col)
				return layout.Dimensions{}
			})
			if it.view == sideDebug && u.gdbg.active {
				// debugging: a dot on the icon, as VS Code's badge
				r := gtx.Dp(4)
				cx, cy := w/2+gtx.Dp(9), w/2+gtx.Dp(9)
				theme.FillRound(gtx, image.Rect(cx-r, cy-r, cx+r, cy+r), r, theme.Amber)
			}
			return layout.Dimensions{Size: cs}
		})
		if it.c.Hovered() {
			hovered, tipY, tip = i+1, y, it.label
		}
	}
	// the upper icons scroll when they do not fit above the settings
	areaH := max(h-len(bottom)*w-gtx.Dp(4), 0)
	maxScroll := max(len(top)*w-areaH, 0)
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &g.actScroll, Kinds: pointer.Scroll,
			ScrollY: pointer.ScrollRange{Min: -1 << 20, Max: 1 << 20}})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok {
			g.actScroll += int(e.Scroll.Y)
		}
	}
	g.actScroll = min(max(g.actScroll, 0), maxScroll)
	{
		area := clip.Rect{Max: image.Pt(w, areaH)}.Push(gtx.Ops)
		event.Op(gtx.Ops, &g.actScroll)
		for i, it := range top {
			if y := i*w - g.actScroll; y+w > 0 && y < areaH {
				item(i, y, it)
			}
		}
		area.Pop()
	}
	if maxScroll > 0 { // a thin bar shows that there is more
		barH := max(areaH*areaH/(len(top)*w), gtx.Dp(12))
		y := (areaH - barH) * g.actScroll / maxScroll
		theme.Fill(gtx, image.Rect(w-gtx.Dp(3), y, w-1, y+barH), theme.Line2)
		theme.Fill(gtx, image.Rect(0, areaH, w-1, areaH+1), theme.Line)
	}
	for i, it := range bottom {
		item(len(top)+i, h-(len(bottom)-i)*w-gtx.Dp(4), it)
	}

	// the name of the icon under the pointer, beside it after a moment
	if hovered != g.actHover {
		g.actHover, g.actHoverAt = hovered, gtx.Now
	}
	if hovered != 0 {
		wait := 500 * time.Millisecond
		if gtx.Now.Sub(g.actHoverAt) < wait {
			gtx.Execute(op.InvalidateCmd{At: g.actHoverAt.Add(wait)})
		} else {
			u.activityTip(gtx, w+gtx.Dp(4), tipY+w/2, tip)
		}
	}
	return layout.Dimensions{Size: size}
}

// activityTip draws a label at (x, the middle y), above everything else.
func (u *UI) activityTip(gtx layout.Context, x, midY int, text string) {
	m := op.Record(gtx.Ops)
	gtx.Constraints.Min = image.Point{}
	d := theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg, text)
	})
	padX, padY := gtx.Dp(8), gtx.Dp(5)
	box := image.Rect(x, midY-d.Size.Y/2-padY, x+d.Size.X+2*padX, midY+(d.Size.Y+1)/2+padY)
	theme.FillRound(gtx, box, gtx.Dp(4), theme.RGB(0x252528))
	theme.StrokeRound(gtx, box, gtx.Dp(4), 1, theme.RGB(0x45454c))
	theme.At(gtx, box.Min.X+padX, box.Min.Y+padY, func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg, text)
	})
	op.Defer(gtx.Ops, m.Stop())
}
