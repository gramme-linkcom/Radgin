package main

import (
	"image"
	"testing"

	"gioui.org/layout"

	"radgin/editor"
)

func TestZoomAndLook(t *testing.T) {
	u := memUI()
	u.ed = editor.NewCodeEditor(u.f)
	u.eng = nil
	u.cfg.FontSize = defaultFontSize
	// zoom changes the size within limits, and 0 restores it
	u.zoom(1)
	u.zoom(1)
	if u.cfg.FontSize != 17 || zoomPercent(17) != 113 {
		t.Errorf("size %d, %d%%", u.cfg.FontSize, zoomPercent(17))
	}
	for i := 0; i < 100; i++ {
		u.zoom(1)
	}
	if u.cfg.FontSize != maxFontSize {
		t.Errorf("not capped: %d", u.cfg.FontSize)
	}
	for i := 0; i < 100; i++ {
		u.zoom(-1)
	}
	if u.cfg.FontSize != minFontSize {
		t.Errorf("not floored: %d", u.cfg.FontSize)
	}
	u.zoom(0)
	if u.cfg.FontSize != defaultFontSize || u.zoomAt.IsZero() {
		t.Errorf("reset to %d, save pending %v", u.cfg.FontSize, !u.zoomAt.IsZero())
	}
	if float32(u.ed.FontSize) != float32(defaultFontSize) {
		t.Errorf("the editor has %v", u.ed.FontSize)
	}
	// the look follows the settings
	ed := editor.NewCodeEditor(u.f)
	u.applyLook(ed)
	if !ed.BracketColors || !ed.IndentGuides || !ed.RefLens || ed.OnZoom == nil {
		t.Errorf("defaults should be on: %+v", ed)
	}
	u.cfg.NoBracketColors, u.cfg.NoIndentGuides, u.cfg.NoRefLens = true, true, true
	u.applyLook(ed)
	if ed.BracketColors || ed.IndentGuides || ed.RefLens {
		t.Error("the settings did not turn them off")
	}
	u.toggleCentered()
	u.toggleCentered()
	if u.S.Centered {
		t.Error("centred twice should be off")
	}
}

// RADGIN_SHOT=dir: bracket colours, indent guides and reference counts.
func TestShotLook(t *testing.T) {
	u := memUI()
	e := editor.NewCodeEditor(u.f)
	e.Lang = editor.LangGo
	e.SetText("package main\n\nfunc add(a, b int) int {\n\treturn (a + b) * (a - b)\n}\n\nfunc main() {\n\tfor i := 0; i < 3; i++ {\n\t\tif i > 0 {\n\t\t\tprintln(add(i, [2]int{1, 2}[0]))\n\t\t}\n\n\t\tprintln(add(1, 2))\n\t}\n\t)\n}\n")
	e.BracketColors, e.IndentGuides, e.RefLens = true, true, true
	shot(t, "look", image.Pt(760, 420), func(gtx layout.Context) { e.Layout(gtx) })
}
