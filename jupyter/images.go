package jupyter

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"sort"
	"strings"
	"sync"
	"time"

	"gioui.org/op/paint"
	xdraw "golang.org/x/image/draw"
)

// ---------------------------------------------------------------- image outputs
//
// A plot decoded at full size is 4 bytes a pixel (a 1500×1000 figure is
// 6 MB), so a notebook with a few dozen of them would take hundreds of MB.
// Outputs keep only their base64 text (in Raw, as the file has it); an image
// is decoded when it is drawn, scaled down to the width it is drawn at, and
// dropped again once it has been off screen for a while.

// imageBudget is how much decoded image data may stay around for scrolling
// back; what is on screen is always kept.
const imageBudget = 8 << 20

// imageIdle: images not drawn for this long are dropped even within budget.
const imageIdle = 20 * time.Second

var imgCache struct {
	sync.Mutex
	outs  []*Output
	frame int
}

// setImage reads the size of an image output without decoding its pixels.
func (o *Output) setImage(mime, b64 string) bool {
	r := base64.NewDecoder(base64.StdEncoding, strings.NewReader(b64)) // skips newlines
	var cfg image.Config
	var err error
	if mime == "image/png" {
		cfg, err = png.DecodeConfig(r)
	} else {
		cfg, err = jpeg.DecodeConfig(r)
	}
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return false
	}
	o.imgMime, o.ImgSize = mime, image.Pt(cfg.Width, cfg.Height)
	return true
}

// IsImage: the output is drawn as a picture of ImgSize pixels.
func (o *Output) IsImage() bool { return o.imgMime != "" }

// Image is the picture to draw at most maxW pixels wide: decoded on first
// use and scaled down to about that width. Its own size may differ a little
// from the drawn one (it is not decoded again for every small resize). Nil
// when the data cannot be decoded.
func (o *Output) Image(maxW int) *paint.ImageOp {
	c := &imgCache
	c.Lock()
	defer c.Unlock()
	w := min(max(maxW, 1), o.ImgSize.X)
	if o.img != nil && o.imgW >= w && (o.imgW <= w*5/4 || o.imgW == o.ImgSize.X) {
		o.imgUse, o.imgAt = c.frame, time.Now()
		return o.img
	}
	if o.imgBad {
		return nil
	}
	src := o.decodeFull()
	if src == nil {
		o.imgBad = true
		return nil
	}
	h := max(1, (o.ImgSize.Y*w+o.ImgSize.X/2)/o.ImgSize.X)
	var dst *image.RGBA
	if w == src.Bounds().Dx() {
		if rgba, ok := src.(*image.RGBA); ok && rgba.Bounds().Min == (image.Point{}) {
			dst = rgba
		} else {
			dst = image.NewRGBA(image.Rect(0, 0, w, h))
			draw.Draw(dst, dst.Bounds(), src, src.Bounds().Min, draw.Src)
		}
	} else {
		dst = image.NewRGBA(image.Rect(0, 0, w, h))
		xdraw.BiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	}
	op := paint.NewImageOp(dst)
	if o.img == nil {
		c.outs = append(c.outs, o)
	}
	o.img, o.imgW, o.imgBytes = &op, w, len(dst.Pix)
	o.imgUse, o.imgAt = c.frame, time.Now()
	return o.img
}

func (o *Output) decodeFull() image.Image {
	data, _ := o.Raw["data"].(map[string]any)
	b, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(SourceText(data[o.imgMime]), "\n", ""))
	if err != nil {
		return nil
	}
	var img image.Image
	if o.imgMime == "image/png" {
		img, err = png.Decode(bytes.NewReader(b))
	} else {
		img, err = jpeg.Decode(bytes.NewReader(b))
	}
	if err != nil {
		return nil
	}
	return img
}

// ImagesFrameDone is called once a frame: images not drawn in it are dropped
// when they have been unused for long or the decoded ones are over budget.
func ImagesFrameDone() {
	c := &imgCache
	c.Lock()
	defer c.Unlock()
	if len(c.outs) == 0 {
		return
	}
	cur := c.frame
	c.frame++
	live := c.outs[:0]
	total := 0
	for _, o := range c.outs {
		if o.img == nil {
			continue
		}
		if o.imgUse != cur && time.Since(o.imgAt) > imageIdle {
			o.dropImage()
			continue
		}
		live = append(live, o)
		total += o.imgBytes
	}
	clear(c.outs[len(live):])
	c.outs = live
	if total <= imageBudget {
		return
	}
	// oldest first; the ones on screen now stay
	sort.Slice(live, func(i, j int) bool { return live[i].imgUse < live[j].imgUse })
	keep := live[:0]
	for _, o := range live {
		if total > imageBudget && o.imgUse != cur {
			total -= o.imgBytes
			o.dropImage()
			continue
		}
		keep = append(keep, o)
	}
	clear(c.outs[len(keep):])
	c.outs = keep
}

// DropImages forgets every decoded image (the window went to the background,
// or a notebook was closed); they are decoded again when drawn.
func DropImages() {
	c := &imgCache
	c.Lock()
	defer c.Unlock()
	for _, o := range c.outs {
		o.dropImage()
	}
	clear(c.outs)
	c.outs = c.outs[:0]
}

func (o *Output) dropImage() { o.img, o.imgW, o.imgBytes = nil, 0, 0 }
