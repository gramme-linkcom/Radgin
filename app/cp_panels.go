package main

import (
	"fmt"
	"image"
	"image/color"
	"strconv"
	"strings"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"

	"radgin/core"
	"radgin/theme"
)

// ---------------------------------------------------------------- helpers

func (u *UI) panelList(gtx layout.Context, l *layout.List, n int, el layout.ListElement) layout.Dimensions {
	size := gtx.Constraints.Max
	d := l.Layout(gtx, n, func(gtx layout.Context, i int) layout.Dimensions {
		top, bottom := unit.Dp(0), unit.Dp(0)
		if i == 0 {
			top = 12
		}
		if i == n-1 {
			bottom = 24
		}
		return layout.Inset{Left: 14, Right: 14, Top: top, Bottom: bottom}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return el(gtx, i)
		})
	})
	scrollIndicator(gtx, l, size)
	return d
}

func (u *UI) cap(s string) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: 12, Bottom: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return u.caption(gtx, s, theme.Fg3)
		})
	})
}

// outBox shows selectable monospace output.
func (u *UI) outBox(gtx layout.Context, sel *widget.Selectable, flat bool, col color.NRGBA) layout.Dimensions {
	w := gtx.Constraints.Max.X
	m := op.Record(gtx.Ops)
	d := layout.Inset{Left: 9, Right: 9, Top: 6, Bottom: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Point{}
		if sel.Text() == "" {
			return theme.Label(gtx, u.f.Shaper, u.f.Mono, 12.5, theme.Fg4, "—")
		}
		return sel.Layout(gtx, u.f.Shaper, u.f.Mono, 12.5, theme.Material(gtx, col), theme.Material(gtx, theme.RGB(0x3b3a36)))
	})
	call := m.Stop()
	r := image.Rect(0, 0, w, d.Size.Y)
	if !flat {
		theme.FillRound(gtx, r, gtx.Dp(4), theme.Bg1)
		theme.StrokeRound(gtx, r, gtx.Dp(4), 1, theme.Line)
	}
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: r.Max}
}

func fields(s string) string { return strings.Join(strings.Fields(s), " ") }

// diffView shows actual and expected output side by side, line against
// line, with the lines that differ marked.
func (u *UI) diffView(gtx layout.Context, actual, expected string) layout.Dimensions {
	split := func(s string) []string {
		s = strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), " \n\r\t")
		if s == "" {
			return nil
		}
		return strings.Split(s, "\n")
	}
	a, e := split(actual), split(expected)
	n := max(len(a), len(e))
	const maxRows = 300
	firstBad := -1
	for i := 0; i < n; i++ {
		if i >= len(a) || i >= len(e) || fields(a[i]) != fields(e[i]) {
			firstBad = i
			break
		}
	}
	cell := func(gtx layout.Context, s string, ok bool, col color.NRGBA) layout.Dimensions {
		return layout.Inset{Left: 9, Right: 6, Top: 1, Bottom: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min = image.Point{}
			if !ok {
				return theme.Label(gtx, u.f.Shaper, u.f.UI, 11, theme.Fg3, tr("（なし）"))
			}
			if s == "" {
				s = " "
			}
			return theme.WrapLabel(gtx, u.f.Shaper, u.f.Mono, 12.5, col, s)
		})
	}
	// row lays out two equal-width cells with a shared height.
	row := func(gtx layout.Context, l, r func(gtx layout.Context) layout.Dimensions, bg color.NRGBA, mark bool) layout.Dimensions {
		w := gtx.Constraints.Max.X
		half := (w - 1) / 2
		g := gtx
		g.Constraints = layout.Constraints{Max: image.Pt(half, gtx.Constraints.Max.Y)}
		m1 := op.Record(gtx.Ops)
		d1 := l(g)
		c1 := m1.Stop()
		m2 := op.Record(gtx.Ops)
		d2 := r(g)
		c2 := m2.Stop()
		h := max(d1.Size.Y, d2.Size.Y)
		if bg.A > 0 {
			theme.Fill(gtx, image.Rect(0, 0, w, h), bg)
		}
		if mark {
			theme.Fill(gtx, image.Rect(0, 0, gtx.Dp(2), h), theme.WA)
		}
		c1.Add(gtx.Ops)
		theme.Fill(gtx, image.Rect(half, 0, half+1, h), theme.Line)
		st := op.Offset(image.Pt(half+1, 0)).Push(gtx.Ops)
		c2.Add(gtx.Ops)
		st.Pop()
		return layout.Dimensions{Size: image.Pt(w, h)}
	}
	var ch []layout.FlexChild
	ch = append(ch, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		title := func(s string) layout.Widget {
			return func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: 9, Bottom: 3}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, u.f.Shaper, u.f.UI, 10.5, theme.Fg3, s)
				})
			}
		}
		return row(gtx, title(tr("実際の出力")), title(tr("期待出力")), color.NRGBA{}, false)
	}))
	for i := 0; i < min(n, maxRows); i++ {
		i := i
		hasA, hasE := i < len(a), i < len(e)
		var la, le string
		if hasA {
			la = a[i]
		}
		if hasE {
			le = e[i]
		}
		bad := !hasA || !hasE || fields(la) != fields(le)
		ch = append(ch, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			bg, ca, ce := color.NRGBA{}, theme.Fg, theme.Fg2
			if bad {
				bg, ca, ce = theme.Alpha(theme.WA, 0x29), theme.Fg, theme.AC
			}
			return row(gtx,
				func(gtx layout.Context) layout.Dimensions { return cell(gtx, la, hasA, ca) },
				func(gtx layout.Context) layout.Dimensions { return cell(gtx, le, hasE, ce) },
				bg, bad)
		}))
	}
	note := ""
	switch {
	case n > maxRows:
		note = fmt.Sprintf(tr("先頭 %d 行だけ表示しています"), maxRows)
	case firstBad >= 0 && len(a) != len(e):
		note = fmt.Sprintf(tr("%d 行目から違います（行数: 出力 %d / 期待 %d）"), firstBad+1, len(a), len(e))
	case firstBad >= 0:
		note = fmt.Sprintf(tr("%d 行目から違います"), firstBad+1)
	}
	if note != "" {
		ch = append(ch, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: 9, Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.UI, 11.5, theme.WA, note)
			})
		}))
	}
	return layout.Inset{Top: 3, Bottom: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, ch...)
	})
}

