package main

import (
	"image"
	"image/color"
	"slices"
	"time"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"radgin/theme"
)

// ---------------------------------------------------------------- the tab strip
//
// The tabs sit in a row that scrolls sideways (with the wheel too) and brings
// a newly current tab into view. Dragging a tab works as in Explorer: a copy
// of it sticks to the pointer where it was grabbed, while a lit gap in the
// row shows where it will land. It moves there on release; Esc leaves it
// where it was. Near the ends of a long row the row scrolls by itself.

type tabDrag struct {
	t      *genTab   // the pressed tab
	grab   f32.Point // where in the tab it was pressed
	at     f32.Point // the pointer, in the strip
	moved  bool      // past the threshold: a drag, not a click
	slot   int       // where it lands, counted among the other tabs
	last   time.Time // the last frame, for scrolling at the ends
	rest   float32   // scrolling not yet applied (less than a pixel)
	before *genTab   // the tab shown before the drag (the other pane when split by a drop)
}

func (d *tabDrag) active(t *genTab) bool { return d.t == t && d.moved }

// tab sizes, as VS Code spaces them: padding, icon, gap, name, gap, close, padding
func tabPad(gtx layout.Context) (nameX, closeW, padR int) {
	return gtx.Dp(10) + gtx.Dp(17) + gtx.Dp(6), gtx.Dp(22), gtx.Dp(6)
}

func (u *UI) tabStrip(gtx layout.Context) layout.Dimensions {
	g := &u.gen
	h := gtx.Dp(34)
	sz := image.Pt(gtx.Constraints.Max.X, h)
	g.tabStripH = h + 1 // and the line below it: the editor area starts there
	for i, t := range g.tabs {
		if t.bClose.Clicked(gtx) {
			u.closeTab(i)
			return layout.Dimensions{Size: sz}
		}
		if t.btn.Clicked(gtx) {
			u.selectTab(i)
		}
	}
	theme.Fill(gtx, image.Rectangle{Max: sz}, theme.Bg1)
	defer clip.Rect{Max: sz}.Push(gtx.Ops).Pop()
	nameX, closeW, padR := tabPad(gtx)
	total := 0
	for _, t := range g.tabs {
		t.tabW = nameX + u.tabName(gtx, t, theme.Fg).Size.X + gtx.Dp(8) + closeW + padR
		total += t.tabW
	}
	u.tabStripInput(gtx, sz.X, total)
	u.tabEdgeScroll(gtx, sz.X, total)
	order := u.tabOrder()
	x := 0
	for _, t := range order {
		t.tabX = x
		x += t.tabW
	}
	if cur := u.curTab(); cur != g.tabShown && cur != nil && !g.tabDrag.moved {
		g.tabShown = cur // just became current: into view
		g.tabScroll = min(max(g.tabScroll, cur.tabX+cur.tabW-sz.X), cur.tabX)
	}
	g.tabScroll = min(max(g.tabScroll, 0), max(total-sz.X, 0))
	for _, t := range order {
		x := t.tabX - g.tabScroll
		if x >= sz.X || x+t.tabW <= 0 {
			continue
		}
		off := op.Offset(image.Pt(x, 0)).Push(gtx.Ops)
		if g.tabDrag.active(t) {
			u.tabSlot(gtx, t, h)
		} else {
			u.drawTab(gtx, t, t == u.curTab(), h)
		}
		off.Pop()
	}
	u.tabGhost(gtx, h)
	u.layoutTabMenu(gtx, true, sz.X)
	return layout.Dimensions{Size: sz}
}

// tabName measures the tab's name as drawn in the colour col.
func (u *UI) tabName(gtx layout.Context, t *genTab, col color.NRGBA) layout.Dimensions {
	return theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, col, t.name())
	})
}

// tabFace is the tab's icon and name, h high.
func (u *UI) tabFace(gtx layout.Context, t *genTab, col color.NRGBA, h int) {
	nameX, _, _ := tabPad(gtx)
	u.drawFileIcon(gtx, gtx.Dp(10), h, t.name(), t.ed.Language())
	d := u.tabName(gtx, t, col)
	theme.At(gtx, nameX, (h-d.Size.Y)/2, func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, col, t.name())
	})
}

