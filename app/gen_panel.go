package main

import (
	"fmt"
	"image"
	"path/filepath"
	"strings"

	"gioui.org/gesture"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
	"radgin/term"
	"radgin/theme"
)

// ---------------------------------------------------------------- bottom panel

const (
	bottomTerminal = iota
	bottomDebug
	bottomChart
	bottomLog
	bottomProblems
)

// bottomSplitter is the bar above the panel; dragging it sets the height.
func (u *UI) bottomSplitter(gtx layout.Context, avail int) layout.Dimensions {
	tp := &u.term
	if h, ok := tp.bar.Update(gtx, gesture.Vertical, tp.shownH, true, gtx.Dp(80), avail-gtx.Dp(80)); ok {
		tp.h = h
		u.stateDirty = true
	}
	return tp.bar.Layout(gtx, gesture.Vertical, gtx.Constraints.Max.X, tp.shownH, true)
}

// withBottomPanel lays out main above the bottom panel when it is open.
func (u *UI) withBottomPanel(gtx layout.Context, main layout.Widget) layout.Dimensions {
	tp := &u.term
	if !tp.open {
		return main(gtx)
	}
	avail := gtx.Constraints.Max.Y
	h := tp.h
	if h <= 0 {
		h = avail / 3
	}
	h = min(max(h, gtx.Dp(80)), max(avail-gtx.Dp(80), gtx.Dp(80)))
	tp.shownH = h
	left := 0
	if g := &u.gen; !g.sideHidden {
		left = g.treeLeft + g.treeShown + 1
	} else {
		left = g.treeLeft
	}
	tp.win = image.Rect(left, u.bodyTop+avail-h, 1<<20, u.bodyTop+avail)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Flexed(1, main),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.bottomSplitter(gtx, avail) }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, h))
			theme.Fill(gtx, image.Rectangle{Max: gtx.Constraints.Max}, theme.Bg1)
			return u.bottomPanel(gtx)
		}),
	)
}

func (u *UI) bottomPanel(gtx layout.Context) layout.Dimensions {
	tp := &u.term
	if tp.cur >= 0 && tp.cur < len(tp.sessions) && tp.sessions[tp.cur].focusNext {
		tp.sessions[tp.cur].focusNext = false
		u.bottomTab = bottomTerminal
		gtx.Execute(key.FocusCmd{Tag: tp.sessions[tp.cur]})
	}
	if tp.bNew.Clicked(gtx) {
		u.bottomTab = bottomTerminal
		if s := u.newTerminal(""); s != nil {
			gtx.Execute(key.FocusCmd{Tag: s})
		}
	}
	if tp.bKill.Clicked(gtx) {
		if s := u.curTerm(); s != nil {
			u.removeTerminal(s)
		}
	}
	if tp.bHide.Clicked(gtx) {
		tp.open = false
		if e := u.cur(); e != nil {
			e.Focus()
		}
	}
	if tp.bShell.Clicked(gtx) {
		tp.shellMenu = !tp.shellMenu
	}
	for u.bottomTabBtns == nil {
		u.bottomTabBtns = make([]widget.Clickable, 5)
	}
	for i := range u.bottomTabBtns {
		if u.bottomTabBtns[i].Clicked(gtx) {
			u.bottomTab = i
			if i == bottomTerminal && len(tp.sessions) == 0 {
				u.newTerminal("")
			}
		}
	}
	size := gtx.Constraints.Max
	headH := gtx.Dp(30)
	// header: panel tabs on the left, terminal actions on the right
	func() {
		gtx := gtx
		gtx.Constraints = layout.Exact(image.Pt(size.X, headH))
		layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			hspace(8),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.panelTabBtn(gtx, &u.bottomTabBtns[bottomTerminal], tr("ターミナル"), u.bottomTab == bottomTerminal)
			}),
			hspace(4),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.panelTabBtn(gtx, &u.bottomTabBtns[bottomDebug], tr("デバッグ コンソール"), u.bottomTab == bottomDebug)
			}),
			hspace(4),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.panelTabBtn(gtx, &u.bottomTabBtns[bottomChart], tr("学習グラフ"), u.bottomTab == bottomChart)
			}),
			hspace(4),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				t := tr("ログ")
				if u.logs.unseen && u.bottomTab != bottomLog {
					t = tr("ログ ●") // something new
				}
				return u.panelTabBtn(gtx, &u.bottomTabBtns[bottomLog], t, u.bottomTab == bottomLog)
			}),
			hspace(4),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				t := tr("問題")
				if e, w := u.problemCounts(); e+w > 0 {
					t = fmt.Sprintf(tr("問題 %d"), e+w)
				}
				return u.panelTabBtn(gtx, &u.bottomTabBtns[bottomProblems], t, u.bottomTab == bottomProblems)
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 0)}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if u.bottomTab != bottomLog || len(u.logs.lines) == 0 {
					return layout.Dimensions{}
				}
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return u.button(gtx, &u.logs.bCopy, btnOpt{kind: bkGhost, text: tr("すべてコピー"), h: 22, textSz: 11.5, color: theme.Fg3})
					}),
					hspace(2),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return u.button(gtx, &u.logs.bClear, btnOpt{kind: bkIcon, icon: theme.IconTrash, h: 22, minW: 22, iconPx: 14, color: theme.Fg3})
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if u.bottomTab != bottomTerminal {
					return layout.Dimensions{}
				}
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return u.button(gtx, &tp.bNew, btnOpt{kind: bkIcon, icon: theme.IconPlus, h: 22, minW: 22, iconPx: 14, color: theme.Fg3})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						d := u.button(gtx, &tp.bShell, btnOpt{kind: bkIcon, icon: theme.IconChevron, h: 22, minW: 18, iconPx: 12, color: theme.Fg3})
						if tp.shellMenu {
							u.shellDropdown(gtx, d)
						}
						return d
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return u.button(gtx, &tp.bKill, btnOpt{kind: bkIcon, icon: theme.IconTrash, h: 22, minW: 22, iconPx: 14, color: theme.Fg3})
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.button(gtx, &tp.bHide, btnOpt{kind: bkIcon, icon: theme.IconX, h: 22, minW: 22, iconPx: 14, color: theme.Fg3})
			}),
			hspace(6),
		)
	}()
	body := image.Rect(0, headH, size.X, size.Y)
	t := op.Offset(body.Min).Push(gtx.Ops)
	gtx.Constraints = layout.Exact(body.Size())
	if u.bottomTab == bottomDebug {
		u.debugConsole(gtx)
	} else if u.bottomTab == bottomChart {
		u.logChart(gtx)
	} else if u.bottomTab == bottomLog {
		u.logBody(gtx)
	} else if u.bottomTab == bottomProblems {
		u.problemsBody(gtx)
	} else {
		u.terminalBody(gtx)
	}
	t.Pop()
	return layout.Dimensions{Size: size}
}

