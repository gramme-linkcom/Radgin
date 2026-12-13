package main

import (
	"fmt"
	"image"
	"image/color"
	"strings"

	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"

	"radgin/core"
	"radgin/rich"
	"radgin/theme"
)

// ---------------------------------------------------------------- problem statement

var (
	cMath = theme.RGB(0xe9c98f) // math in statements
	cCode = theme.RGB(0xa3bf8a) // <code> in statements
)

const stSize unit.Sp = 13.5

func (u *UI) problemPanel(gtx layout.Context) layout.Dimensions {
	p := u.S.Problem
	if p == nil {
		return u.panelList(gtx, &u.probList, 1, func(gtx layout.Context, _ int) layout.Dimensions {
			return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg3, tr("上の「問題」欄に abc300a のような問題IDか URL を入れて取得すると、ここに問題文が出ます。"))
		})
	}
	n := 1 + len(p.Statement)
	return u.panelList(gtx, &u.probList, n, func(gtx layout.Context, i int) layout.Dimensions {
		if i == 0 {
			return u.problemHeader(gtx, p)
		}
		return u.stBlock(gtx, p.Statement[i-1], i == 1)
	})
}

func (u *UI) problemHeader(gtx layout.Context, p *Problem) layout.Dimensions {
	var meta []string
	if p.TimeLimitMs > 0 {
		meta = append(meta, fmt.Sprintf(tr("実行時間制限 %g 秒"), float64(p.TimeLimitMs)/1000))
	}
	if p.MemoryMB > 0 {
		meta = append(meta, fmt.Sprintf(tr("メモリ制限 %d MiB"), p.MemoryMB))
	}
	return layout.Inset{Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Start}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return theme.WrapLabel(gtx, u.f.Shaper, u.f.UIBold, 15, theme.Fg, p.Title)
					}),
					hspace(8),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return u.button(gtx, &u.bProbWeb, btnOpt{text: tr("ブラウザ"), icon: theme.IconExt, iconPx: 13, textSz: 12, iconRight: true})
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if len(meta) == 0 {
					return layout.Dimensions{}
				}
				return layout.Inset{Top: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, u.f.Shaper, u.f.UI, 11.5, theme.Fg3, strings.Join(meta, "  ·  "))
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.problemMeta(gtx, p) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if len(p.Statement) > 0 {
					return layout.Dimensions{}
				}
				return layout.Inset{Top: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg3, tr("問題文が保存されていません。もう一度「取得」すると表示されます。"))
				})
			}),
		)
	})
}

func (u *UI) stBlock(gtx layout.Context, b core.Block, first bool) layout.Dimensions {
	switch b.Kind {
	case core.BlHeading:
		top := unit.Dp(18)
		if first {
			top = 8
		}
		return layout.Inset{Top: top, Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, u.f.Shaper, u.f.UIBold, 14, theme.Fg, core.PlainText(b.Spans))
				}),
				vspace(5),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return hline(gtx, theme.Line2) }),
			)
		})
	case core.BlRule:
		return layout.Inset{Top: 10, Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 0)}
		})
	case core.BlPre:
		return layout.Inset{Left: unit.Dp(18 * b.Depth), Top: 2, Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return u.stPre(gtx, b.Spans)
		})
	case core.BlItem:
		return layout.Inset{Left: unit.Dp(18*(b.Depth-1) + 2), Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			mw := gtx.Dp(16)
			if b.Marker != "•" {
				mw = gtx.Dp(22)
			}
			return layout.Flex{}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					d := theme.Label(gtx, u.f.Shaper, u.f.UI, stSize, theme.Fg3, b.Marker)
					return layout.Dimensions{Size: image.Pt(mw, d.Size.Y)}
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return u.stText(gtx, b.Spans, false)
				}),
			)
		})
	}
	return layout.Inset{Bottom: 9}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return u.stText(gtx, b.Spans, false)
	})
}

