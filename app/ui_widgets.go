package main

import (
	"image"
	"image/color"

	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"radgin/theme"
)

type btnKind int

const (
	bkGhost btnKind = iota // text only, hover background
	bkKey                  // outlined, with key hint
	bkSolid                // amber
	bkIcon                 // square icon button
	bkTab                  // side panel tab
)

type btnOpt struct {
	kind      btnKind
	icon      theme.Icon
	text      string
	kbd       string
	color     color.NRGBA // overrides text/icon colour when set
	off       bool        // disabled
	active    bool        // tabs: the current one; others: drawn as hovered (an open menu's title)
	extra     string      // tab badge text
	extraC    color.NRGBA
	h         unit.Dp
	minW      unit.Dp
	iconPx    unit.Dp
	subtle    bool
	textSz    unit.Sp
	boldTxt   bool
	iconRight bool
}

func (u *UI) button(gtx layout.Context, c *widget.Clickable, o btnOpt) layout.Dimensions {
	if o.off {
		gtx = gtx.Disabled()
	}
	if o.h == 0 {
		o.h = 28
	}
	if o.iconPx == 0 {
		o.iconPx = 15
	}
	if o.textSz == 0 {
		o.textSz = 12.5
	}
	return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		h := gtx.Dp(o.h)
		hover, pressed := c.Hovered() && !o.off, c.Pressed() && !o.off
		fg := theme.Fg2
		switch o.kind {
		case bkKey, bkTab:
			fg = theme.Fg
		case bkSolid:
			fg = theme.Ink
		}
		if o.subtle {
			fg = theme.Fg3
		}
		if o.kind == bkTab && !o.active {
			fg = theme.Fg3
		}
		if (hover || o.active) && o.kind != bkSolid {
			fg = theme.Fg
		}
		if o.color != (color.NRGBA{}) {
			fg = o.color
		}
		if o.off {
			fg = theme.Alpha(fg, 0x50)
		}
		padX := gtx.Dp(10)
		if o.kind == bkIcon {
			padX = 0
		}
		if o.kind == bkTab {
			padX = 0
		}
		gap := gtx.Dp(6)

		// content (recorded so the background can be painted first)
		m := op.Record(gtx.Ops)
		x := padX
		gtx.Constraints.Min = image.Point{}
		rightIcon := o.icon
		if o.iconRight {
			o.icon = nil
		} else {
			rightIcon = nil
		}
		if o.icon != nil {
			ip := gtx.Dp(o.iconPx)
			if o.kind == bkIcon {
				x = (h - ip) / 2
			}
			st := op.Offset(image.Pt(x, (h-ip)/2)).Push(gtx.Ops)
			theme.DrawIcon(gtx, o.icon, ip, fg)
			st.Pop()
			x += ip
			if o.text != "" {
				x += gap
			}
		}
		if o.text != "" {
			f := u.f.UI
			if o.boldTxt || o.kind == bkSolid {
				f = u.f.UIBold
			}
			d := theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, f, o.textSz, fg, o.text)
			})
			theme.At(gtx, x, (h-d.Size.Y)/2, func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, f, o.textSz, fg, o.text)
			})
			x += d.Size.X
		}
		if o.kbd != "" {
			x += gap
			kc := theme.Fg3
			if o.off {
				kc = theme.Alpha(kc, 0x50)
			}
			d := theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.Mono, 10, kc, o.kbd)
			})
			theme.At(gtx, x, (h-d.Size.Y)/2+gtx.Dp(1), func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.Mono, 10, kc, o.kbd)
			})
			x += d.Size.X
		}
		if o.extra != "" {
			x += gtx.Dp(6)
			d := theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.Mono, 11, o.extraC, o.extra)
			})
			theme.At(gtx, x, (h-d.Size.Y)/2, func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.Mono, 11, o.extraC, o.extra)
			})
			x += d.Size.X
		}
		if rightIcon != nil {
			ip := gtx.Dp(o.iconPx)
			x += gap
			st := op.Offset(image.Pt(x, (h-ip)/2)).Push(gtx.Ops)
			theme.DrawIcon(gtx, rightIcon, ip, theme.Fg3)
			st.Pop()
			x += ip
		}
		x += padX
		if o.kind == bkIcon {
			x = h
		}
		// a minimum width centres the content instead of leaving a gap on the right
		shift := max(0, gtx.Dp(o.minW)-x) / 2
		x = max(x, gtx.Dp(o.minW))
		content := m.Stop()

		size := image.Pt(x, h)
		r := image.Rectangle{Max: size}
		rad := gtx.Dp(4)
		switch o.kind {
		case bkKey:
			bg, bd := theme.Bg2, theme.Line2
			if hover {
				bd = theme.RGB(0x45464d)
			}
			if pressed {
				bg = theme.Bg4
			}
			theme.FillRound(gtx, r, rad, bg)
			theme.StrokeRound(gtx, r, rad, 1, bd)
		case bkSolid:
			bg := theme.Amber
			if hover {
				bg = theme.RGB(0xeab15a)
			}
			if o.off {
				bg = theme.Alpha(bg, 0x50)
			}
			theme.FillRound(gtx, r, rad, bg)
		case bkTab:
			if o.active {
				theme.Fill(gtx, image.Rect(0, h-gtx.Dp(1), size.X, h), theme.Amber)
			}
		default:
			if pressed {
				theme.FillRound(gtx, r, rad, theme.Bg4)
			} else if hover || o.active {
				theme.FillRound(gtx, r, rad, theme.Bg3)
			}
		}
		cst := op.Offset(image.Pt(shift, 0)).Push(gtx.Ops)
		content.Add(gtx.Ops)
		cst.Pop()
		if !o.off {
			defer clip.Rect(r).Push(gtx.Ops).Pop()
			pointer.CursorPointer.Add(gtx.Ops)
		}
		return layout.Dimensions{Size: size}
	})
}