func (u *UI) drawTab(gtx layout.Context, t *genTab, active bool, h int) {
	w := t.tabW
	sz := image.Pt(w, h)
	gtx.Constraints = layout.Exact(sz)
	t.btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		bg := theme.Bg1
		if active {
			bg = theme.Bg0
		} else if t.btn.Hovered() {
			bg = theme.RGB(0x26262a)
		}
		theme.Fill(gtx, image.Rectangle{Max: sz}, bg)
		if active {
			theme.Fill(gtx, image.Rect(0, 0, w, gtx.Dp(2)), theme.Amber)
		}
		theme.Fill(gtx, image.Rect(w-1, 0, w, h), theme.Line)
		pointer.CursorPointer.Add(gtx.Ops)
		col := theme.Fg3
		if active {
			col = theme.Fg
		}
		u.tabFace(gtx, t, col, h)
		return layout.Dimensions{Size: sz}
	})
	_, closeW, padR := tabPad(gtx)
	theme.At(gtx, w-closeW-padR, (h-closeW)/2, func(gtx layout.Context) layout.Dimensions {
		cs := image.Pt(closeW, closeW)
		gtx.Constraints = layout.Exact(cs)
		return t.bClose.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if t.bClose.Hovered() {
				theme.FillRound(gtx, image.Rectangle{Max: cs}, gtx.Dp(4), theme.RGB(0x3a3a40))
			}
			pointer.CursorPointer.Add(gtx.Ops)
			if t.dirty() && !t.bClose.Hovered() {
				r := gtx.Dp(4)
				c := closeW / 2
				theme.FillRound(gtx, image.Rect(c-r, c-r, c+r, c+r), r, theme.Fg2)
			} else if active || t.btn.Hovered() || t.bClose.Hovered() {
				off := (closeW - gtx.Dp(14)) / 2
				theme.At(gtx, off, off, func(gtx layout.Context) layout.Dimensions {
					theme.DrawIcon(gtx, theme.IconX, gtx.Dp(14), theme.Fg3)
					return layout.Dimensions{}
				})
			}
			return layout.Dimensions{Size: cs}
		})
	})
}

// tabSlot is the gap where the dragged tab will land: lit and outlined, with
// a faint copy of the tab in it.
func (u *UI) tabSlot(gtx layout.Context, t *genTab, h int) {
	w := t.tabW
	theme.Fill(gtx, image.Rect(0, 0, w, h), theme.Bg1)
	theme.Fill(gtx, image.Rect(w-1, 0, w, h), theme.Line)
	r := image.Rect(gtx.Dp(2), gtx.Dp(3), w-gtx.Dp(3), h-gtx.Dp(3))
	tint := theme.Amber
	tint.A = 0x22
	theme.FillRound(gtx, r, gtx.Dp(5), tint)
	theme.StrokeRound(gtx, r, gtx.Dp(5), float32(gtx.Dp(2)), theme.Amber)
	faint := paint.PushOpacity(gtx.Ops, 0.5)
	u.tabFace(gtx, t, theme.Fg, h)
	faint.Pop()
}

// tabGhost is the copy of the dragged tab under the pointer, held where it
// was grabbed. It is drawn last (deferred), over the editor too.
func (u *UI) tabGhost(gtx layout.Context, h int) {
	d := &u.gen.tabDrag
	if d.t == nil || !d.moved {
		return
	}
	m := op.Record(gtx.Ops)
	// the tabs below would show their hand: a grabbing hand everywhere
	// (events still pass through)
	big := clip.Rect(image.Rect(-1<<14, -1<<14, 1<<14, 1<<14)).Push(gtx.Ops)
	pass := pointer.PassOp{}.Push(gtx.Ops)
	pointer.CursorGrabbing.Add(gtx.Ops)
	pass.Pop()
	big.Pop()
	w, rad := d.t.tabW, gtx.Dp(5)
	at := op.Offset(image.Pt(int(d.at.X-d.grab.X), int(d.at.Y-d.grab.Y)+gtx.Dp(4))).Push(gtx.Ops)
	s := gtx.Dp(3) // lifted: a soft shadow below
	theme.FillRound(gtx, image.Rect(-s, s/2, w+s, h+2*s), rad+s, color.NRGBA{A: 0x22})
	theme.FillRound(gtx, image.Rect(-1, s/2, w+1, h+s), rad+1, color.NRGBA{A: 0x40})
	see := paint.PushOpacity(gtx.Ops, 0.88) // the gap shows through a little
	r := image.Rect(0, 0, w, h)
	theme.FillRound(gtx, r, rad, theme.Bg0)
	theme.Fill(gtx, image.Rect(rad, 0, w-rad, gtx.Dp(2)), theme.Amber)
	theme.StrokeRound(gtx, r, rad, 1, theme.Amber)
	u.tabFace(gtx, d.t, theme.Fg, h)
	see.Pop()
	at.Pop()
	op.Defer(gtx.Ops, m.Stop())
}

