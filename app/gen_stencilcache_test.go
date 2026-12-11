package main

import (
	"image"
	"os"
	"testing"
	"time"

	"gioui.org/gpu/headless"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

// TestStencilCacheSame draws one screen several times on the GPU: frames
// that sample the coverage cache (third_party/gio/gpu/stencilcache.go)
// must look exactly like the first, which has to render every path.
func TestStencilCacheSame(t *testing.T) {
	if os.Getenv("RADGIN_SHOT") == "" {
		t.Skip()
	}
	u, _, _ := dropUI()
	size := image.Pt(900, 600)
	w, err := headless.NewWindow(size.X, size.Y)
	if err != nil {
		t.Skip(err)
	}
	defer w.Release()
	var imgs []*image.RGBA
	for i := 0; i < 5; i++ {
		var ops op.Ops
		u.splitArea(layout.Context{Ops: &ops, Now: time.Now(), Metric: unit.Metric{PxPerDp: 1.5, PxPerSp: 1.5}, Constraints: layout.Exact(size)})
		if err := w.Frame(&ops); err != nil {
			t.Fatal(err)
		}
		img := image.NewRGBA(image.Rectangle{Max: size})
		w.Screenshot(img)
		imgs = append(imgs, img)
	}
	for i := 1; i < len(imgs); i++ {
		diff := 0
		for j := range imgs[0].Pix {
			a, b := int(imgs[0].Pix[j]), int(imgs[i].Pix[j])
			if a-b > 2 || b-a > 2 {
				diff++
			}
		}
		if diff > 0 {
			t.Errorf("frame %d differs in %d bytes", i, diff)
		}
	}
}
