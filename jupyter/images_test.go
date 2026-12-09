package jupyter

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"testing"
)

func pngOutput(t *testing.T, w, h int) *Output {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	s := base64.StdEncoding.EncodeToString(b.Bytes())
	s = s[:10] + "\n" + s[10:] // nbformat may split the text
	return DecodeOutput(map[string]any{"output_type": "display_data",
		"data": map[string]any{"image/png": s, "text/plain": "<Figure>"}})
}

func TestImageDecodedWhenDrawn(t *testing.T) {
	DropImages()
	o := pngOutput(t, 400, 300)
	if !o.IsImage() || o.ImgSize != image.Pt(400, 300) || o.img != nil {
		t.Fatalf("size %v, decoded %v", o.ImgSize, o.img != nil)
	}
	img := o.Image(200)
	if img == nil || img.Size() != image.Pt(200, 150) {
		t.Fatalf("scaled %v", img)
	}
	if o.Image(190) != img {
		t.Fatal("a small resize decoded it again")
	}
	if o.Image(1000).Size() != image.Pt(400, 300) {
		t.Fatal("never larger than the picture")
	}
	DropImages()
	if o.img != nil {
		t.Fatal("not dropped")
	}
}

func TestImagesOverBudgetDropped(t *testing.T) {
	DropImages()
	a, b := pngOutput(t, 2000, 1000), pngOutput(t, 2000, 1000) // 8 MB each decoded, 16 together
	a.Image(2000)
	b.Image(2000)
	ImagesFrameDone() // both on screen: kept
	if a.img == nil || b.img == nil {
		t.Fatal("dropped while drawn")
	}
	b.Image(2000)
	ImagesFrameDone() // a went off screen and the two are over budget
	if a.img != nil || b.img == nil {
		t.Fatalf("a kept %v, b kept %v", a.img != nil, b.img != nil)
	}
	DropImages()
}
