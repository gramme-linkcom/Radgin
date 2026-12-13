package main

import (
	"fmt"
	"image"
	"image/color"
	"strconv"
	"strings"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"

	"radgin/core"
	"radgin/theme"
)

// ---------------------------------------------------------------- debug

func (u *UI) debugInputName() string {
	if u.S.DebugInput < 0 || u.S.DebugInput >= len(u.S.Tests) {
		return tr("カスタム入力（実行タブ）")
	}
	return fmt.Sprintf(tr("サンプル %d"), u.S.DebugInput+1)
}

func (u *UI) debugInputText() string {
	if u.S.DebugInput < 0 || u.S.DebugInput >= len(u.cards) {
		return u.runIn.Text()
	}
	return u.cards[u.S.DebugInput].in.Text()
}

func (u *UI) startDebug(input *string) {
	if u.dbg.active || u.busy {
		return
	}
	in := ""
	if input != nil {
		in = *input
	} else {
		in = u.debugInputText()
	}
	code := u.ed.Text()
	u.busy = true
	u.tab = tabDebug
	u.dbg = debugState{code: code, status: tr("デバッグビルド中…"), statusKind: "running", last: map[string]string{}}
	u.dbgOut.SetText("")
	u.status(tr("デバッグビルド中…"), msgNormal)
	bps := u.ed.Breakpoints()
	info := u.cpBreakpointSpecs()
	go func() {
		c, err := u.eng.DebugStart(code, in, bps, info)
		u.post(func() {
			u.busy = false
			if err != nil {
				u.dbg.status, u.dbg.statusKind = err.Error(), "error"
				u.status(err.Error(), msgBad)
				return
			}
			if !u.applyCompile(c) {
				u.dbg.status, u.dbg.statusKind = tr("コンパイルエラー"), "error"
				return
			}
			u.dbg.active = true
			u.status(tr("デバッグ中"), msgNormal)
		})
	}()
}

func (u *UI) debugCmd(a string) {
	if u.mode == modeGen {
		u.dbgCmd(map[string]string{"continue": "continue", "next": "next", "step": "stepIn", "finish": "stepOut", "pause": "pause"}[a])
		return
	}
	go func() {
		if err := u.eng.DebugCommand(a); err != nil {
			u.post(func() { u.status(err.Error(), msgBad) })
		}
	}()
}

func (u *UI) refreshWatches() {
	ws := append([]string(nil), u.S.Watches...)
	active := u.dbg.active && u.dbg.paused
	go func() {
		vals := make([]string, len(ws))
		for i, w := range ws {
			if active {
				vals[i] = u.eng.DebugEval(w)
			} else {
				vals[i] = "—"
			}
		}
		u.post(func() {
			u.dbg.watchVals = vals
			for i, w := range ws {
				if i < len(vals) {
					u.dbg.now["W:"+w] = vals[i]
				}
			}
		})
	}()
}

