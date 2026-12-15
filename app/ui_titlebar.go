package main

import (
	"bytes"
	_ "embed"
	"image"
	"image/png"
	"path/filepath"
	"sync"
	"time"

	"gioui.org/op/paint"

	"image/color"

	"gioui.org/app"
	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/widget"
	"radgin/theme"
)

// ---------------------------------------------------------------- title bar
//
// The window has no system frame (app.Decorated(false)); the toolbar is
// the title bar. Its empty parts drag the window (Windows treats them as
// the caption, so double-click maximizes and Aero Snap works), and the
// window buttons sit at its right end.

type titleBar struct {
	min, max, close widget.Clickable
	mode            app.WindowMode
	barBtns         [8]widget.Clickable
	bar             int // which menu-bar menu is open (while menuOpen)
	itemBtns        map[string]*widget.Clickable
	closedAt        time.Time
	menuOpen        bool
	menuAway        int // tag for presses outside the menu
	// where each title was drawn, for hovering over them while a menu is
	// open (the area that catches presses outside the menu covers them)
	titleX, titleW [8]int
	titleH         int

	// the logo: mode switch and version information
	logoBtn                   widget.Clickable
	logoOpen                  bool
	logoAway                  int
	bModeCP, bModeGen, bAbout widget.Clickable
}

// dragArea marks the whole toolbar as the window's caption. Buttons drawn
// on top of it take their clicks first.
func dragArea(gtx layout.Context, size image.Point) {
	st := clip.Rect{Max: size}.Push(gtx.Ops)
	system.ActionInputOp(system.ActionMove).Add(gtx.Ops)
	st.Pop()
}

//go:embed logo128.png
var logoPNG []byte

var logoImg struct {
	once sync.Once
	op   paint.ImageOp
	n    int
}

// logoSized draws the app mark (the same picture as the exe's icon).
func logoSized(gtx layout.Context, px int) layout.Dimensions {
	logoImg.once.Do(func() {
		if m, err := png.Decode(bytes.NewReader(logoPNG)); err == nil {
			logoImg.op = paint.NewImageOp(m)
			logoImg.op.Filter = paint.FilterLinear
			logoImg.n = m.Bounds().Dx()
		}
	})
	if logoImg.n > 0 {
		k := float32(px) / float32(logoImg.n)
		st := op.Affine(f32.Affine2D{}.Scale(f32.Pt(0, 0), f32.Pt(k, k))).Push(gtx.Ops)
		logoImg.op.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		st.Pop()
	}
	return layout.Dimensions{Size: image.Pt(px, px)}
}

func (u *UI) windowButtons(gtx layout.Context) layout.Dimensions {
	tb := &u.tb
	if tb.min.Clicked(gtx) {
		u.w.Perform(system.ActionMinimize)
	}
	if tb.max.Clicked(gtx) {
		if tb.mode == app.Maximized {
			u.w.Perform(system.ActionUnmaximize)
		} else {
			u.w.Perform(system.ActionMaximize)
		}
	}
	if tb.close.Clicked(gtx) {
		u.w.Perform(system.ActionClose)
	}
	h := gtx.Constraints.Max.Y
	bw := gtx.Dp(46)
	btn := func(c *widget.Clickable, danger bool, draw func(gtx layout.Context, cx, cy, s float32, col color.NRGBA)) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints = layout.Exact(image.Pt(bw, h))
			return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				col := theme.Fg3
				if c.Hovered() {
					bg := theme.RGB(0x2e2d29)
					if danger {
						bg, col = theme.RGB(0xc42b1c), theme.RGB(0xffffff)
					} else {
						col = theme.Fg
					}
					theme.Fill(gtx, image.Rectangle{Max: image.Pt(bw, h)}, bg)
				}
				pointer.CursorDefault.Add(gtx.Ops)
				draw(gtx, float32(bw)/2, float32(h)/2, float32(gtx.Dp(10)), col)
				return layout.Dimensions{Size: image.Pt(bw, h)}
			})
		})
	}
	lw := float32(gtx.Dp(1))
	return layout.Flex{}.Layout(gtx,
		btn(&tb.min, false, func(gtx layout.Context, cx, cy, s float32, col color.NRGBA) {
			theme.StrokePath(gtx, col, lw, func(p *clip.Path) {
				p.MoveTo(f32.Pt(cx-s/2, cy))
				p.LineTo(f32.Pt(cx+s/2, cy))
			})
		}),
		btn(&tb.max, false, func(gtx layout.Context, cx, cy, s float32, col color.NRGBA) {
			rect := func(x0, y0, x1, y1 float32) {
				theme.StrokePath(gtx, col, lw, func(p *clip.Path) {
					p.MoveTo(f32.Pt(x0, y0))
					p.LineTo(f32.Pt(x1, y0))
					p.LineTo(f32.Pt(x1, y1))
					p.LineTo(f32.Pt(x0, y1))
					p.Close()
				})
			}
			if tb.mode == app.Maximized {
				d := s * 0.22
				rect(cx-s/2, cy-s/2+d, cx+s/2-d, cy+s/2)
				theme.StrokePath(gtx, col, lw, func(p *clip.Path) {
					p.MoveTo(f32.Pt(cx-s/2+d, cy-s/2+d))
					p.LineTo(f32.Pt(cx-s/2+d, cy-s/2))
					p.LineTo(f32.Pt(cx+s/2, cy-s/2))
					p.LineTo(f32.Pt(cx+s/2, cy+s/2-d))
					p.LineTo(f32.Pt(cx+s/2-d, cy+s/2-d))
				})
			} else {
				rect(cx-s/2, cy-s/2, cx+s/2, cy+s/2)
			}
		}),
		btn(&tb.close, true, func(gtx layout.Context, cx, cy, s float32, col color.NRGBA) {
			theme.StrokePath(gtx, col, lw*1.1, func(p *clip.Path) {
				p.MoveTo(f32.Pt(cx-s/2, cy-s/2))
				p.LineTo(f32.Pt(cx+s/2, cy+s/2))
				p.MoveTo(f32.Pt(cx+s/2, cy-s/2))
				p.LineTo(f32.Pt(cx-s/2, cy+s/2))
			})
		}),
	)
}

