package main

import (
	"image"

	"gioui.org/gesture"
	"gioui.org/layout"

	"radgin/theme"
)

// ---------------------------------------------------------------- body

func (u *UI) body(gtx layout.Context) layout.Dimensions {
	size := gtx.Constraints.Max
	u.sideMin, u.sideMax = gtx.Dp(300), max(gtx.Dp(300), size.X-gtx.Dp(360))
	w := min(max(u.sideW, u.sideMin), u.sideMax)
	u.sideShown = w
	if u.zen {
		return u.editorArea(gtx)
	}
	return layout.Flex{}.Layout(gtx,
		layout.Flexed(1, u.editorArea),
		layout.Rigid(u.splitter),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints = layout.Exact(image.Pt(w, size.Y))
			theme.Fill(gtx, image.Rectangle{Max: gtx.Constraints.Max}, theme.Bg2)
			return u.side(gtx)
		}),
	)
}

func (u *UI) splitter(gtx layout.Context) layout.Dimensions {
	if w, ok := u.bar.Update(gtx, gesture.Horizontal, u.sideShown, true, u.sideMin, u.sideMax); ok {
		u.sideW = w
		u.stateDirty = true
	}
	return u.bar.Layout(gtx, gesture.Horizontal, gtx.Constraints.Max.Y, u.sideShown, true)
}

func (u *UI) side(gtx layout.Context) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(u.tabsBar),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return hline(gtx, theme.Line) }),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			switch u.tab {
			case tabRun:
				return u.runPanel(gtx)
			case tabDebug:
				return u.debugPanel(gtx)
			case tabLog:
				return u.logPanel(gtx)
			case tabProblem:
				return u.problemPanel(gtx)
			case tabStress:
				return u.stressPanel(gtx)
			case tabViz:
				return u.vizPanel(gtx)
			}
			return u.testsPanel(gtx)
		}),
	)
}

func (u *UI) tabsBar(gtx layout.Context) layout.Dimensions {
	names := []string{tabProblem: tr("問題"), tabTests: tr("テスト"), tabRun: tr("実行"), tabDebug: tr("デバッグ"), tabLog: tr("ログ"), tabStress: tr("ストレス"), tabViz: tr("図")}
	sum, sumC := u.testSummary()
	var ch []layout.FlexChild
	for _, i := range []int{tabProblem, tabTests, tabRun, tabDebug, tabStress, tabViz, tabLog} {
		i, n := i, names[i]
		ch = append(ch, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			o := btnOpt{kind: bkTab, text: n, active: u.tab == i, h: 36}
			if i == tabTests {
				o.extra, o.extraC = sum, sumC
			}
			if i == tabDebug && u.dbg.active {
				o.extra, o.extraC = "●", theme.Amber
			}
			return u.button(gtx, &u.tabBtns[i], o)
		}), layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			// gaps shrink when the side panel is narrow, so every tab stays visible
			return layout.Dimensions{Size: image.Pt(min(gtx.Constraints.Max.X, gtx.Dp(16)), 0)}
		}))
	}
	return layout.Inset{Left: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{}.Layout(gtx, ch...)
	})
}
