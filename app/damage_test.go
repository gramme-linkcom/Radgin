package main

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/gpu"
	"gioui.org/gpu/headless"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"radgin/core"
)

// Drawing only what changed since the last frame (third_party/gio/gpu/damage.go)
// must give the picture drawing everything gives. The status line is left out:
// its text is drawn anew every frame and anti-aliased a little differently.
func TestPartialRedrawLooksTheSame(t *testing.T) {
	if os.Getenv("RADGIN_GPU_TEST") == "" {
		t.Skip("RADGIN_GPU_TEST is not set (it uses the GPU)")
	}
	gpu.BufferAge2 = true
	defer func() { gpu.BufferAge2 = false }()
	dir, _ := os.MkdirTemp("", "radgin-damage")
	t.Setenv("APPDATA", dir)
	t.Setenv("LOCALAPPDATA", dir)
	eng := core.New()
	defer eng.Close()
	u := newUI(nil, eng, loadFonts("", ""), nil)
	u.mode = modeGen
	// plain text: no language server is started for it
	src, _ := os.ReadFile("ui.go")
	for _, n := range []string{"a.txt", "b.txt", "c.txt"} {
		f := filepath.Join(dir, n)
		os.WriteFile(f, src, 0o644)
		u.openPath(f)
	}
	size := image.Pt(1600, 900)
	a, err := headless.NewWindow(size.X, size.Y)
	if err != nil {
		t.Skip(err)
	}
	defer a.Release()
	shot := func(w *headless.Window, ops *op.Ops) *image.RGBA {
		if err := w.Frame(ops); err != nil {
			t.Fatal(err)
		}
		img := image.NewRGBA(image.Rectangle{Max: size})
		w.Screenshot(img)
		return img
	}
	steps := []struct {
		name string
		do   func()
		box  *image.Rectangle
		lay  bool
	}{
		{"first", func() {}, nil, false},
		{"same", func() {}, nil, false},
		{"box", func() {}, &image.Rectangle{Min: image.Pt(300, 60), Max: image.Pt(500, 100)}, false},
		{"box moved", func() {}, &image.Rectangle{Min: image.Pt(340, 60), Max: image.Pt(540, 100)}, false},
		{"no box", func() {}, nil, false},
		{"tab 1", func() { u.selectTab(1) }, nil, false},
		{"tab 2", func() { u.selectTab(2) }, nil, false},
		{"side hidden", func() { u.gen.sideHidden = true }, nil, false},
		{"side shown", func() { u.gen.sideHidden = false }, nil, false},
		{"layer", func() {}, &image.Rectangle{Min: image.Pt(300, 60), Max: image.Pt(500, 100)}, true},
		{"layer moved", func() {}, &image.Rectangle{Min: image.Pt(360, 62), Max: image.Pt(560, 102)}, true},
		{"layer gone", func() {}, nil, false},
		{"tab 0", func() { u.selectTab(0) }, nil, false},
	}
	for _, s := range steps {
		s.do()
		for i := 0; i < 4 && s.name == "first"; i++ {
			var o op.Ops
			u.Layout(layout.Context{Ops: &o, Now: time.Unix(1000, 0), Metric: unit.Metric{PxPerDp: 1.25, PxPerSp: 1.25}, Constraints: layout.Exact(size)})
			shot(a, &o)
		}
		var ops op.Ops
		gtx := layout.Context{Ops: &ops, Now: time.Unix(1000, 0), Metric: unit.Metric{PxPerDp: 1.25, PxPerSp: 1.25}, Constraints: layout.Exact(size)}
		u.Layout(gtx)
		if s.box != nil && s.lay {
			m := paint.PushOpacity(&ops, 0.5)
			paint.FillShape(&ops, color.NRGBA{A: 255, R: 200, G: 60, B: 60}, clip.Rect(*s.box).Op())
			m.Pop()
		} else if s.box != nil {
			paint.FillShape(&ops, color.NRGBA{A: 255, R: 200, G: 60, B: 60}, clip.Rect(*s.box).Op())
		}
		got := shot(a, &ops)
		b, _ := headless.NewWindow(size.X, size.Y)
		var want *image.RGBA
		for i := 0; i < 5; i++ {
			want = shot(b, &ops)
		}
		b.Release()
		bad := 0
		for i := range got.Pix {
			if d := int(got.Pix[i]) - int(want.Pix[i]); (d > 24 || d < -24) && i/4/size.X < 870 {
				bad++
			}
		}
		if bad > 600 { // a little noise is ok (text drawn again is smoothed a little differently)
			t.Errorf("%s: %d bytes differ", s.name, bad)
		}
	}
}
