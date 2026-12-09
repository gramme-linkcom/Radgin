package main

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/gpu/headless"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

// shot draws a piece of the UI off screen into dir/name.png, for looking at
// a change without a mouse: RADGIN_SHOT=dir go test ./app -run Shot
func shot(t *testing.T, name string, size image.Point, draw func(gtx layout.Context)) {
	dir := os.Getenv("RADGIN_SHOT")
	if dir == "" {
		t.Skip("RADGIN_SHOT is not set")
	}
	w, err := headless.NewWindow(size.X, size.Y)
	if err != nil {
		t.Skip("no GPU:", err)
	}
	defer w.Release()
	var ops op.Ops
	draw(layout.Context{Ops: &ops, Now: time.Now(), Metric: unit.Metric{PxPerDp: 1.5, PxPerSp: 1.5},
		Constraints: layout.Exact(size)})
	if err := w.Frame(&ops); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rectangle{Max: size})
	if err := w.Screenshot(img); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	png.Encode(f, img)
}
