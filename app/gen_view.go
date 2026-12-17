package main

import (
	"fmt"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"radgin/editor"
)

// ---------------------------------------------------------------- zoom, zen mode, centred layout

const (
	defaultFontSize = 15
	minFontSize     = 8
	maxFontSize     = 40
)

// zoom changes the editors' font size by dir points (Ctrl + wheel, Ctrl +
// = / -); 0 puts it back. The size is the one in the settings, saved a
// moment after the last change.
func (u *UI) zoom(dir int) {
	n := u.cfg.FontSize + dir
	if dir == 0 {
		n = defaultFontSize
	}
	n = min(max(n, minFontSize), maxFontSize)
	if n == u.cfg.FontSize {
		return
	}
	u.cfg.FontSize = n
	u.applyFontSize()
	u.zoomAt = time.Now()
	u.status(fmt.Sprintf(tr("ズーム %d%%（文字の大きさ %d）"), zoomPercent(n), n), msgNormal)
}

// zoomPercent is the size as a share of the standard one.
func zoomPercent(size int) int { return (size*100 + defaultFontSize/2) / defaultFontSize }

// applyFontSize gives the editors the size in the settings.
func (u *UI) applyFontSize() {
	sz := unit.Sp(u.cfg.FontSize)
	u.ed.FontSize = sz
	for _, t := range u.gen.tabs {
		if t.ed != nil {
			t.ed.FontSize = sz
		}
	}
	if u.st.gen != nil && u.st.brute != nil {
		u.st.gen.FontSize = unit.Sp(max(u.cfg.FontSize-1, 10))
		u.st.brute.FontSize = u.st.gen.FontSize
	}
}

// flushZoom saves a changed size once the wheel has been still.
func (u *UI) flushZoom(gtx layout.Context) {
	if u.zoomAt.IsZero() {
		return
	}
	if d := time.Since(u.zoomAt); d < 700*time.Millisecond {
		gtx.Execute(op.InvalidateCmd{At: u.zoomAt.Add(720 * time.Millisecond)})
		return
	}
	u.zoomAt = time.Time{}
	if err := u.eng.SaveSettings(u.cfg); err != nil {
		u.status(tr("設定を保存できませんでした: ")+err.Error(), msgBad)
	}
}

// toggleZen hides everything but the code (Ctrl+K Z; Esc comes back).
func (u *UI) toggleZen() {
	u.zen = !u.zen
	if u.zen {
		u.status(tr("Zen モード — Esc か Ctrl+K Z で戻ります"), msgNormal)
	}
	if e := u.cur(); e != nil {
		e.Focus()
	}
}

// toggleCentered keeps the code in a column in the middle of the window.
func (u *UI) toggleCentered() {
	u.S.Centered = !u.S.Centered
	u.stateDirty = true
}

// centered narrows the editor to a readable column in the middle when the
// centred layout is on.
func (u *UI) centered(gtx layout.Context, w layout.Widget) layout.Dimensions {
	if u.S == nil || !u.S.Centered {
		return w(gtx)
	}
	maxW := gtx.Dp(unit.Dp(920))
	if gtx.Constraints.Max.X <= maxW+gtx.Dp(80) {
		return w(gtx)
	}
	side := (gtx.Constraints.Max.X - maxW) / 2
	gtx.Constraints.Min.X = 0
	d := layout.Inset{Left: unit.Dp(float32(side) / gtx.Metric.PxPerDp), Right: unit.Dp(float32(side) / gtx.Metric.PxPerDp)}.Layout(gtx, w)
	return layout.Dimensions{Size: gtx.Constraints.Max, Baseline: d.Baseline}
}

// applyLook gives an editor what the settings say about its appearance.
func (u *UI) applyLook(ed *editor.CodeEditor) {
	ed.BracketColors = !u.cfg.NoBracketColors
	ed.IndentGuides = !u.cfg.NoIndentGuides
	ed.RefLens = !u.cfg.NoRefLens
	ed.OnZoom = u.zoom
	ed.OnRefs = u.findRefs
	u.osuApply(ed)
}