func (u *UI) testSummary() (string, color.NRGBA) {
	done, ac := 0, 0
	worst := ""
	rank := map[string]int{"CE": 5, "RE": 4, "TLE": 3, "WA": 2, "OK": 1, "AC": 0}
	for _, c := range u.cards {
		v := ""
		switch {
		case c.ce:
			v = "CE"
		case c.res != nil:
			v = c.res.Verdict
		default:
			continue
		}
		done++
		if v == "AC" {
			ac++
		}
		if worst == "" || rank[v] > rank[worst] {
			worst = v
		}
	}
	if done == 0 {
		return "", theme.Fg3
	}
	return fmt.Sprintf("%d/%d", ac, len(u.cards)), theme.VerdictColor(worst)
}

// ---------------------------------------------------------------- tests

func (u *UI) testsPanel(gtx layout.Context) layout.Dimensions {
	var after func()
	if u.bAddTest.Clicked(gtx) {
		u.syncTests()
		u.S.Tests = append(u.S.Tests, core.TestCase{})
		u.cards = append(u.cards, &testCard{})
		u.stateDirty = true
	}
	if u.bClearTests.Clicked(gtx) && len(u.cards) > 0 {
		u.askConfirm(tr("すべてのテストケースを削除しますか？"), func() {
			u.S.Tests, u.cards = nil, nil
			u.stateDirty = true
		})
	}
	n := len(u.cards) + 1
	d := u.panelList(gtx, &u.testList, n, func(gtx layout.Context, i int) layout.Dimensions {
		if i == len(u.cards) {
			return u.testsFooter(gtx)
		}
		return layout.Inset{Bottom: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return u.card(gtx, i, &after)
		})
	})
	if after != nil {
		after()
	}
	return d
}

func (u *UI) testsFooter(gtx layout.Context) layout.Dimensions {
	var ch []layout.FlexChild
	if len(u.cards) == 0 {
		ch = append(ch, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 6, Bottom: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg3,
					tr("ケースがありません。上の「問題」に abc300a のようなIDかURLを入れて取得するか、手で追加します。"))
			})
		}))
	}
	ch = append(ch, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.button(gtx, &u.bAddTest, btnOpt{text: tr("+ ケース追加")})
			}),
			hspace(4),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.button(gtx, &u.bClearTests, btnOpt{text: tr("すべて削除"), subtle: true, off: len(u.cards) == 0})
			}),
		)
	}))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, ch...)
}

