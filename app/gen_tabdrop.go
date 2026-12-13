package main

import (
	"image"
	"radgin/i18n"
	"slices"
	"time"

	"gioui.org/layout"
	"gioui.org/op"

	"radgin/theme"
)

// ---------------------------------------------------------------- splitting by dropping a tab
//
// A tab dragged out of the strip onto the editor shows, as in VS Code, the
// half it would take: the side whose edge the pointer is nearest. The hint
// grows into place, and on release the tab opens there with the tab shown
// before the drag in the other half. In the middle of the editor nothing
// is suggested, and a release leaves the tabs as they were.

const (
	zoneNone = iota
	zoneLeft
	zoneRight
	zoneTop
	zoneBottom
)

// tabDropZone is the half the dragged tab would split into.
func (u *UI) tabDropZone() int {
	g := &u.gen
	d := &g.tabDrag
	sz := u.splitEd.areaSz
	if !d.moved || d.t == nil || len(g.tabs) < 2 || sz.X <= 0 || sz.Y <= 0 {
		return zoneNone
	}
	x, y := d.at.X, d.at.Y-float32(g.tabStripH)
	if x < 0 || y < 0 || x >= float32(sz.X) || y >= float32(sz.Y) {
		return zoneNone // over the strip, or outside the editor
	}
	fx, fy := x/float32(sz.X), y/float32(sz.Y)
	zone, best := zoneNone, float32(1.0/3) // the middle third suggests nothing
	for _, c := range []struct {
		z int
		v float32
	}{{zoneLeft, fx}, {zoneRight, 1 - fx}, {zoneTop, fy}, {zoneBottom, 1 - fy}} {
		if c.v < best {
			zone, best = c.z, c.v
		}
	}
	return zone
}

// zoneRect is the part of the editor area (size sz) a zone takes.
func zoneRect(z int, sz image.Point) image.Rectangle {
	switch z {
	case zoneLeft:
		return image.Rect(0, 0, sz.X/2, sz.Y)
	case zoneRight:
		return image.Rect(sz.X-sz.X/2, 0, sz.X, sz.Y)
	case zoneTop:
		return image.Rect(0, 0, sz.X, sz.Y/2)
	case zoneBottom:
		return image.Rect(0, sz.Y-sz.Y/2, sz.X, sz.Y)
	}
	return image.Rectangle{}
}

var zoneText = map[int]string{zoneLeft: i18n.N("左に分割"), zoneRight: i18n.N("右に分割"), zoneTop: i18n.N("上に分割"), zoneBottom: i18n.N("下に分割")}

// tabDropHint draws the suggested half over the editor area.
func (u *UI) tabDropHint(gtx layout.Context) {
	s := &u.splitEd
	z := u.tabDropZone()
	if z != s.hintZone {
		s.hintZone, s.hintAt = z, gtx.Now
	}
	if z == zoneNone {
		return
	}
	sz := gtx.Constraints.Max
	full := zoneRect(z, sz)
	// grow from the edge it belongs to, over about 120 ms
	k := float32(gtx.Now.Sub(s.hintAt)) / float32(120*time.Millisecond)
	if k < 1 {
		gtx.Execute(op.InvalidateCmd{})
	} else {
		k = 1
	}
	k = 1 - (1-k)*(1-k) // ease out
	r := full
	switch z {
	case zoneLeft:
		r.Max.X = r.Min.X + int(float32(full.Dx())*k)
	case zoneRight:
		r.Min.X = r.Max.X - int(float32(full.Dx())*k)
	case zoneTop:
		r.Max.Y = r.Min.Y + int(float32(full.Dy())*k)
	case zoneBottom:
		r.Min.Y = r.Max.Y - int(float32(full.Dy())*k)
	}
	in := r.Inset(gtx.Dp(4))
	theme.FillRound(gtx, in, gtx.Dp(6), theme.Alpha(theme.Amber, 0x2c))
	theme.StrokeRound(gtx, in, gtx.Dp(6), float32(gtx.Dp(2)), theme.Alpha(theme.Amber, 0xb0))
	if k < 1 {
		return
	}
	label := tr(zoneText[z])
	if t := u.gen.tabDrag.t; t != nil {
		label = trf("%s を%s", t.name(), label)
	}
	m := op.Record(gtx.Ops)
	d := theme.Label(gtx, u.f.Shaper, u.f.UIBold, 13, theme.Ink, label)
	m.Stop()
	pad := gtx.Dp(10)
	box := image.Rectangle{Max: d.Size.Add(image.Pt(2*pad, pad))}
	box = box.Add(in.Min.Add(in.Size().Sub(box.Size()).Div(2)))
	theme.FillRound(gtx, box, gtx.Dp(5), theme.Amber)
	theme.At(gtx, box.Min.X+pad, box.Min.Y+pad/2, func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, u.f.Shaper, u.f.UIBold, 13, theme.Ink, label)
	})
}

// dropTabSplit opens the dragged tab in zone z, the tab shown before the
// drag in the other half.
func (u *UI) dropTabSplit(z int) {
	g := &u.gen
	d := &g.tabDrag
	t := d.t
	if slices.Index(g.tabs, t) < 0 {
		return
	}
	other := d.before
	if other == nil || other == t || slices.Index(g.tabs, other) < 0 {
		other = nil
		for _, x := range g.tabs {
			if x != t {
				other = x
				break
			}
		}
	}
	if other == nil {
		return
	}
	s := &u.splitEd
	u.selectTab(slices.Index(g.tabs, t))
	s.on, s.other = true, other
	// right is "the other pane is the second one": the dropped tab takes
	// the first half when dropped left or on top
	s.right = z == zoneLeft || z == zoneTop
	u.S.SplitVert = z == zoneTop || z == zoneBottom
	u.S.SplitRatio = 0
	u.stateDirty = true
}
