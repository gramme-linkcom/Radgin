//go:build ignore

// genicon draws the app icon and writes winres/app.ico (+ a PNG preview).
// Run from the repo root:  go run winres/genicon.go
package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

type pt struct{ x, y float64 }

var (
	bgTop  = color.NRGBA{0x26, 0x27, 0x2d, 0xff}
	bgBot  = color.NRGBA{0x14, 0x15, 0x18, 0xff}
	border = color.NRGBA{0x3a, 0x3b, 0x42, 0xff}
	amber  = color.NRGBA{0xe2, 0xa4, 0x48, 0xff}
	fg     = color.NRGBA{0xd4, 0xd1, 0xc8, 0xff}
)

// strokes in unit coordinates
var chevrons = [][]pt{
	{{0.37, 0.32}, {0.19, 0.5}, {0.37, 0.68}},
	{{0.63, 0.32}, {0.81, 0.5}, {0.63, 0.68}},
}
var slash = []pt{{0.565, 0.27}, {0.435, 0.73}}

func distSeg(p, a, b pt) float64 {
	dx, dy := b.x-a.x, b.y-a.y
	t := ((p.x-a.x)*dx + (p.y-a.y)*dy) / (dx*dx + dy*dy)
	t = math.Max(0, math.Min(1, t))
	return math.Hypot(p.x-(a.x+t*dx), p.y-(a.y+t*dy))
}

func onLine(p pt, line []pt, w float64) bool {
	for i := 0; i+1 < len(line); i++ {
		if distSeg(p, line[i], line[i+1]) <= w/2 {
			return true
		}
	}
	return false
}

// inRoundRect tests p against a rounded square inset by in with radius r.
func inRoundRect(p pt, in, r float64) bool {
	x0, y0, x1, y1 := in, in, 1-in, 1-in
	cx := math.Max(x0+r, math.Min(x1-r, p.x))
	cy := math.Max(y0+r, math.Min(y1-r, p.y))
	return math.Hypot(p.x-cx, p.y-cy) <= r && p.x >= x0 && p.x <= x1 && p.y >= y0 && p.y <= y1
}

func lerp(a, b color.NRGBA, t float64) color.NRGBA {
	f := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*t + 0.5) }
	return color.NRGBA{f(a.R, b.R), f(a.G, b.G), f(a.B, b.B), 0xff}
}

func render(n int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	const ss = 4 // supersampling per axis
	px := 1 / float64(n)
	// keep strokes at least ~1.7px wide at tiny sizes
	w := math.Max(0.095, 1.7*px)
	in := math.Max(0.02, 0.5*px)
	bw := math.Max(0.012, 1.0*px) // border width
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			var r, g, b, a float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					p := pt{(float64(x) + (float64(sx)+0.5)/ss) * px, (float64(y) + (float64(sy)+0.5)/ss) * px}
					if !inRoundRect(p, in, 0.22) {
						continue
					}
					c := lerp(bgTop, bgBot, p.y)
					if n >= 32 && !inRoundRect(p, in+bw, 0.22-bw) {
						c = border
					}
					switch {
					case onLine(p, slash, w*0.82):
						c = fg
					case onLine(p, chevrons[0], w) || onLine(p, chevrons[1], w):
						c = amber
					}
					r += float64(c.R)
					g += float64(c.G)
					b += float64(c.B)
					a++
				}
			}
			if a == 0 {
				continue
			}
			img.SetNRGBA(x, y, color.NRGBA{uint8(r / a), uint8(g / a), uint8(b / a), uint8(a / ss / ss * 255)})
		}
	}
	return img
}

func main() {
	sizes := []int{16, 20, 24, 32, 40, 48, 64, 128, 256}
	var pngs [][]byte
	for _, s := range sizes {
		var buf bytes.Buffer
		png.Encode(&buf, render(s))
		pngs = append(pngs, buf.Bytes())
		if s == 256 {
			os.WriteFile("winres/icon.png", buf.Bytes(), 0o644)
		}
	}
	// ICO: header, directory, then PNG images
	var out bytes.Buffer
	binary.Write(&out, binary.LittleEndian, []uint16{0, 1, uint16(len(sizes))})
	off := 6 + 16*len(sizes)
	for i, s := range sizes {
		d := uint8(s)
		if s == 256 {
			d = 0
		}
		out.Write([]byte{d, d, 0, 0})
		binary.Write(&out, binary.LittleEndian, []uint16{1, 32})
		binary.Write(&out, binary.LittleEndian, []uint32{uint32(len(pngs[i])), uint32(off)})
		off += len(pngs[i])
	}
	for _, p := range pngs {
		out.Write(p)
	}
	if err := os.WriteFile("winres/app.ico", out.Bytes(), 0o644); err != nil {
		panic(err)
	}
}