// titleBar is the single row at the top, laid out like VS Code: the logo
// (mode switch), the file commands folded into a menu, the run buttons, the
// problem box in the middle, then the contest clock, settings and the
// window buttons. Every gap between them drags the window.
func (u *UI) titleBar(gtx layout.Context) layout.Dimensions {
	h := gtx.Dp(40)
	size := image.Pt(gtx.Constraints.Max.X, h)
	gtx.Constraints = layout.Exact(size)
	dragArea(gtx, size)
	d, p := u.dbg.active, u.dbg.paused
	b := func(c *widget.Clickable, o btnOpt) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.button(gtx, c, o) })
	}
	children := []layout.FlexChild{
		hspace(4),
		layout.Rigid(u.logoMenu),
		hspace(2),
		layout.Rigid(u.menuBar),
	}
	if u.mode == modeGen && (u.gdbg.active || u.gdbg.starting) {
		p := u.gdbg.paused
		children = append(children, layout.Rigid(u.sep),
			b(&u.bCont, btnOpt{kind: bkIcon, icon: theme.IconPlay, off: !p}),
			b(&u.bNext, btnOpt{kind: bkIcon, icon: theme.IconStepOver, off: !p}),
			b(&u.bStep, btnOpt{kind: bkIcon, icon: theme.IconStepInto, off: !p}),
			b(&u.bFinish, btnOpt{kind: bkIcon, icon: theme.IconStepOut, off: !p}),
			b(&u.bPause, btnOpt{kind: bkIcon, icon: theme.IconPause, off: p}),
			b(&u.bStop, btnOpt{kind: bkIcon, icon: theme.IconStop, color: theme.WA}),
		)
	}
	if u.mode == modeGen {
		title := tr("汎用モード")
		if t := u.curTab(); t != nil {
			title = t.name()
		}
		if u.gen.root != "" {
			title += " — " + filepath.Base(u.gen.root)
		}
		// the command box is centred in the window, as in VS Code (not in
		// the gap between the menus and the buttons, which is off to the
		// right); it moves aside only when the menus would be under it
		left, right := children, []layout.FlexChild{
			hspace(4),
			b(&u.bCog, btnOpt{kind: bkIcon, icon: theme.IconGear}),
			hspace(4),
			layout.Rigid(u.windowButtons),
		}
		var leftW, rightW int
		layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				d := layout.Flex{Alignment: layout.Middle}.Layout(gtx, left...)
				leftW = d.Size.X
				return d
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 0)}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				d := layout.Flex{Alignment: layout.Middle}.Layout(gtx, right...)
				rightW = d.Size.X
				return d
			}),
		)
		gap := gtx.Dp(8)
		room := size.X - leftW - rightW - 2*gap
		w := min(room, gtx.Dp(460))
		if w >= gtx.Dp(120) {
			x := min(max((size.X-w)/2, leftW+gap), size.X-rightW-gap-w)
			cg := gtx
			cg.Constraints = layout.Exact(image.Pt(w, h))
			cg.Constraints.Min = image.Point{}
			defer op.Offset(image.Pt(x, (h-gtx.Dp(26))/2)).Push(gtx.Ops).Pop()
			u.commandCenter(cg, title)
		}
		return layout.Dimensions{Size: size}
	}
	children = append(children,
		layout.Rigid(u.sep),
		b(&u.bTest, btnOpt{kind: bkKey, text: tr("テスト"), kbd: "F5", off: d}),
		hspace(4),
		b(&u.bRun, btnOpt{kind: bkKey, text: tr("実行"), kbd: "F6", off: d}),
		hspace(4),
		b(&u.bBuild, btnOpt{kind: bkKey, text: tr("ビルド"), kbd: "F7"}),
		hspace(4),
		b(&u.bDebug, btnOpt{kind: bkKey, icon: theme.IconBug, text: tr("デバッグ"), kbd: "F8", off: d}),
	)
	if d { // step controls only while debugging
		children = append(children,
			hspace(6),
			b(&u.bCont, btnOpt{kind: bkIcon, icon: theme.IconPlay, off: !p}),
			b(&u.bNext, btnOpt{kind: bkIcon, icon: theme.IconStepOver, off: !p}),
			b(&u.bStep, btnOpt{kind: bkIcon, icon: theme.IconStepInto, off: !p}),
			b(&u.bFinish, btnOpt{kind: bkIcon, icon: theme.IconStepOut, off: !p}),
			b(&u.bPause, btnOpt{kind: bkIcon, icon: theme.IconPause, off: p}),
			b(&u.bStop, btnOpt{kind: bkIcon, icon: theme.IconStop, color: theme.WA}),
		)
	}
	children = append(children,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 0)}
		}),
		layout.Rigid(u.fetchBox),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle, Spacing: layout.SpaceStart}.Layout(gtx,
				layout.Rigid(u.waitLabel),
				layout.Rigid(u.contestTimer),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(220))
					return u.problemLink(gtx)
				}),
			)
		}),
		hspace(4),
		b(&u.bCog, btnOpt{kind: bkIcon, icon: theme.IconGear}),
		hspace(4),
		layout.Rigid(u.windowButtons),
	)
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
}

