package main

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"math/rand"
	"strconv"
	"strings"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"

	"radgin/core"
	"radgin/editor"
	"radgin/theme"
)

// ---------------------------------------------------------------- stress test

const genTemplate = `#include <bits/stdc++.h>
using namespace std;

// ランダムな入力を 1 つ出力する。argv[1] がシード
int main(int argc, char* argv[]) {
    mt19937 rng(atoi(argv[1]));
    auto rnd = [&](int l, int r) { return uniform_int_distribution<int>(l, r)(rng); };

    int n = rnd(1, 5);
    cout << n << "\n";
    for (int i = 0; i < n; i++) cout << rnd(1, 10) << " \n"[i == n - 1];
}
`

const bruteTemplate = `#include <bits/stdc++.h>
using namespace std;

// 遅くても確実に正しい解（全探索など）
int main() {
    $0
}
`

type stressUI struct {
	gen, brute *editor.CodeEditor
	which      int // 0: generator, 1: brute force
	subBtns    [2]widget.Clickable
	count      widget.Editor
	bStart     widget.Clickable
	bAdd       widget.Clickable
	bReset     widget.Clickable

	running bool
	base    int // seed of the first case
	cancel  context.CancelFunc
	passed  int
	total   int
	res     *core.StressResult

	in, errOut widget.Selectable
	list       layout.List
}

func (u *UI) initStress() {
	s := &u.st
	mk := func(text, def string) *editor.CodeEditor {
		e := editor.NewCodeEditor(u.f)
		e.FontSize = unit.Sp(max(u.cfg.FontSize-1, 10))
		e.NoBreakpoints = true
		if text == "" {
			text = def
		}
		e.SetText(text)
		e.OnChange = func() { u.stateDirty = true }
		return e
	}
	s.gen = mk(u.S.StressGen, genTemplate)
	s.brute = mk(u.S.StressBrute, bruteTemplate)
	s.count.SingleLine = true
	s.count.Filter = "0123456789"
	n := u.S.StressCount
	if n <= 0 {
		n = 1000
	}
	s.count.SetText(strconv.Itoa(n))
	s.list.Axis = layout.Vertical
}

func (u *UI) persistStress() {
	u.S.StressGen = u.st.gen.Text()
	u.S.StressBrute = u.st.brute.Text()
	u.S.StressCount, _ = strconv.Atoi(u.st.count.Text())
}

