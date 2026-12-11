package ops_test

import (
	"image"
	"image/color"
	"testing"

	"gioui.org/f32"
	"gioui.org/internal/ops"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
)

func draw(o *op.Ops, c color.NRGBA, x int) {
	o.Reset()
	defer clip.Rect(image.Rect(x, 0, x+50, 20)).Push(o).Pop()
	paint.ColorOp{Color: c}.Add(o)
	paint.PaintOp{}.Add(o)
}

func take(o *op.Ops) *ops.Fingerprint {
	f := new(ops.Fingerprint)
	f.Take(&o.Internal)
	return f
}

func TestFingerprint(t *testing.T) {
	var o op.Ops
	red := color.NRGBA{R: 255, A: 255}
	draw(&o, red, 10)
	a := take(&o)
	draw(&o, red, 10) // recorded again into the same, reset list
	if !a.Equal(take(&o)) {
		t.Fatal("the same drawing must be equal, though the list was reset")
	}
	draw(&o, color.NRGBA{G: 255, A: 255}, 10)
	if a.Equal(take(&o)) {
		t.Fatal("another colour must differ")
	}
	draw(&o, red, 11)
	if a.Equal(take(&o)) {
		t.Fatal("another place must differ")
	}
	var zero ops.Fingerprint
	if zero.Equal(&zero) || a.Equal(&zero) {
		t.Fatal("what was never taken equals nothing")
	}
	b := take(&o)
	b.Clear()
	if b.Equal(b) {
		t.Fatal("a cleared fingerprint equals nothing")
	}
}

// A list called from another one (a macro, a frame inside the window's
// wrapper) is read through the call, and a list that calls itself ends.
func TestFingerprintCalls(t *testing.T) {
	var inner, outer op.Ops
	wrap := func(c color.NRGBA) *ops.Fingerprint {
		draw(&inner, c, 0)
		outer.Reset()
		m := op.Record(&outer)
		op.Offset(image.Pt(3, 4)).Add(&outer)
		call := m.Stop()
		call.Add(&outer) // outer calls itself
		op.CallOp{}.Add(&outer)
		ops.AddCall(&outer.Internal, &inner.Internal, ops.PC{}, ops.PCFor(&inner.Internal))
		return take(&outer)
	}
	red, blue := color.NRGBA{R: 255, A: 255}, color.NRGBA{B: 255, A: 255}
	a := wrap(red)
	if !a.Equal(wrap(red)) {
		t.Fatal("the same nested drawing must be equal")
	}
	if a.Equal(wrap(blue)) {
		t.Fatal("a change inside a called list must show")
	}
	_ = f32.Point{}
}

func TestFingerprintImage(t *testing.T) {
	var o op.Ops
	img1 := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img2 := image.NewRGBA(image.Rect(0, 0, 4, 4))
	// an ImageOp is made once and kept, as the GPU caches by its handle
	imgOp := map[image.Image]paint.ImageOp{img1: paint.NewImageOp(img1), img2: paint.NewImageOp(img2)}
	rec := func(img image.Image) *ops.Fingerprint {
		o.Reset()
		imgOp[img].Add(&o)
		paint.PaintOp{}.Add(&o)
		return take(&o)
	}
	a := rec(img1)
	if !a.Equal(rec(img1)) {
		t.Fatal("the same image must be equal")
	}
	if a.Equal(rec(img2)) {
		t.Fatal("another image must differ")
	}
}