type menuItem struct {
	c         *widget.Clickable
	text, kbd string
	check     bool                     // shows ✓ (the current mode)
	sep       bool                     // a line above the item
	do        func(gtx layout.Context) // run when chosen (items without it are handled in handleClicks)
	off       bool
}

// logoMenu is the app mark; pressing it opens the mode switch.
func (u *UI) logoMenu(gtx layout.Context) layout.Dimensions {
	tb := &u.tb
	closeOnAway(gtx, &tb.logoAway, &tb.logoOpen)
	sz := image.Pt(gtx.Dp(36), gtx.Dp(30))
	dims := func() layout.Dimensions {
		gtx := gtx
		gtx.Constraints = layout.Exact(sz)
		return tb.logoBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if tb.logoBtn.Hovered() || tb.logoOpen {
				theme.FillRound(gtx, image.Rectangle{Max: sz}, gtx.Dp(5), theme.RGB(0x2e2d29))
			}
			pointer.CursorPointer.Add(gtx.Ops)
			theme.At(gtx, (sz.X-gtx.Dp(20))/2, (sz.Y-gtx.Dp(20))/2, func(gtx layout.Context) layout.Dimensions {
				return logoSized(gtx, gtx.Dp(20))
			})
			return layout.Dimensions{Size: sz}
		})
	}()
	if tb.logoOpen {
		u.dropdown(gtx, dims, &tb.logoAway, gtx.Dp(230), []menuItem{
			{c: &tb.bModeCP, text: tr("競プロモード"), check: u.mode == modeCP},
			{c: &tb.bModeGen, text: tr("汎用モード"), check: u.mode == modeGen},
			{c: &tb.bAbout, text: tr("バージョン情報"), sep: true},
		})
	}
	return dims
}

func closeOnAway(gtx layout.Context, tag *int, open *bool) {
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Press})
		if !ok {
			break
		}
		if _, ok := ev.(pointer.Event); ok {
			*open = false
		}
	}
}