// tabStripInput reads the pointer over the strip (width wide, its tabs
// total wide): the wheel, and pressing and dragging tabs. The strip's area
// is the caller's; the tabs' own buttons lie inside it.
func (u *UI) tabStripInput(gtx layout.Context, width, total int) {
	g := &u.gen
	d := &g.tabDrag
	most := max(total-width, 0)
	var rng pointer.ScrollRange // the wheel, while there is anywhere to go
	if most > 0 {
		rng = pointer.ScrollRange{Min: -1 << 20, Max: 1 << 20}
	}
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: d, ScrollX: rng, ScrollY: rng,
			Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel | pointer.Scroll})
		if !ok {
			break
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch e.Kind {
		case pointer.Scroll:
			g.tabScroll = min(max(g.tabScroll+int(e.Scroll.X+e.Scroll.Y), 0), most)
		case pointer.Press:
			*d = tabDrag{}
			x := e.Position.X + float32(g.tabScroll)
			if e.Buttons == pointer.ButtonSecondary {
				for _, t := range g.tabs {
					if x >= float32(t.tabX) && x < float32(t.tabX+t.tabW) {
						u.tabMenu.t, u.tabMenu.strip, u.tabMenu.at = t, true, e.Position.Round()
						gtx.Execute(op.InvalidateCmd{})
					}
				}
			}
			if !e.Buttons.Contain(pointer.ButtonPrimary) {
				break
			}
			for _, t := range g.tabs {
				if x >= float32(t.tabX) && x < float32(t.tabX+t.tabW) {
					*d = tabDrag{t: t, grab: f32.Pt(x-float32(t.tabX), e.Position.Y), at: e.Position}
				}
			}
		case pointer.Drag:
			if d.t == nil {
				break
			}
			if !d.moved {
				p := e.Position.Sub(d.at)
				if lim := float32(gtx.Dp(6)); p.X > -lim && p.X < lim && p.Y > -lim && p.Y < lim {
					break
				}
				i := slices.Index(g.tabs, d.t)
				if i < 0 {
					*d = tabDrag{}
					break
				}
				d.before = u.curTab()
				d.moved, d.last = true, gtx.Now
				u.selectTab(i) // the tab being moved is the one shown, as in VS Code
			}
			d.at = e.Position
			d.slot = u.dropSlot()
		case pointer.Release:
			if d.moved {
				if z := u.tabDropZone(); z != zoneNone {
					u.dropTabSplit(z)
				} else {
					u.dropTab()
				}
			}
			*d = tabDrag{}
		case pointer.Cancel:
			*d = tabDrag{}
		}
	}
	event.Op(gtx.Ops, d)
}

// tabEdgeScroll scrolls a long row while a tab is held near one of its ends,
// faster nearer the end.
func (u *UI) tabEdgeScroll(gtx layout.Context, width, total int) {
	g := &u.gen
	d := &g.tabDrag
	if !d.moved {
		return
	}
	dt := gtx.Now.Sub(d.last)
	d.last = gtx.Now
	if dt <= 0 || dt > 50*time.Millisecond {
		dt = 16 * time.Millisecond
	}
	zone, h := float32(gtx.Dp(36)), float32(gtx.Dp(34))
	v := float32(0)
	switch {
	case d.at.Y < -h || d.at.Y > 2*h: // far from the row
	case d.at.X < zone && g.tabScroll > 0:
		v = -min((zone-d.at.X)/zone, 1)
	case d.at.X > float32(width)-zone && g.tabScroll < total-width:
		v = min((d.at.X-float32(width)+zone)/zone, 1)
	}
	if v == 0 {
		d.rest = 0
		return
	}
	d.rest += v * float32(gtx.Dp(700)) * float32(dt.Seconds())
	step := int(d.rest)
	d.rest -= float32(step)
	g.tabScroll = min(max(g.tabScroll+step, 0), max(total-width, 0))
	d.slot = u.dropSlot()
	gtx.Execute(op.InvalidateCmd{})
}

// dropSlot is where the dragged tab lands: after every other tab whose
// middle the copy's left edge has passed.
func (u *UI) dropSlot() int {
	g := &u.gen
	d := &g.tabDrag
	left := int(d.at.X-d.grab.X) + g.tabScroll
	s, x := 0, 0
	for _, t := range g.tabs {
		if t == d.t {
			continue
		}
		if left < x+t.tabW/2 {
			break
		}
		x += t.tabW
		s++
	}
	return s
}

// tabOrder is the tabs as drawn: while one is dragged, it sits in its slot.
func (u *UI) tabOrder() []*genTab {
	g := &u.gen
	d := &g.tabDrag
	i := slices.Index(g.tabs, d.t)
	if !d.moved || i < 0 || u.tabDropZone() != zoneNone {
		return g.tabs
	}
	others := slices.Delete(slices.Clone(g.tabs), i, i+1)
	return slices.Insert(others, min(max(d.slot, 0), len(others)), d.t)
}

// dropTab puts the dragged tab in its slot.
func (u *UI) dropTab() {
	g := &u.gen
	order := u.tabOrder()
	if slices.Equal(order, g.tabs) {
		return
	}
	cur := u.curTab()
	g.tabs = order
	g.cur = max(slices.Index(g.tabs, cur), 0)
	u.stateDirty = true
}