// ---------------------------------------------------------------- text fields

type fieldOpt struct {
	hint     string
	mono     bool
	minLines int
	maxLines int
	size     unit.Sp
	flat     bool // no border/background (embedded in a card)
	padX     unit.Dp
	padY     unit.Dp
}

func (u *UI) field(gtx layout.Context, ed *widget.Editor, o fieldOpt) layout.Dimensions {
	if o.size == 0 {
		o.size = 12.5
	}
	if o.padX == 0 {
		o.padX = 8
	}
	if o.padY == 0 {
		o.padY = 5
	}
	f := u.f.UI
	if o.mono {
		f = u.f.Mono
	}
	lineH := gtx.Sp(o.size * 1.45)
	ed.LineHeightScale = 1.25
	px, py := gtx.Dp(o.padX), gtx.Dp(o.padY)
	w := gtx.Constraints.Max.X

	m := op.Record(gtx.Ops)
	g := gtx
	g.Constraints.Min = image.Point{}
	g.Constraints.Max.X = w - 2*px
	if !ed.SingleLine {
		if o.minLines > 0 {
			g.Constraints.Min.Y = lineH * o.minLines
		}
		if o.maxLines > 0 {
			g.Constraints.Max.Y = lineH * o.maxLines
		}
	} else {
		g.Constraints.Max.Y = lineH
	}
	g.Constraints.Min.X = g.Constraints.Max.X
	st := op.Offset(image.Pt(px, py)).Push(g.Ops)
	d := ed.Layout(g, u.f.Shaper, f, o.size, theme.Material(g, theme.Fg), theme.Material(g, theme.RGB(0x3b3a36)))
	if ed.Len() == 0 && o.hint != "" {
		theme.Label(g, u.f.Shaper, f, o.size, theme.Fg4, o.hint)
	}
	st.Pop()
	call := m.Stop()

	h := max(d.Size.Y, g.Constraints.Min.Y) + 2*py
	if ed.SingleLine {
		h = lineH + 2*py
	}
	r := image.Rect(0, 0, w, h)
	if !o.flat {
		bd := theme.Line2
		if gtx.Focused(ed) {
			bd = theme.RGB(0x5a5850)
		}
		theme.FillRound(gtx, r, gtx.Dp(4), theme.Bg1)
		theme.StrokeRound(gtx, r, gtx.Dp(4), 1, bd)
	}
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: r.Max}
}