func (u *UI) panelTabBtn(gtx layout.Context, b *widget.Clickable, text string, on bool) layout.Dimensions {
	return b.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		col := theme.Fg3
		if on || b.Hovered() {
			col = theme.Fg
		}
		lw := func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 11.5, col, text)
		}
		d := theme.Measure(gtx, lw)
		h := gtx.Dp(30)
		w := d.Size.X + gtx.Dp(12)
		theme.At(gtx, gtx.Dp(6), (h-d.Size.Y)/2, lw)
		if on {
			theme.Fill(gtx, image.Rect(gtx.Dp(6), h-gtx.Dp(2), w-gtx.Dp(6)+gtx.Dp(6), h-gtx.Dp(1)), theme.Amber)
		}
		pointer.CursorPointer.Add(gtx.Ops)
		return layout.Dimensions{Size: image.Pt(w, h)}
	})
}

func (u *UI) shellDropdown(gtx layout.Context, d layout.Dimensions) {
	tp := &u.term
	closeOnAway(gtx, &tp.shellAway, &tp.shellMenu)
	shells := term.DefaultShells()
	if len(shells) > len(tp.shellBtns) {
		shells = shells[:len(tp.shellBtns)]
	}
	var items []menuItem
	for i, sh := range shells {
		sh := sh
		items = append(items, menuItem{c: &tp.shellBtns[i], text: strings.TrimSuffix(filepath.Base(sh), ".exe"),
			do: func(gtx layout.Context) {
				tp.shellMenu = false
				u.bottomTab = bottomTerminal
				if s := u.newTerminal(sh); s != nil {
					gtx.Execute(key.FocusCmd{Tag: s})
				}
			}})
	}
	// open upwards: the panel is at the bottom of the window
	h := gtx.Dp(30)*len(items) + gtx.Dp(8)
	defer op.Offset(image.Pt(-gtx.Dp(180)+d.Size.X, -h-d.Size.Y-gtx.Dp(8))).Push(gtx.Ops).Pop()
	u.dropdown(gtx, d, &tp.shellAway, gtx.Dp(180), items)
}