func (u *UI) stPre(gtx layout.Context, sp []core.Span) layout.Dimensions {
	w := gtx.Constraints.Max.X
	m := op.Record(gtx.Ops)
	d := layout.Inset{Left: 10, Right: 10, Top: 7, Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if len(sp) == 0 {
			return theme.Label(gtx, u.f.Shaper, u.f.Mono, 12.5, theme.Fg4, tr("（空）"))
		}
		return u.stText(gtx, sp, true)
	})
	call := m.Stop()
	r := image.Rect(0, 0, w, d.Size.Y)
	theme.FillRound(gtx, r, gtx.Dp(4), theme.Bg1)
	theme.StrokeRound(gtx, r, gtx.Dp(4), 1, theme.Line)
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: r.Max}
}

// stText draws a run of statement spans with wrapping.
func (u *UI) stText(gtx layout.Context, sp []core.Span, pre bool) layout.Dimensions {
	size := stSize
	if pre {
		size = 12.5
	}
	styles := make([]rich.SpanStyle, 0, len(sp))
	for _, s := range sp {
		st := rich.SpanStyle{Font: u.f.UI, Size: size, Color: theme.Fg, Content: s.Text}
		switch s.Kind {
		case core.SpMath:
			st.Color = cMath
		case core.SpCode:
			st.Font, st.Color, st.Size = u.f.Mono, cCode, size-0.5
		case core.SpBold:
			st.Font = u.f.UIBold
		}
		if pre {
			st.Font = u.f.Mono
			if s.Kind == core.SpText {
				st.Color = theme.Fg
			}
		}
		switch s.Script {
		case 1:
			st.Size, st.Rise = size*0.72, 6
		case -1:
			st.Size, st.Rise = size*0.72, -3
		}
		styles = append(styles, st)
	}
	gtx.Constraints.Min = image.Point{}
	// Hard line breaks are laid out as separate paragraphs: the span layout
	// counts a trailing newline as an extra line.
	var lines [][]rich.SpanStyle
	cur := []rich.SpanStyle{}
	for _, st := range styles {
		parts := strings.Split(st.Content, "\n")
		for k, p := range parts {
			if k > 0 {
				lines = append(lines, cur)
				cur = []rich.SpanStyle{}
			}
			if p != "" {
				s := st
				s.Content = p
				cur = append(cur, s)
			}
		}
	}
	lines = append(lines, cur)
	children := make([]layout.FlexChild, len(lines))
	for i, ln := range lines {
		if len(ln) == 0 {
			ln = []rich.SpanStyle{{Font: u.f.UI, Size: size, Content: " "}}
		}
		children[i] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			t := rich.Text(u.f.Shaper, ln...)
			t.LineHeightScale = 1.5
			if pre {
				t.LineHeightScale = 1.3
				t.WrapPolicy = rich.WrapGraphemes
			}
			return t.Layout(gtx, nil)
		})
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

// ---------------------------------------------------------------- contest problem picker

const pickRows = 12

