package main

import (
	"image"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"radgin/core"
	"radgin/editor"
)

// RADGIN_SHOT=dir: the hover on a wavy underline, and on an array.
func TestShotHover(t *testing.T) {
	f := loadFonts("", "")
	for _, c := range []struct {
		name      string
		line, col int
	}{{"hover_problem", 2, 12}, {"hover_memory", 1, 1}} {
		e := editor.NewCodeEditor(f)
		e.Lang = editor.LangPy
		e.SetText("N = 2 * 10**5 + 5\ndp = [[0] * (N + 1) for _ in range(3)]\ny = undefined_name + 2\n")
		e.SetToolDiagnostics("ruff", "Ruff", []core.Diagnostic{
			{Line: 3, Col: 5, Severity: "error", Message: "F821 Undefined name `undefined_name`"}})
		var r input.Router
		now := time.Now().Add(-time.Hour)
		size := image.Pt(760, 230)
		m := unit.Metric{PxPerDp: 1.5, PxPerSp: 1.5}
		frame := func(d time.Duration) {
			now = now.Add(d)
			var ops op.Ops
			e.Layout(layout.Context{Ops: &ops, Source: r.Source(), Now: now, Metric: m, Constraints: layout.Exact(size)})
			r.Frame(&ops)
		}
		frame(0)
		x, y := e.PointAt(c.line, c.col)
		r.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(float32(x), float32(y))})
		frame(0)
		frame(time.Second)
		shot(t, c.name, size, func(gtx layout.Context) {
			gtx.Now = now
			gtx.Source = r.Source()
			e.Layout(gtx)
		})
	}
}