// editorChanged drains the editor's events and reports whether its text changed.
func editorChanged(gtx layout.Context, ed *widget.Editor) (changed, submitted bool) {
	for {
		ev, ok := ed.Update(gtx)
		if !ok {
			return
		}
		switch ev.(type) {
		case widget.ChangeEvent:
			changed = true
		case widget.SubmitEvent:
			submitted = true
		}
	}
}

// ---------------------------------------------------------------- misc

func (u *UI) checkbox(gtx layout.Context, b *widget.Bool, text string) layout.Dimensions {
	b.Update(gtx)
	return b.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		s := gtx.Dp(14)
		h := gtx.Dp(22)
		r := image.Rect(0, (h-s)/2, s, (h-s)/2+s)
		if b.Value {
			theme.FillRound(gtx, r, gtx.Dp(3), theme.Amber)
			theme.StrokePath(gtx, theme.Ink, float32(gtx.Dp(2)), func(p *clip.Path) {
				p.MoveTo(layout.FPt(r.Min).Add(layout.FPt(image.Pt(gtx.Dp(3), gtx.Dp(7)))))
				p.LineTo(layout.FPt(r.Min).Add(layout.FPt(image.Pt(gtx.Dp(6), gtx.Dp(10)))))
				p.LineTo(layout.FPt(r.Min).Add(layout.FPt(image.Pt(gtx.Dp(11), gtx.Dp(4)))))
			})
		} else {
			theme.StrokeRound(gtx, r, gtx.Dp(3), 1, theme.Fg3)
		}
		d := theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg, text)
		})
		theme.At(gtx, s+gtx.Dp(8), (h-d.Size.Y)/2, func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg, text)
		})
		sz := image.Pt(s+gtx.Dp(8)+d.Size.X, h)
		defer clip.Rect{Max: sz}.Push(gtx.Ops).Pop()
		pointer.CursorPointer.Add(gtx.Ops)
		return layout.Dimensions{Size: sz}
	})
}

// paneLabel draws a small caption.
func (u *UI) caption(gtx layout.Context, s string, c color.NRGBA) layout.Dimensions {
	return theme.Label(gtx, u.f.Shaper, u.f.UI, 11, c, s)
}

func hline(gtx layout.Context, c color.NRGBA) layout.Dimensions {
	w := gtx.Constraints.Max.X
	h := max(1, gtx.Dp(1))
	theme.Fill(gtx, image.Rect(0, 0, w, h), c)
	return layout.Dimensions{Size: image.Pt(w, h)}
}

func vspace(dp unit.Dp) layout.FlexChild {
	return layout.Rigid(layout.Spacer{Height: dp}.Layout)
}

func hspace(dp unit.Dp) layout.FlexChild {
	return layout.Rigid(layout.Spacer{Width: dp}.Layout)
}

// scrollIndicator paints a thin thumb for a vertical list.
func scrollIndicator(gtx layout.Context, l *layout.List, size image.Point) {
	p := l.Position
	if p.Count == 0 || p.Length <= size.Y {
		return
	}
	mean := float32(p.Length) / float32(p.Count)
	start := float32(p.First)*mean + float32(p.Offset)
	total := float32(p.Length)
	th := max(float32(gtx.Dp(24)), float32(size.Y)*float32(size.Y)/total)
	ty := start / (total - float32(size.Y)) * (float32(size.Y) - th)
	ty = min(max(ty, 0), float32(size.Y)-th)
	x := size.X - gtx.Dp(5)
	theme.FillRound(gtx, image.Rect(x, int(ty), x+gtx.Dp(3), int(ty+th)), gtx.Dp(2), theme.Alpha(theme.RGB(0x3a3b41), 0xcc))
}

// blocker swallows pointer events over r (used under modal dialogs).
type blocker struct{}

func (b *blocker) layout(gtx layout.Context, r image.Rectangle) {
	defer clip.Rect(r).Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, b)
	for {
		if _, ok := gtx.Event(pointer.Filter{Target: b, Kinds: pointer.Press | pointer.Release | pointer.Scroll | pointer.Move,
			ScrollY: pointer.ScrollRange{Min: -1e6, Max: 1e6}}); !ok {
			break
		}
	}
}

func paintOpacity(gtx layout.Context, a float32) paint.OpacityStack {
	return paint.PushOpacity(gtx.Ops, a)
}