func (u *UI) card(gtx layout.Context, i int, after *func()) layout.Dimensions {
	c := u.cards[i]
	if ch, _ := editorChanged(gtx, &c.in); ch && i < len(u.S.Tests) {
		u.S.Tests[i].Input = c.in.Text()
		u.stateDirty = true
	}
	if ch, _ := editorChanged(gtx, &c.exp); ch && i < len(u.S.Tests) {
		u.S.Tests[i].Expected = c.exp.Text()
		u.stateDirty = true
	}
	if c.bRun.Clicked(gtx) {
		*after = func() { u.runTests([]int{i}) }
	}
	if c.bDbg.Clicked(gtx) {
		in := c.in.Text()
		*after = func() { u.startDebug(&in) }
	}
	if c.bDel.Clicked(gtx) {
		*after = func() {
			u.syncTests()
			u.S.Tests = append(u.S.Tests[:i], u.S.Tests[i+1:]...)
			u.cards = append(u.cards[:i], u.cards[i+1:]...)
			u.stateDirty = true
		}
	}

	verdict, vcol := "", theme.Fg3
	switch {
	case c.running:
		verdict = "…"
	case c.ce:
		verdict, vcol = "CE", theme.CE
	case c.res != nil:
		verdict, vcol = c.res.Verdict, theme.VerdictColor(c.res.Verdict)
	}
	w := gtx.Constraints.Max.X
	gtx.Constraints.Min.X = w

	m := op.Record(gtx.Ops)
	dims := layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		// head
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			h := gtx.Dp(34)
			gtx.Constraints.Min.Y, gtx.Constraints.Max.Y = h, h
			return layout.Inset{Left: 14, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				mid := func(w layout.Widget) layout.FlexChild {
					return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						d := theme.Measure(gtx, w)
						theme.At(gtx, 0, (h-d.Size.Y)/2, w)
						return layout.Dimensions{Size: image.Pt(d.Size.X, h)}
					})
				}
				ib := func(b *widget.Clickable, ic theme.Icon) layout.FlexChild {
					return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Top: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return u.button(gtx, b, btnOpt{kind: bkIcon, icon: ic, h: 24, iconPx: 14, color: theme.Fg3, off: u.dbg.active && b != &c.bDel})
						})
					})
				}
				ch := []layout.FlexChild{
					mid(func(gtx layout.Context) layout.Dimensions {
						return theme.Label(gtx, u.f.Shaper, u.f.Mono, 12, theme.Fg2, strconv.Itoa(i+1))
					}),
					hspace(12),
				}
				if verdict != "" {
					ch = append(ch, mid(func(gtx layout.Context) layout.Dimensions {
						return theme.Label(gtx, u.f.Shaper, u.f.Mono, 12, vcol, verdict)
					}), hspace(10))
				}
				if c.res != nil && !c.running {
					ch = append(ch, mid(func(gtx layout.Context) layout.Dimensions {
						s, over := u.usage(&c.res.RunResult)
						col := theme.Fg3
						if over {
							s, col = s+" MLE?", theme.WA
						}
						return theme.Label(gtx, u.f.Shaper, u.f.Mono, 11, col, s)
					}))
				}
				ch = append(ch, layout.Flexed(1, layout.Spacer{}.Layout), ib(&c.bRun, theme.IconRun), ib(&c.bDbg, theme.IconBug), ib(&c.bDel, theme.IconX))
				return layout.Flex{}.Layout(gtx, ch...)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return hline(gtx, theme.Line) }),
		// body: input | expected
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			col := func(title string, ed *widget.Editor) layout.Widget {
				return func(gtx layout.Context) layout.Dimensions {
					m := op.Record(gtx.Ops)
					d := layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Left: 9, Top: 6, Bottom: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return theme.Label(gtx, u.f.Shaper, u.f.UI, 10.5, theme.Fg3, title)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return u.field(gtx, ed, fieldOpt{mono: true, flat: true, minLines: 3, maxLines: 12, padX: 9, padY: 4})
						}),
					)
					call := m.Stop()
					theme.Fill(gtx, image.Rectangle{Max: d.Size}, theme.Bg1)
					call.Add(gtx.Ops)
					return d
				}
			}
			// equal-height columns
			half := (gtx.Constraints.Max.X - 1) / 2
			g := gtx
			g.Constraints = layout.Constraints{Min: image.Pt(half, 0), Max: image.Pt(half, gtx.Constraints.Max.Y)}
			m1 := op.Record(gtx.Ops)
			d1 := col(tr("入力"), &c.in)(g)
			c1 := m1.Stop()
			m2 := op.Record(gtx.Ops)
			d2 := col(tr("期待出力"), &c.exp)(g)
			c2 := m2.Stop()
			h := max(d1.Size.Y, d2.Size.Y)
			theme.Fill(gtx, image.Rect(0, 0, gtx.Constraints.Max.X, h), theme.Bg1)
			c1.Add(gtx.Ops)
			theme.Fill(gtx, image.Rect(half, 0, half+1, h), theme.Line)
			st := op.Offset(image.Pt(half+1, 0)).Push(gtx.Ops)
			c2.Add(gtx.Ops)
			st.Pop()
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
		}),
		// result
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if c.res == nil || c.running {
				return layout.Dimensions{}
			}
			r := c.res
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return hline(gtx, theme.Line) }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: 9, Top: 6, Bottom: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return theme.Label(gtx, u.f.Shaper, u.f.UI, 10.5, theme.Fg3, tr("出力"))
							}),
							hspace(10),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return theme.Label(gtx, u.f.Shaper, u.f.UI, 10.5, theme.Fg2, r.Message)
							}),
						)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if r.Verdict == "WA" {
						return u.diffView(gtx, r.Stdout, c.exp.Text())
					}
					return u.outBox(gtx, &c.out, true, theme.Fg)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if c.fracFor != r {
						c.fracFor = r
						code := u.ed.Text()
						c.frac = ""
						if s := fracSummary(r.Stdout, code); s != "" {
							c.frac = tr("出力 — ") + s
						}
						if s := fracSummary(c.exp.Text(), code); s != "" && r.Verdict != "AC" {
							c.frac = strings.TrimSpace(c.frac + tr("\n期待 — ") + s)
						}
					}
					if c.frac == "" {
						return layout.Dimensions{}
					}
					return layout.Inset{Left: 9, Right: 9, Top: 2, Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return theme.WrapLabel(gtx, u.f.Shaper, u.f.Mono, 11, theme.Amber, c.frac)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if r.Stderr == "" {
						return layout.Dimensions{}
					}
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Left: 9}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return theme.Label(gtx, u.f.Shaper, u.f.UI, 10.5, theme.Fg3, "stderr")
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.outBox(gtx, &c.errOut, true, theme.RGB(0xd99a86)) }),
					)
				}),
			)
		}),
	)
	call := m.Stop()
	r := image.Rect(0, 0, w, dims.Size.Y)
	rad := gtx.Dp(5)
	st := clip.UniformRRect(r, rad).Push(gtx.Ops)
	theme.Fill(gtx, r, theme.Bg2)
	call.Add(gtx.Ops)
	bar := theme.Line2
	if verdict != "" && verdict != "…" {
		bar = vcol
	}
	theme.Fill(gtx, image.Rect(0, 0, gtx.Dp(2), dims.Size.Y), bar)
	st.Pop()
	theme.StrokeRound(gtx, r, rad, 1, theme.Line)
	return layout.Dimensions{Size: r.Max}
}