func (u *UI) onEngineEvent(name string, data interface{}) {
	switch name {
	case "debug:stopped":
		st, ok := data.(core.DebugState)
		if !ok {
			return
		}
		u.dbg.active, u.dbg.paused, u.dbg.frame = true, true, 0
		if u.dbg.now != nil {
			u.dbg.last = u.dbg.now
		}
		u.dbg.now = map[string]string{}
		u.dbg.locals, u.dbg.frames, u.dbg.output = st.Locals, st.Frames, st.Output
		u.dbgOut.SetText(st.Output)
		for _, v := range st.Locals {
			u.dbg.now["L0:"+v.Name] = v.Value
		}
		why := map[string]string{"breakpoint-hit": tr("ブレークポイント"), "end-stepping-range": tr("ステップ"),
			"function-finished": tr("ステップアウト"), "signal-received": tr("シグナル ") + st.Signal}[st.Reason]
		if why == "" {
			why = tr("停止")
		}
		where := fmt.Sprintf("main.cpp:%d  %s", st.Line, st.Func)
		if !st.InMain {
			where = tr("ソース外  ") + st.Func
		}
		u.dbg.status, u.dbg.statusKind = why+"  ·  "+where, "paused"
		if st.Reason == "signal-received" {
			u.dbg.statusKind = "error"
			u.status(tr("実行時エラー: ")+st.Signal, msgBad)
		} else {
			u.status(tr("一時停止中  ")+where, msgNormal)
		}
		if st.InMain {
			u.ed.SetDebugLine(st.Line)
		} else {
			u.ed.SetDebugLine(0)
		}
		u.refreshWatches()
	case "debug:running":
		u.dbg.paused = false
		u.dbg.status, u.dbg.statusKind = tr("実行中…"), "running"
	case "debug:exited":
		ex, _ := data.(core.DebugExit)
		u.dbg.active, u.dbg.paused = false, false
		u.ed.SetDebugLine(0)
		u.dbg.status, u.dbg.statusKind = ex.Message, ""
		u.dbg.output = ex.Output
		u.dbgOut.SetText(ex.Output)
		k := msgNormal
		if ex.ExitCode != 0 && ex.ExitCode != -1 {
			k = msgBad
		}
		u.status(ex.Message, k)
		u.refreshWatches()
	case "debug:log":
		s, _ := data.(string)
		t := u.logText + s
		if len(t) > 200000 {
			t = t[len(t)-200000:]
		}
		u.setLog(t)
	case "pch:status":
		if s, ok := data.(string); ok && !u.busy {
			k := msgNormal
			if strings.HasPrefix(s, "PCH生成失敗") {
				k = msgBad
			}
			u.status(s, k)
		}
	}
}

func (u *UI) varRow(gtx layout.Context, name, val, typ string, changed bool, del *widget.Clickable) layout.Dimensions {
	vc := theme.Fg
	if changed {
		vc = theme.Amber
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 4, Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Max.X = gtx.Dp(150)
						return theme.Label(gtx, u.f.Shaper, u.f.Mono, 12, theme.RGB(0xc9b98f), name)
					}),
					hspace(12),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return theme.WrapLabel(gtx, u.f.Shaper, u.f.Mono, 12, vc, val)
					}),
					hspace(8),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if del != nil {
							return u.button(gtx, del, btnOpt{kind: bkIcon, icon: theme.IconX, h: 18, iconPx: 12, color: theme.Fg3})
						}
						gtx.Constraints.Max.X = gtx.Dp(120)
						return theme.Label(gtx, u.f.Shaper, u.f.Mono, 11, theme.Fg3, shortType(typ))
					}),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return hline(gtx, theme.Line) }),
	)
}

func shortType(t string) string {
	t = strings.ReplaceAll(t, "std::__cxx11::basic_string<char, std::char_traits<char>, std::allocator<char> >", "string")
	for {
		i := strings.Index(t, ", std::allocator<")
		if i < 0 {
			break
		}
		// drop the allocator argument up to its matching '>'
		d, j := 0, i+len(", std::allocator<")
		for ; j < len(t); j++ {
			if t[j] == '<' {
				d++
			} else if t[j] == '>' {
				if d == 0 {
					break
				}
				d--
			}
		}
		t = t[:i] + t[min(j+1, len(t)):]
	}
	t = strings.ReplaceAll(t, "std::", "")
	return strings.ReplaceAll(t, " >", ">")
}