func (u *UI) startStress() {
	s := &u.st
	if s.running {
		if s.cancel != nil {
			s.cancel()
		}
		return
	}
	if u.busy || u.dbg.active {
		return
	}
	n, _ := strconv.Atoi(strings.TrimSpace(s.count.Text()))
	if n <= 0 {
		n = 1000
		s.count.SetText("1000")
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.running, s.cancel, s.passed, s.total, s.res = true, cancel, 0, n, nil
	u.busy = true
	u.status(tr("ストレステスト: コンパイル中…"), msgNormal)
	main, brute, gen := u.ed.Text(), s.brute.Text(), s.gen.Text()
	base := rand.Intn(1_000_000) * 1000
	s.base = base
	go func() {
		r := u.eng.Stress(ctx, main, brute, gen, n, base, func(p int) {
			u.post(func() { s.passed = p })
		})
		u.post(func() {
			s.running, s.cancel, s.res, s.passed = false, nil, &r, r.Iterations
			u.busy = false
			switch {
			case r.CompileOf != "":
				name := map[string]string{"main": tr("解答"), "brute": tr("愚直解"), "gen": tr("生成プログラム")}[r.CompileOf]
				if r.CompileOf == "main" {
					u.applyCompile(r.Compile)
				} else {
					u.setLog(trf("%s のコンパイルエラー:\n\n", name) + r.Compile.Output)
					u.tab = tabLog
				}
				u.status(trf("%sのコンパイルエラー", name), msgBad)
			case r.Fail != nil:
				s.in.SetText(r.Fail.Input)
				s.errOut.SetText(r.Fail.Stderr)
				s.list.Position = layout.Position{}
				u.status(fmt.Sprintf(tr("ストレステスト: %d 件目で %s"), r.Fail.Seed-base+1, r.Fail.Kind), msgBad)
			case r.Canceled:
				u.status(fmt.Sprintf(tr("ストレステストを止めました（%d 件 OK）"), r.Iterations), msgNormal)
			default:
				u.status(fmt.Sprintf(tr("ストレステスト: %d 件すべて一致"), r.Iterations), msgGood)
			}
		})
	}()
	u.status(tr("ストレステスト実行中…"), msgNormal)
}

// addStressCase turns the failing input into a test case, with the brute
// force output as the expected answer.
func (u *UI) addStressCase() {
	f := u.st.res.Fail
	u.syncTests()
	u.S.Tests = append(u.S.Tests, core.TestCase{Input: f.Input, Expected: f.Want})
	u.rebuildCards()
	u.stateDirty = true
	u.status(fmt.Sprintf(tr("テストケース %d として追加しました"), len(u.S.Tests)), msgNormal)
}

func (u *UI) stressPanel(gtx layout.Context) layout.Dimensions {
	s := &u.st
	if s.bStart.Clicked(gtx) {
		u.startStress()
	}
	if s.bAdd.Clicked(gtx) && s.res != nil && s.res.Fail != nil && s.res.Fail.Kind != "GEN" && s.res.Fail.Kind != "BRUTE" {
		u.addStressCase()
	}
	for i := range s.subBtns {
		if s.subBtns[i].Clicked(gtx) {
			s.which = i
		}
	}
	if s.bReset.Clicked(gtx) {
		e, t, name := s.gen, genTemplate, tr("生成プログラム")
		if s.which == 1 {
			e, t, name = s.brute, bruteTemplate, tr("愚直解")
		}
		u.askConfirm(trf("%sをテンプレートに戻しますか？", name), func() { e.SetText(t); u.stateDirty = true })
	}
	if ch, _ := editorChanged(gtx, &s.count); ch {
		u.stateDirty = true
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: 14, Right: 14, Top: 12, Bottom: 10}.Layout(gtx, u.stressControls)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if s.res == nil || (s.res.Fail == nil) {
				return layout.Dimensions{}
			}
			gtx.Constraints.Max.Y = gtx.Constraints.Max.Y * 55 / 100
			return u.panelList(gtx, &s.list, 1, func(gtx layout.Context, _ int) layout.Dimensions {
				return u.stressFailView(gtx, s.res.Fail)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return hline(gtx, theme.Line) }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: 10, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return u.button(gtx, &s.subBtns[0], btnOpt{kind: bkTab, text: tr("生成プログラム"), active: s.which == 0, h: 32})
					}),
					hspace(16),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return u.button(gtx, &s.subBtns[1], btnOpt{kind: bkTab, text: tr("愚直解"), active: s.which == 1, h: 32})
					}),
					layout.Flexed(1, layout.Spacer{}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return u.button(gtx, &s.bReset, btnOpt{text: tr("テンプレートに戻す"), textSz: 11.5, h: 24, subtle: true})
					}),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return hline(gtx, theme.Line) }),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if s.which == 1 {
				return s.brute.Layout(gtx)
			}
			return s.gen.Layout(gtx)
		}),
	)
}

func (u *UI) stressControls(gtx layout.Context) layout.Dimensions {
	s := &u.st
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					o := btnOpt{kind: bkSolid, text: tr("開始"), off: !s.running && (u.busy || u.dbg.active)}
					if s.running {
						o = btnOpt{kind: bkKey, text: tr("停止"), color: theme.WA}
					}
					return u.button(gtx, &s.bStart, o)
				}),
				hspace(12),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return centerY(gtx, gtx.Dp(28), func(gtx layout.Context) layout.Dimensions {
						return u.caption(gtx, tr("回数"), theme.Fg3)
					})
				}),
				hspace(6),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(72), gtx.Dp(28)))
					return u.field(gtx, &s.count, fieldOpt{mono: true, padX: 8, padY: 6})
				}),
				hspace(12),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					txt, c := u.stressStatus()
					return centerY(gtx, gtx.Dp(28), func(gtx layout.Context) layout.Dimensions {
						return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, c, txt)
					})
				}),
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if s.running || s.res != nil {
				return u.stressBar(gtx)
			}
			return layout.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, 11.5, theme.Fg3,
					tr("生成プログラムが作ったランダムな入力で、エディタの解答と愚直解の出力を比べます。違いが出たらその入力を表示します。"))
			})
		}),
	)
}