// dropdown draws a menu under a button of size below; presses outside it
// go to away.
func (u *UI) dropdown(gtx layout.Context, below layout.Dimensions, away *int, w int, items []menuItem) {
	rowH, pad := gtx.Dp(30), gtx.Dp(4)
	sepH := gtx.Dp(9)
	mh := pad * 2
	for _, it := range items {
		mh += rowH
		if it.sep {
			mh += sepH
		}
	}
	m := op.Record(gtx.Ops)
	big := image.Rect(-1<<14, -1<<14, 1<<14, 1<<14)
	st := clip.Rect(big).Push(gtx.Ops)
	event.Op(gtx.Ops, away)
	st.Pop()
	off := op.Offset(image.Pt(0, below.Size.Y+gtx.Dp(4))).Push(gtx.Ops)
	r := image.Rect(0, 0, w, mh)
	u.block.layout(gtx, r)
	theme.FillRound(gtx, r.Add(image.Pt(0, gtx.Dp(3))), gtx.Dp(6), color.NRGBA{A: 0x60})
	theme.FillRound(gtx, r, gtx.Dp(5), theme.Bg3)
	theme.StrokeRound(gtx, r, gtx.Dp(5), 1, theme.Line2)
	y := pad
	for _, it := range items {
		if it.sep {
			theme.Fill(gtx, image.Rect(pad+gtx.Dp(6), y+sepH/2, w-pad-gtx.Dp(6), y+sepH/2+1), theme.Line2)
			y += sepH
		}
		if it.do != nil && it.c.Clicked(gtx) && !it.off {
			u.tb.menuOpen = false
			it.do(gtx)
			// this frame was drawn before the click was seen: draw it again with
			// the menu closed and the change made (a check mark, say)
			gtx.Execute(op.InvalidateCmd{})
		}
		it := it
		theme.At(gtx, pad, y, func(gtx layout.Context) layout.Dimensions {
			sz := image.Pt(w-2*pad, rowH)
			gtx.Constraints = layout.Exact(sz)
			return it.c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				col := theme.Fg
				if it.off {
					col = theme.Fg4
				} else {
					if it.c.Hovered() {
						theme.FillRound(gtx, image.Rectangle{Max: sz}, gtx.Dp(4), theme.RGB(0x2e2d29))
					}
					pointer.CursorPointer.Add(gtx.Ops)
				}
				if it.check {
					cw := func(gtx layout.Context) layout.Dimensions {
						return theme.Label(gtx, u.f.Shaper, u.f.UI, 13, theme.Amber, "✓")
					}
					cd := theme.Measure(gtx, cw)
					theme.At(gtx, gtx.Dp(10), (rowH-cd.Size.Y)/2, cw)
				}
				tx := gtx.Dp(28)
				tw := func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, u.f.Shaper, u.f.UI, 13, col, it.text)
				}
				th := theme.Measure(gtx, tw).Size.Y
				theme.At(gtx, tx, (rowH-th)/2, tw)
				if it.kbd != "" {
					kw := func(gtx layout.Context) layout.Dimensions {
						return theme.Label(gtx, u.f.Shaper, u.f.Mono, 11, theme.Fg4, it.kbd)
					}
					kd := theme.Measure(gtx, kw)
					theme.At(gtx, sz.X-kd.Size.X-gtx.Dp(10), (rowH-kd.Size.Y)/2, kw)
				}
				return layout.Dimensions{Size: sz}
			})
		})
		y += rowH
	}
	off.Pop()
	op.Defer(gtx.Ops, m.Stop())
}

// commandCenter is the box in the middle of the title bar, as in VS Code: it
// says what is open, and a click opens the command palette (its keys are
// written at the right, so they can be learnt).
func (u *UI) commandCenter(gtx layout.Context, title string) layout.Dimensions {
	if u.bCmdCenter.Clicked(gtx) {
		u.openPalette(">")
	}
	w, h := min(gtx.Constraints.Max.X, gtx.Dp(460)), gtx.Dp(26)
	if w < gtx.Dp(120) {
		return layout.Dimensions{}
	}
	gtx.Constraints = layout.Exact(image.Pt(w, h))
	return u.bCmdCenter.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		r := image.Rect(0, 0, w, h)
		bg := theme.Bg1
		if u.bCmdCenter.Hovered() {
			bg = theme.Bg3
		}
		theme.FillRound(gtx, r, gtx.Dp(6), bg)
		theme.StrokeRound(gtx, r, gtx.Dp(6), 1, theme.Line2)
		hint := func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 11, theme.Fg3, "Ctrl+Shift+P")
		}
		hd := theme.Measure(gtx, hint)
		ip, gap := gtx.Dp(13), gtx.Dp(6)
		room := max(w-ip-gap-hd.Size.X-gtx.Dp(32), gtx.Dp(20))
		name := func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = room
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg2, title)
		}
		nd := theme.Measure(gtx, name)
		x := max(gtx.Dp(10), (w-ip-gap-nd.Size.X)/2)
		func() {
			defer op.Offset(image.Pt(x, (h-ip)/2)).Push(gtx.Ops).Pop()
			theme.DrawIcon(gtx, theme.IconSearch, ip, theme.Fg3)
		}()
		theme.At(gtx, x+ip+gap, (h-nd.Size.Y)/2, name)
		theme.At(gtx, w-hd.Size.X-gtx.Dp(10), (h-hd.Size.Y)/2, hint)
		return layout.Dimensions{Size: r.Max}
	})
}