func (u *UI) debugPanel(gtx layout.Context) layout.Dimensions {
	if _, sub := editorChanged(gtx, &u.watchEd); sub {
		if w := strings.TrimSpace(u.watchEd.Text()); w != "" {
			u.S.Watches = append(u.S.Watches, w)
			u.watchEd.SetText("")
			u.stateDirty = true
			u.refreshWatches()
		}
	}
	for len(u.watchDel) < len(u.S.Watches) {
		u.watchDel = append(u.watchDel, widget.Clickable{})
	}
	for i := range u.S.Watches {
		if u.watchDel[i].Clicked(gtx) {
			u.S.Watches = append(u.S.Watches[:i], u.S.Watches[i+1:]...)
			if i < len(u.dbg.watchVals) {
				u.dbg.watchVals = append(u.dbg.watchVals[:i], u.dbg.watchVals[i+1:]...)
			}
			u.stateDirty = true
			break
		}
	}
	for len(u.frameBtns) < len(u.dbg.frames) {
		u.frameBtns = append(u.frameBtns, widget.Clickable{})
	}
	for i, f := range u.dbg.frames {
		if u.frameBtns[i].Clicked(gtx) && u.dbg.paused {
			lv, fl := f.Level, f
			go func() {
				locals, err := u.eng.DebugSelectFrame(lv)
				u.post(func() {
					if err != nil {
						u.status(err.Error(), msgBad)
						return
					}
					u.dbg.frame, u.dbg.locals = lv, locals
					if fl.File == "main.cpp" {
						u.ed.SetDebugLine(fl.Line)
					}
					u.refreshWatches()
				})
			}()
		}
	}
	if u.bDbgInput.Clicked(gtx) {
		u.dbgMenuOpen = !u.dbgMenuOpen
	}
	stale := u.dbg.active && !u.dbg.paused

	return u.panelList(gtx, &u.dbgList, 1, func(gtx layout.Context, _ int) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.caption(gtx, tr("入力"), theme.Fg3) }),
					hspace(10),
					layout.Rigid(u.debugInputSelect),
				)
			}),
			vspace(10),
			layout.Rigid(u.debugStatusBox),
			u.cap(tr("変数")),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if len(u.dbg.locals) == 0 {
					return theme.Label(gtx, u.f.Shaper, u.f.Mono, 12, theme.Fg4, "—")
				}
				var ch []layout.FlexChild
				for _, v := range u.dbg.locals {
					v := v
					key := fmt.Sprintf("L%d:%s", u.dbg.frame, v.Name)
					old, had := u.dbg.last[key]
					changed := had && old != v.Value && u.dbg.frame == 0
					ch = append(ch, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return u.varRow(gtx, v.Name, v.Value, v.Type, changed, nil)
					}))
				}
				return dim(gtx, stale, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, ch...)
				})
			}),
			u.cap(tr("ウォッチ")),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				var ch []layout.FlexChild
				for i, w := range u.S.Watches {
					i, w := i, w
					val := "—"
					if i < len(u.dbg.watchVals) {
						val = u.dbg.watchVals[i]
					}
					old, had := u.dbg.last["W:"+w]
					changed := had && old != val && val != "—"
					ch = append(ch, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return u.varRow(gtx, w, val, "", changed, &u.watchDel[i])
					}))
				}
				ch = append(ch, vspace(6), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return u.field(gtx, &u.watchEd, fieldOpt{hint: tr("+ 式を追加して Enter"), mono: true, size: 12})
				}))
				return dim(gtx, stale, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, ch...)
				})
			}),
			u.cap(tr("コールスタック")),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if len(u.dbg.frames) == 0 {
					return theme.Label(gtx, u.f.Shaper, u.f.Mono, 12, theme.Fg4, "—")
				}
				var ch []layout.FlexChild
				for i, f := range u.dbg.frames {
					i, f := i, f
					ch = append(ch, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return u.frameRow(gtx, &u.frameBtns[i], f, f.Level == u.dbg.frame)
					}))
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, ch...)
			}),
			u.cap(tr("stdout（フラッシュ済みの分）")),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.outBox(gtx, &u.dbgOut, false, theme.Fg) }),
		)
	})
}

// dim draws w at reduced opacity when on is set.
func dim(gtx layout.Context, on bool, w layout.Widget) layout.Dimensions {
	if !on {
		return w(gtx)
	}
	m := op.Record(gtx.Ops)
	d := w(gtx)
	call := m.Stop()
	defer paintOpacity(gtx, 0.4).Pop()
	call.Add(gtx.Ops)
	return d
}