func (u *UI) stressStatus() (string, color.NRGBA) {
	s := &u.st
	switch {
	case s.running:
		return fmt.Sprintf(tr("%d / %d 件 一致"), s.passed, s.total), theme.Fg2
	case s.res == nil:
		return "", theme.Fg3
	case s.res.CompileOf != "":
		return tr("コンパイルエラー（ログを見てください）"), theme.WA
	case s.res.Fail != nil:
		return fmt.Sprintf(tr("%d 件目で不一致"), s.res.Fail.Seed-s.base+1), theme.WA
	case s.res.Canceled:
		return fmt.Sprintf(tr("停止（%d 件 一致）"), s.res.Iterations), theme.Fg2
	}
	return fmt.Sprintf(tr("%d 件すべて一致"), s.res.Iterations), theme.AC
}

func (u *UI) stressBar(gtx layout.Context) layout.Dimensions {
	s := &u.st
	w, h := gtx.Constraints.Max.X, gtx.Dp(3)
	top := gtx.Dp(10)
	theme.FillRound(gtx, image.Rect(0, top, w, top+h), h/2, theme.Bg4)
	frac := 0.0
	if s.total > 0 {
		frac = float64(s.passed) / float64(s.total)
	}
	c := theme.Amber
	if !s.running && s.res != nil {
		switch {
		case s.res.Fail != nil || s.res.CompileOf != "":
			c = theme.WA
		case !s.res.Canceled:
			c, frac = theme.AC, 1
		}
	}
	if fw := int(float64(w) * min(frac, 1)); fw > 0 {
		theme.FillRound(gtx, image.Rect(0, top, fw, top+h), h/2, c)
	}
	return layout.Dimensions{Size: image.Pt(w, top+h)}
}

func (u *UI) stressFailView(gtx layout.Context, f *core.StressFail) layout.Dimensions {
	s := &u.st
	canAdd := f.Kind != "GEN" && f.Kind != "BRUTE"
	ch := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, u.f.Shaper, u.f.Mono, 13, theme.VerdictColor(f.Kind), f.Kind)
				}),
				hspace(10),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg2, fmt.Sprintf(tr("%s · シード %d"), f.Message, f.Seed))
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if !canAdd {
						return layout.Dimensions{}
					}
					return u.button(gtx, &s.bAdd, btnOpt{kind: bkKey, text: tr("テストケースに追加"), textSz: 12})
				}),
			)
		}),
	}
	if f.Input != "" {
		ch = append(ch, u.cap(tr("入力")),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.outBox(gtx, &s.in, false, theme.Fg) }))
	}
	if canAdd {
		ch = append(ch,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							u.cap(tr("あなたの出力")),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return u.boxed(gtx, func(gtx layout.Context) layout.Dimensions { return u.diffView(gtx, f.Got, f.Want) })
							}),
						)
					}),
					hspace(8),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							u.cap(tr("愚直解の出力")),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return u.boxed(gtx, func(gtx layout.Context) layout.Dimensions { return u.diffView(gtx, f.Want, f.Want) })
							}),
						)
					}),
				)
			}))
	}
	if strings.TrimSpace(f.Stderr) != "" {
		ch = append(ch, u.cap("stderr"),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.outBox(gtx, &s.errOut, false, theme.RGB(0xd99a86))
			}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, ch...)
}

// boxed draws w on a field-like background.
func (u *UI) boxed(gtx layout.Context, w layout.Widget) layout.Dimensions {
	width := gtx.Constraints.Max.X
	m := op.Record(gtx.Ops)
	d := w(gtx)
	call := m.Stop()
	r := image.Rect(0, 0, width, max(d.Size.Y, gtx.Dp(30)))
	theme.FillRound(gtx, r, gtx.Dp(4), theme.Bg1)
	theme.StrokeRound(gtx, r, gtx.Dp(4), 1, theme.Line)
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: r.Max}
}
