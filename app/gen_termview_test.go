package main

import (
	"image"
	"testing"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

// The cell is the same in a narrow panel as in a wide one (a narrow panel
// cut the measured line, the cells came out too small and Latin text ran
// into the Japanese beside it).
func TestTermCellNotCutByNarrowPanel(t *testing.T) {
	u := &UI{f: loadFonts("", "")}
	cell := func(w int) float32 {
		s := &termSession{}
		gtx := layout.Context{Ops: new(op.Ops), Metric: unit.Metric{PxPerDp: 1.5, PxPerSp: 1.5},
			Constraints: layout.Exact(image.Pt(w, 300))}
		u.termMeasure(gtx, s)
		return s.cellW
	}
	wide, narrow := cell(4000), cell(300)
	if wide < 5 || narrow != wide {
		t.Fatalf("cell: wide %v, narrow %v", wide, narrow)
	}
}

// The terminal's text size comes from the settings, and a change is seen
// at once (the cell is measured again).
func TestTermFontSizeSetting(t *testing.T) {
	u := &UI{f: loadFonts("", "")}
	s := &termSession{}
	gtx := layout.Context{Ops: new(op.Ops), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(800, 300))}
	u.termMeasure(gtx, s)
	small := s.cellW
	u.cfg.TermFontSize = 26
	u.termMeasure(gtx, s)
	if r := s.cellW / small; r < 1.8 || r > 2.2 {
		t.Fatalf("cell %v at 13, %v at 26", small, s.cellW)
	}
}