// ---------------------------------------------------------------- run

func (u *UI) runPanel(gtx layout.Context) layout.Dimensions {
	if ch, _ := editorChanged(gtx, &u.runIn); ch {
		u.stateDirty = true
	}
	return u.panelList(gtx, &u.runList, 1, func(gtx layout.Context, _ int) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return u.caption(gtx, "stdin", theme.Fg3) })
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.field(gtx, &u.runIn, fieldOpt{mono: true, minLines: 7, maxLines: 16, padX: 9, padY: 6})
			}),
			vspace(10),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return u.button(gtx, &u.bRun2, btnOpt{kind: bkKey, text: tr("実行"), kbd: "F6", off: u.dbg.active || u.busy})
					}),
					hspace(12),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						r := u.runRes
						if r == nil {
							return layout.Dimensions{}
						}
						st := r.Status
						return layout.Flex{}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return theme.Label(gtx, u.f.Shaper, u.f.Mono, 12, theme.VerdictColor(st), st)
							}),
							hspace(10),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								s, over := u.usage(r)
								col := theme.Fg2
								if over {
									s, col = s+" MLE?", theme.WA
								}
								return theme.Label(gtx, u.f.Shaper, u.f.Mono, 12, col, s)
							}),
							hspace(10),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg2, r.Message)
							}),
						)
					}),
				)
			}),
			u.cap("stdout"),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.outBox(gtx, &u.runOut, false, theme.Fg) }),
			u.cap("stderr"),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.outBox(gtx, &u.runErr, false, theme.RGB(0xd99a86))
			}),
		)
	})
}

// ---------------------------------------------------------------- log

func (u *UI) logPanel(gtx layout.Context) layout.Dimensions {
	return u.panelList(gtx, &u.logList, 1, func(gtx layout.Context, _ int) layout.Dimensions {
		if u.logText == "" {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg3, tr("コンパイラとデバッガの出力がここに出ます。"))
		}
		return u.logSel.Layout(gtx, u.f.Shaper, u.f.Mono, 12, theme.Material(gtx, theme.Fg2), theme.Material(gtx, theme.RGB(0x3b3a36)))
	})
}