func (u *UI) frameRow(gtx layout.Context, b *widget.Clickable, f core.DebugFrame, sel bool) layout.Dimensions {
	return b.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		w := gtx.Constraints.Max.X
		h := gtx.Dp(24)
		if b.Hovered() {
			theme.Fill(gtx, image.Rect(0, 0, w, h), theme.Bg3)
		}
		if sel {
			theme.Fill(gtx, image.Rect(0, 0, gtx.Dp(2), h), theme.Amber)
		}
		fc := theme.Fg2
		if sel {
			fc = theme.Fg
		}
		loc := f.File
		if f.Line > 0 {
			loc += ":" + strconv.Itoa(f.Line)
		}
		lw := func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.Mono, 11.5, theme.Fg3, loc)
		}
		d := theme.Measure(gtx, lw)
		theme.At(gtx, gtx.Dp(10), (h-d.Size.Y)/2, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = w - d.Size.X - gtx.Dp(30)
			return theme.Label(gtx, u.f.Shaper, u.f.Mono, 12, fc, f.Func)
		})
		theme.At(gtx, w-d.Size.X-gtx.Dp(6), (h-d.Size.Y)/2, lw)
		return layout.Dimensions{Size: image.Pt(w, h)}
	})
}

func (u *UI) debugStatusBox(gtx layout.Context) layout.Dimensions {
	s := u.dbg.status
	if s == "" {
		s = tr("F9 か行番号クリックでブレークポイント、F8 で開始")
	}
	bar, tc := theme.Line2, theme.Fg3
	switch u.dbg.statusKind {
	case "paused":
		bar, tc = theme.Amber, theme.Fg
	case "running":
		bar, tc = theme.AC, theme.Fg2
	case "error":
		bar, tc = theme.WA, theme.Fg
	}
	w := gtx.Constraints.Max.X
	m := op.Record(gtx.Ops)
	d := layout.Inset{Left: 12, Right: 10, Top: 8, Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return theme.WrapLabel(gtx, u.f.Shaper, u.f.Mono, 12, tc, s)
	})
	call := m.Stop()
	r := image.Rect(0, 0, w, d.Size.Y)
	theme.FillRound(gtx, r, gtx.Dp(3), theme.Bg1)
	theme.Fill(gtx, image.Rect(0, 0, gtx.Dp(2), d.Size.Y), bar)
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: r.Max}
}

func (u *UI) debugInputSelect(gtx layout.Context) layout.Dimensions {
	d := u.button(gtx, &u.bDbgInput, btnOpt{kind: bkKey, text: u.debugInputName(), icon: theme.IconChevron, iconRight: true, iconPx: 13, h: 26})
	if !u.dbgMenuOpen {
		return d
	}
	opts := []int{-1}
	for i := range u.S.Tests {
		opts = append(opts, i)
	}
	for len(u.dbgMenu) < len(opts) {
		u.dbgMenu = append(u.dbgMenu, widget.Clickable{})
	}
	for k, o := range opts {
		if u.dbgMenu[k].Clicked(gtx) {
			u.S.DebugInput = o
			u.dbgMenuOpen = false
			u.stateDirty = true
		}
	}
	m := op.Record(gtx.Ops)
	st := op.Offset(image.Pt(0, d.Size.Y+gtx.Dp(4))).Push(gtx.Ops)
	rowH := gtx.Dp(26)
	w := max(d.Size.X, gtx.Dp(220))
	h := rowH*len(opts) + gtx.Dp(8)
	r := image.Rect(0, 0, w, h)
	theme.FillRound(gtx, r.Add(image.Pt(0, gtx.Dp(3))), gtx.Dp(6), color.NRGBA{A: 0x60})
	theme.FillRound(gtx, r, gtx.Dp(5), theme.Bg3)
	theme.StrokeRound(gtx, r, gtx.Dp(5), 1, theme.Line2)
	for k, o := range opts {
		name := tr("カスタム入力（実行タブ）")
		if o >= 0 {
			name = fmt.Sprintf(tr("サンプル %d"), o+1)
		}
		cur := o == u.S.DebugInput || (o == -1 && (u.S.DebugInput < 0 || u.S.DebugInput >= len(u.S.Tests)))
		theme.At(gtx, gtx.Dp(4), gtx.Dp(4)+k*rowH, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints = layout.Exact(image.Pt(w-gtx.Dp(8), rowH))
			c := theme.Fg2
			if cur {
				c = theme.Amber
			}
			return u.button(gtx, &u.dbgMenu[k], btnOpt{text: name, h: 26, color: c, minW: unit.Dp(float32(w-gtx.Dp(8)) / gtx.Metric.PxPerDp)})
		})
	}
	st.Pop()
	op.Defer(gtx.Ops, m.Stop())
	return d
}