// taskPicker draws the problem list of a contest under the fetch box
// (w×h), right-aligned with it.
func (u *UI) taskPicker(gtx layout.Context, w, h int) {
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &u.pickAway, Kinds: pointer.Press})
		if !ok {
			break
		}
		if _, ok := ev.(pointer.Event); ok {
			u.pickOpen = false
		}
	}
	if !u.pickOpen || len(u.tasks) == 0 {
		return
	}
	for len(u.taskBtns) < len(u.tasks) {
		u.taskBtns = append(u.taskBtns, widget.Clickable{})
	}
	for i := range u.tasks {
		if u.taskBtns[i].Clicked(gtx) {
			u.pickTask(u.tasks[i])
			return
		}
	}
	rowH := gtx.Dp(30)
	pad := gtx.Dp(4)
	mw := max(w, gtx.Dp(380))
	n := min(len(u.tasks), pickRows)
	mh := rowH*n + pad*2 + gtx.Dp(22)

	m := op.Record(gtx.Ops)
	// presses anywhere else close the list
	big := image.Rect(-1<<14, -1<<14, 1<<14, 1<<14)
	st := clip.Rect(big).Push(gtx.Ops)
	event.Op(gtx.Ops, &u.pickAway)
	st.Pop()

	off := op.Offset(image.Pt(w-mw, h+gtx.Dp(4))).Push(gtx.Ops)
	r := image.Rect(0, 0, mw, mh)
	u.block.layout(gtx, r)
	theme.FillRound(gtx, r.Add(image.Pt(0, gtx.Dp(3))), gtx.Dp(6), color.NRGBA{A: 0x60})
	theme.FillRound(gtx, r, gtx.Dp(5), theme.Bg3)
	theme.StrokeRound(gtx, r, gtx.Dp(5), 1, theme.Line2)
	theme.At(gtx, gtx.Dp(12), gtx.Dp(7), func(gtx layout.Context) layout.Dimensions {
		return u.caption(gtx, trf("%s の問題", u.taskContest), theme.Fg3)
	})
	theme.At(gtx, pad, pad+gtx.Dp(22), func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints = layout.Exact(image.Pt(mw-pad*2, rowH*n))
		return u.pickList.Layout(gtx, len(u.tasks), func(gtx layout.Context, i int) layout.Dimensions {
			return u.taskRow(gtx, i, rowH)
		})
	})
	off.Pop()
	op.Defer(gtx.Ops, m.Stop())
}

func (u *UI) taskRow(gtx layout.Context, i, rowH int) layout.Dimensions {
	t := u.tasks[i]
	cur := u.S.Problem != nil && u.S.Problem.URL == t.URL
	c := &u.taskBtns[i]
	return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		sz := image.Pt(gtx.Constraints.Max.X, rowH)
		if c.Hovered() {
			theme.FillRound(gtx, image.Rectangle{Max: sz}, gtx.Dp(4), theme.Bg4)
		}
		pointer.CursorPointer.Add(gtx.Ops)
		lc := theme.Amber
		tc := theme.Fg
		if cur {
			tc = theme.Amber
		}
		gtx.Constraints = layout.Exact(sz)
		layout.Inset{Left: 8, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					d := centerY(gtx, rowH, func(gtx layout.Context) layout.Dimensions {
						return theme.Label(gtx, u.f.Shaper, u.f.Mono, 12.5, lc, t.Label)
					})
					return layout.Dimensions{Size: image.Pt(max(d.Size.X+gtx.Dp(10), gtx.Dp(30)), rowH)}
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					fw := gtx.Constraints.Max.X
					gtx.Constraints.Max.X = max(0, fw-gtx.Dp(10))
					centerY(gtx, rowH, func(gtx layout.Context) layout.Dimensions {
						return theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, tc, t.Title)
					})
					return layout.Dimensions{Size: image.Pt(fw, rowH)}
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					s, col := "", theme.Fg3
					switch u.savedTasks[t.URL] {
					case markNone:
						return layout.Dimensions{}
					case markAC:
						s, col = "✓ AC", theme.AC
					default:
						s = tr("● コードあり")
					}
					return centerY(gtx, rowH, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return theme.Label(gtx, u.f.Shaper, u.f.UI, 11, col, s)
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					meta := strings.TrimSpace(t.TimeLimit + "  " + t.Memory)
					return centerY(gtx, rowH, func(gtx layout.Context) layout.Dimensions {
						return theme.Label(gtx, u.f.Shaper, u.f.UI, 11, theme.Fg3, meta)
					})
				}),
			)
		})
		return layout.Dimensions{Size: sz}
	})
}

// centerY draws w vertically centred in a row of height h.
func centerY(gtx layout.Context, h int, w layout.Widget) layout.Dimensions {
	gtx.Constraints.Min = image.Point{}
	d := theme.Measure(gtx, w)
	theme.At(gtx, 0, (h-d.Size.Y)/2, w)
	return layout.Dimensions{Size: image.Pt(d.Size.X, h)}
}
