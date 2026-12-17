package theme

import (
	"image"
	"image/color"
	"math"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"

	"radgin/rich"
)

// ---------------------------------------------------------------- palette
// Warm near-black neutrals with a single amber accent.

func RGB(v uint32) color.NRGBA {
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xff}
}

func Alpha(c color.NRGBA, a uint8) color.NRGBA { c.A = a; return c }

var (
	Bg0   = RGB(0x111214) // chrome
	Bg1   = RGB(0x151619) // editor / fields
	Bg2   = RGB(0x191a1e) // side panel
	Bg3   = RGB(0x212227) // hover
	Bg4   = RGB(0x2a2b31) // pressed
	Line  = RGB(0x26272c)
	Line2 = RGB(0x33343a)
	Fg    = RGB(0xd4d1c8)
	Fg2   = RGB(0xa29f96)
	Fg3   = RGB(0x6a6861)
	Fg4   = RGB(0x4a4944)
	Amber = RGB(0xe2a448)
	Ink   = RGB(0x1a1408) // text on amber
	AC    = RGB(0x8db374)
	WA    = RGB(0xdc6b4f)
	TLE   = RGB(0xd8b04a)
	RE    = RGB(0xa993d6)
	CE    = RGB(0x7e7b74)
	BP    = RGB(0xd4563e)

	// syntax
	SynKeyword = RGB(0xd98c5f)
	SynType    = RGB(0xa3bf8a)
	SynString  = RGB(0xd6b46a)
	SynNumber  = RGB(0xb8a2dc)
	SynComment = RGB(0x5f5d57)
	SynPreproc = RGB(0x8aa4b8)
	SynFunc    = RGB(0xece4d2)
	SynPunct   = RGB(0x8d8a82)
	SynIdent   = RGB(0xd4d1c8)
)

func VerdictColor(v string) color.NRGBA {
	switch v {
	case "AC":
		return AC
	case "WA":
		return WA
	case "TLE":
		return TLE
	case "RE":
		return RE
	case "CE":
		return CE
	case "OK":
		return Fg2
	}
	return Fg3
}

// ---------------------------------------------------------------- primitives

func Material(gtx layout.Context, c color.NRGBA) op.CallOp {
	m := op.Record(gtx.Ops)
	paint.ColorOp{Color: c}.Add(gtx.Ops)
	return m.Stop()
}

func Fill(gtx layout.Context, r image.Rectangle, c color.NRGBA) {
	paint.FillShape(gtx.Ops, c, clip.Rect(r).Op())
}

func FillRound(gtx layout.Context, r image.Rectangle, rad int, c color.NRGBA) {
	paint.FillShape(gtx.Ops, c, clip.UniformRRect(r, rad).Op(gtx.Ops))
}

func StrokeRound(gtx layout.Context, r image.Rectangle, rad int, w float32, c color.NRGBA) {
	paint.FillShape(gtx.Ops, c, clip.Stroke{Path: clip.UniformRRect(r, rad).Path(gtx.Ops), Width: w}.Op())
}

// label draws single-line text at the current origin.
func Label(gtx layout.Context, sh *text.Shaper, f font.Font, size unit.Sp, c color.NRGBA, s string) layout.Dimensions {
	gtx.Constraints.Min = image.Point{}
	return Bolden(gtx, f, func(gtx layout.Context) layout.Dimensions {
		return widget.Label{MaxLines: 1}.Layout(gtx, sh, f, size, s, Material(gtx, c))
	})
}

// bolden draws w twice when f asks for bold but only a regular face is loaded.
func Bolden(gtx layout.Context, f font.Font, w layout.Widget) layout.Dimensions {
	if !rich.FauxBold || f.Weight < font.Bold {
		return w(gtx)
	}
	m := op.Record(gtx.Ops)
	d := w(gtx)
	rich.Embolden(gtx, m.Stop())
	return d
}

// wrapLabel draws multi-line wrapped text.
func WrapLabel(gtx layout.Context, sh *text.Shaper, f font.Font, size unit.Sp, c color.NRGBA, s string) layout.Dimensions {
	gtx.Constraints.Min.Y = 0
	return Bolden(gtx, f, func(gtx layout.Context) layout.Dimensions {
		return widget.Label{}.Layout(gtx, sh, f, size, s, Material(gtx, c))
	})
}

// fixedBox lays out w then reports exactly size (used for fixed-height rows).
func At(gtx layout.Context, x, y int, w layout.Widget) layout.Dimensions {
	defer op.Offset(image.Pt(x, y)).Push(gtx.Ops).Pop()
	return w(gtx)
}

// ---------------------------------------------------------------- icons (drawn, 16x16 design grid)

type Icon func(gtx layout.Context, s float32, c color.NRGBA)

func StrokePath(gtx layout.Context, c color.NRGBA, w float32, build func(p *clip.Path)) {
	var p clip.Path
	p.Begin(gtx.Ops)
	build(&p)
	paint.FillShape(gtx.Ops, c, clip.Stroke{Path: p.End(), Width: w}.Op())
}

func FillPath(gtx layout.Context, c color.NRGBA, build func(p *clip.Path)) {
	var p clip.Path
	p.Begin(gtx.Ops)
	build(&p)
	p.Close()
	paint.FillShape(gtx.Ops, c, clip.Outline{Path: p.End()}.Op())
}

func Pt(s, x, y float32) f32.Point { return f32.Pt(x*s, y*s) }

func Dot(gtx layout.Context, s, x, y, r float32, c color.NRGBA) {
	rr := image.Rect(int(math.Round(float64((x-r)*s))), int(math.Round(float64((y-r)*s))),
		int(math.Round(float64((x+r)*s))), int(math.Round(float64((y+r)*s))))
	paint.FillShape(gtx.Ops, c, clip.Ellipse(rr).Op(gtx.Ops))
}

var (
	IconPlay Icon = func(gtx layout.Context, s float32, c color.NRGBA) {
		FillPath(gtx, c, func(p *clip.Path) {
			p.MoveTo(Pt(s, 5, 3.5))
			p.LineTo(Pt(s, 12.5, 8))
			p.LineTo(Pt(s, 5, 12.5))
		})
	}
	IconPause Icon = func(gtx layout.Context, s float32, c color.NRGBA) {
		Fill(gtx, image.Rect(int(4*s), int(3.5*s), int(6.6*s), int(12.5*s)), c)
		Fill(gtx, image.Rect(int(9.4*s), int(3.5*s), int(12*s), int(12.5*s)), c)
	}
	IconStop Icon = func(gtx layout.Context, s float32, c color.NRGBA) {
		Fill(gtx, image.Rect(int(4*s), int(4*s), int(12*s), int(12*s)), c)
	}
	IconStepOver Icon = func(gtx layout.Context, s float32, c color.NRGBA) {
		StrokePath(gtx, c, 1.4*s, func(p *clip.Path) {
			p.MoveTo(Pt(s, 3, 9.5))
			p.CubeTo(Pt(s, 3, 3.5), Pt(s, 12, 2.8), Pt(s, 12.8, 8.2))
		})
		StrokePath(gtx, c, 1.4*s, func(p *clip.Path) {
			p.MoveTo(Pt(s, 10, 7.2))
			p.LineTo(Pt(s, 12.9, 8.6))
			p.LineTo(Pt(s, 14, 5.6))
		})
		Dot(gtx, s, 8, 13, 1.4, c)
	}
	IconStepInto Icon = func(gtx layout.Context, s float32, c color.NRGBA) {
		StrokePath(gtx, c, 1.4*s, func(p *clip.Path) {
			p.MoveTo(Pt(s, 8, 2.5))
			p.LineTo(Pt(s, 8, 9.5))
			p.MoveTo(Pt(s, 5, 6.8))
			p.LineTo(Pt(s, 8, 9.8))
			p.LineTo(Pt(s, 11, 6.8))
		})
		Dot(gtx, s, 8, 13.2, 1.4, c)
	}
	IconStepOut Icon = func(gtx layout.Context, s float32, c color.NRGBA) {
		StrokePath(gtx, c, 1.4*s, func(p *clip.Path) {
			p.MoveTo(Pt(s, 8, 10))
			p.LineTo(Pt(s, 8, 3))
			p.MoveTo(Pt(s, 5, 5.7))
			p.LineTo(Pt(s, 8, 2.7))
			p.LineTo(Pt(s, 11, 5.7))
		})
		Dot(gtx, s, 8, 13.2, 1.4, c)
	}
	IconBug Icon = func(gtx layout.Context, s float32, c color.NRGBA) {
		StrokePath(gtx, c, 1.3*s, func(p *clip.Path) {
			p.MoveTo(Pt(s, 4.6, 8.6))
			p.CubeTo(Pt(s, 4.6, 4.2), Pt(s, 11.4, 4.2), Pt(s, 11.4, 8.6))
			p.CubeTo(Pt(s, 11.4, 13.4), Pt(s, 4.6, 13.4), Pt(s, 4.6, 8.6))
			p.MoveTo(Pt(s, 8, 6.2))
			p.LineTo(Pt(s, 8, 12.2))
			for _, y := range []float32{8.6} {
				p.MoveTo(Pt(s, 2.2, y))
				p.LineTo(Pt(s, 4.6, y))
				p.MoveTo(Pt(s, 11.4, y))
				p.LineTo(Pt(s, 13.8, y))
			}
			p.MoveTo(Pt(s, 3.2, 4.6))
			p.LineTo(Pt(s, 5.2, 6))
			p.MoveTo(Pt(s, 12.8, 4.6))
			p.LineTo(Pt(s, 10.8, 6))
			p.MoveTo(Pt(s, 3.2, 13))
			p.LineTo(Pt(s, 5.2, 11.6))
			p.MoveTo(Pt(s, 12.8, 13))
			p.LineTo(Pt(s, 10.8, 11.6))
		})
	}
	IconGear Icon = func(gtx layout.Context, s float32, c color.NRGBA) {
		StrokePath(gtx, c, 1.4*s, func(p *clip.Path) {
			for i := 0; i < 8; i++ {
				a := float64(i) * math.Pi / 4
				cx, cy := 8+4.2*math.Cos(a), 8+4.2*math.Sin(a)
				ex, ey := 8+6.2*math.Cos(a), 8+6.2*math.Sin(a)
				p.MoveTo(Pt(s, float32(cx), float32(cy)))
				p.LineTo(Pt(s, float32(ex), float32(ey)))
			}
		})
		StrokePath(gtx, c, 1.4*s, func(p *clip.Path) {
			p.MoveTo(Pt(s, 12.2, 8))
			p.ArcTo(Pt(s, 8, 8), Pt(s, 8, 8), 2*math.Pi)
		})
		Dot(gtx, s, 8, 8, 1.6, c)
	}
	IconX Icon = func(gtx layout.Context, s float32, c color.NRGBA) {
		StrokePath(gtx, c, 1.4*s, func(p *clip.Path) {
			p.MoveTo(Pt(s, 4.5, 4.5))
			p.LineTo(Pt(s, 11.5, 11.5))
			p.MoveTo(Pt(s, 11.5, 4.5))
			p.LineTo(Pt(s, 4.5, 11.5))
		})
	}
	IconRun Icon = func(gtx layout.Context, s float32, c color.NRGBA) {
		FillPath(gtx, c, func(p *clip.Path) {
			p.MoveTo(Pt(s, 5.5, 4.5))
			p.LineTo(Pt(s, 11.5, 8))
			p.LineTo(Pt(s, 5.5, 11.5))
		})
	}
	IconChevron Icon = func(gtx layout.Context, s float32, c color.NRGBA) {
		StrokePath(gtx, c, 1.3*s, func(p *clip.Path) {
			p.MoveTo(Pt(s, 4.5, 6.5))
			p.LineTo(Pt(s, 8, 10))
			p.LineTo(Pt(s, 11.5, 6.5))
		})
	}
	IconExt Icon = func(gtx layout.Context, s float32, c color.NRGBA) {
		StrokePath(gtx, c, 1.2*s, func(p *clip.Path) {
			p.MoveTo(Pt(s, 6.5, 4))
			p.LineTo(Pt(s, 4, 4))
			p.LineTo(Pt(s, 4, 12))
			p.LineTo(Pt(s, 12, 12))
			p.LineTo(Pt(s, 12, 9.5))
			p.MoveTo(Pt(s, 9, 4))
			p.LineTo(Pt(s, 12, 4))
			p.LineTo(Pt(s, 12, 7))
			p.MoveTo(Pt(s, 12, 4))
			p.LineTo(Pt(s, 7.5, 8.5))
		})
	}
)

// drawIcon paints ic in a square of side px at the current origin.
func DrawIcon(gtx layout.Context, ic Icon, px int, c color.NRGBA) {
	ic(gtx, float32(px)/16, c)
}

var (
	IconUp Icon = func(gtx layout.Context, s float32, c color.NRGBA) {
		StrokePath(gtx, c, 1.3*s, func(p *clip.Path) {
			p.MoveTo(Pt(s, 4.5, 9.5))
			p.LineTo(Pt(s, 8, 6))
			p.LineTo(Pt(s, 11.5, 9.5))
		})
	}
	IconDown = IconChevron
)

// icons of the activity bar (the column at the far left), as in VS Code
var (
	IconFiles Icon = func(gtx layout.Context, s float32, c color.NRGBA) {
		StrokePath(gtx, c, 1.1*s, func(p *clip.Path) {
			// the page in front, its corner folded
			p.MoveTo(Pt(s, 5.5, 5))
			p.LineTo(Pt(s, 10.5, 5))
			p.LineTo(Pt(s, 13.5, 8))
			p.LineTo(Pt(s, 13.5, 15))
			p.LineTo(Pt(s, 5.5, 15))
			p.Close()
			p.MoveTo(Pt(s, 10.5, 5))
			p.LineTo(Pt(s, 10.5, 8))
			p.LineTo(Pt(s, 13.5, 8))
			// the page behind it
			p.MoveTo(Pt(s, 3, 12.5))
			p.LineTo(Pt(s, 3, 1.5))
			p.LineTo(Pt(s, 9.5, 1.5))
			p.LineTo(Pt(s, 11, 3))
		})
	}
	IconRunDebug Icon = func(gtx layout.Context, s float32, c color.NRGBA) {
		StrokePath(gtx, c, 1.1*s, func(p *clip.Path) {
			// a play triangle
			p.MoveTo(Pt(s, 2.5, 1.5))
			p.LineTo(Pt(s, 11, 6.5))
			p.MoveTo(Pt(s, 2.5, 1.5))
			p.LineTo(Pt(s, 2.5, 12))
			p.LineTo(Pt(s, 5, 10.5))
			// with a small bug at its corner
			p.MoveTo(Pt(s, 8, 11.5))
			p.CubeTo(Pt(s, 8, 8), Pt(s, 13.5, 8), Pt(s, 13.5, 11.5))
			p.CubeTo(Pt(s, 13.5, 15.2), Pt(s, 8, 15.2), Pt(s, 8, 11.5))
			p.MoveTo(Pt(s, 6.3, 11.5))
			p.LineTo(Pt(s, 8, 11.5))
			p.MoveTo(Pt(s, 13.5, 11.5))
			p.LineTo(Pt(s, 15.2, 11.5))
			p.MoveTo(Pt(s, 7, 8.6))
			p.LineTo(Pt(s, 8.6, 9.6))
			p.MoveTo(Pt(s, 14.5, 8.6))
			p.LineTo(Pt(s, 12.9, 9.6))
			p.MoveTo(Pt(s, 10.75, 9.6))
			p.LineTo(Pt(s, 10.75, 14.4))
		})
	}
)

// icons of the folder tree's header, as in VS Code's explorer
var (
	IconNewFile Icon = func(gtx layout.Context, s float32, c color.NRGBA) {
		StrokePath(gtx, c, 1.2*s, func(p *clip.Path) {
			p.MoveTo(Pt(s, 9, 13.5))
			p.LineTo(Pt(s, 3.5, 13.5))
			p.LineTo(Pt(s, 3.5, 2.5))
			p.LineTo(Pt(s, 8.5, 2.5))
			p.LineTo(Pt(s, 11.5, 5.5))
			p.LineTo(Pt(s, 11.5, 8))
			p.MoveTo(Pt(s, 12, 10))
			p.LineTo(Pt(s, 12, 15))
			p.MoveTo(Pt(s, 9.5, 12.5))
			p.LineTo(Pt(s, 14.5, 12.5))
		})
	}
	IconNewFolder Icon = func(gtx layout.Context, s float32, c color.NRGBA) {
		StrokePath(gtx, c, 1.2*s, func(p *clip.Path) {
			p.MoveTo(Pt(s, 8.5, 12.5))
			p.LineTo(Pt(s, 1.5, 12.5))
			p.LineTo(Pt(s, 1.5, 3.5))
			p.LineTo(Pt(s, 5.5, 3.5))
			p.LineTo(Pt(s, 7, 5))
			p.LineTo(Pt(s, 13.5, 5))
			p.LineTo(Pt(s, 13.5, 8))
			p.MoveTo(Pt(s, 12, 9.5))
			p.LineTo(Pt(s, 12, 14.5))
			p.MoveTo(Pt(s, 9.5, 12))
			p.LineTo(Pt(s, 14.5, 12))
		})
	}
	IconRefresh Icon = func(gtx layout.Context, s float32, c color.NRGBA) {
		StrokePath(gtx, c, 1.3*s, func(p *clip.Path) {
			p.MoveTo(Pt(s, 12.8, 8))
			p.ArcTo(Pt(s, 8, 8), Pt(s, 8, 8), 1.6*math.Pi)
		})
		FillPath(gtx, c, func(p *clip.Path) {
			p.MoveTo(Pt(s, 10.2, 2.2))
			p.LineTo(Pt(s, 14.2, 3.4))
			p.LineTo(Pt(s, 11.6, 6.4))
		})
	}
	IconCollapse Icon = func(gtx layout.Context, s float32, c color.NRGBA) {
		StrokePath(gtx, c, 1.2*s, func(p *clip.Path) {
			p.MoveTo(Pt(s, 5, 2.5))
			p.LineTo(Pt(s, 13.5, 2.5))
			p.LineTo(Pt(s, 13.5, 11))
			p.MoveTo(Pt(s, 2.5, 5))
			p.LineTo(Pt(s, 11, 5))
			p.LineTo(Pt(s, 11, 13.5))
			p.LineTo(Pt(s, 2.5, 13.5))
			p.Close()
			p.MoveTo(Pt(s, 4.5, 9.2))
			p.LineTo(Pt(s, 9, 9.2))
		})
	}
	IconPlus Icon = func(gtx layout.Context, s float32, c color.NRGBA) {
		StrokePath(gtx, c, 1.3*s, func(p *clip.Path) {
			p.MoveTo(Pt(s, 8, 3))
			p.LineTo(Pt(s, 8, 13))
			p.MoveTo(Pt(s, 3, 8))
			p.LineTo(Pt(s, 13, 8))
		})
	}
	IconTrash Icon = func(gtx layout.Context, s float32, c color.NRGBA) {
		StrokePath(gtx, c, 1.2*s, func(p *clip.Path) {
			p.MoveTo(Pt(s, 2.5, 4))
			p.LineTo(Pt(s, 13.5, 4))
			p.MoveTo(Pt(s, 6, 4))
			p.LineTo(Pt(s, 6.5, 2.2))
			p.LineTo(Pt(s, 9.5, 2.2))
			p.LineTo(Pt(s, 10, 4))
			p.MoveTo(Pt(s, 4, 4))
			p.LineTo(Pt(s, 4.8, 13.8))
			p.LineTo(Pt(s, 11.2, 13.8))
			p.LineTo(Pt(s, 12, 4))
			p.MoveTo(Pt(s, 6.8, 6.5))
			p.LineTo(Pt(s, 7, 11.5))
			p.MoveTo(Pt(s, 9.2, 6.5))
			p.LineTo(Pt(s, 9, 11.5))
		})
	}
)

// Measure lays out w into a discarded macro and returns its size.
func Measure(gtx layout.Context, w layout.Widget) layout.Dimensions {
	m := op.Record(gtx.Ops)
	d := w(gtx)
	m.Stop()
	return d
}

// more views of the activity bar: search, outline, source control
var (
	IconSearch Icon = func(gtx layout.Context, s float32, c color.NRGBA) {
		StrokePath(gtx, c, 1.2*s, func(p *clip.Path) {
			cx, cy, r := float32(6.5), float32(6.5), float32(4.5)
			p.MoveTo(Pt(s, cx+r, cy))
			for i := 1; i <= 24; i++ {
				a := float64(i) / 24 * 2 * math.Pi
				p.LineTo(Pt(s, cx+r*float32(math.Cos(a)), cy+r*float32(math.Sin(a))))
			}
			p.MoveTo(Pt(s, 9.8, 9.8))
			p.LineTo(Pt(s, 14.5, 14.5))
		})
	}
	IconOutline Icon = func(gtx layout.Context, s float32, c color.NRGBA) {
		StrokePath(gtx, c, 1.2*s, func(p *clip.Path) {
			for _, l := range [][3]float32{{1.5, 14.5, 2.5}, {4.5, 14.5, 6.5}, {4.5, 14.5, 10.5}, {1.5, 14.5, 14}} {
				p.MoveTo(Pt(s, l[0], l[2]))
				p.LineTo(Pt(s, l[1], l[2]))
			}
		})
	}
	// three squares and one set apart, as the extensions view is drawn elsewhere
	IconExtensions Icon = func(gtx layout.Context, s float32, c color.NRGBA) {
		StrokePath(gtx, c, 1.2*s, func(p *clip.Path) {
			box := func(x, y, w float32) {
				p.MoveTo(Pt(s, x, y))
				p.LineTo(Pt(s, x+w, y))
				p.LineTo(Pt(s, x+w, y+w))
				p.LineTo(Pt(s, x, y+w))
				p.LineTo(Pt(s, x, y))
			}
			box(2, 8.5, 5.5)
			box(8.5, 8.5, 5.5)
			box(2, 2, 5.5)
			box(9.5, 1.5, 4.5)
		})
	}
	// a cloud, for extension tabs
	IconCloud Icon = func(gtx layout.Context, s float32, c color.NRGBA) {
		StrokePath(gtx, c, 1.2*s, func(p *clip.Path) {
			arc := func(cx, cy, r float32, a0, a1 float64, move bool) {
				for i := 0; i <= 12; i++ {
					a := a0 + (a1-a0)*float64(i)/12
					pt := Pt(s, cx+r*float32(math.Cos(a)), cy+r*float32(math.Sin(a)))
					if i == 0 && move {
						p.MoveTo(pt)
					} else {
						p.LineTo(pt)
					}
				}
			}
			arc(4.5, 10, 3, math.Pi/2, 3*math.Pi/2, true)
			arc(8, 6.5, 4, math.Pi, 2*math.Pi, false)
			arc(12, 10, 3, -math.Pi/2, math.Pi/2, false)
			p.LineTo(Pt(s, 4.5, 13))
		})
	}
	// a prompt: > and _
	IconTerminal Icon = func(gtx layout.Context, s float32, c color.NRGBA) {
		StrokePath(gtx, c, 1.2*s, func(p *clip.Path) {
			p.MoveTo(Pt(s, 2.5, 4))
			p.LineTo(Pt(s, 6.5, 8))
			p.LineTo(Pt(s, 2.5, 12))
			p.MoveTo(Pt(s, 8, 12.5))
			p.LineTo(Pt(s, 13.5, 12.5))
		})
	}
	IconGit Icon = func(gtx layout.Context, s float32, c color.NRGBA) {
		StrokePath(gtx, c, 1.2*s, func(p *clip.Path) {
			circle := func(cx, cy float32) {
				r := float32(1.8)
				p.MoveTo(Pt(s, cx+r, cy))
				for i := 1; i <= 16; i++ {
					a := float64(i) / 16 * 2 * math.Pi
					p.LineTo(Pt(s, cx+r*float32(math.Cos(a)), cy+r*float32(math.Sin(a))))
				}
			}
			circle(4, 3)
			circle(4, 13)
			circle(12, 5)
			p.MoveTo(Pt(s, 4, 4.8))
			p.LineTo(Pt(s, 4, 11.2))
			p.MoveTo(Pt(s, 12, 6.8))
			p.CubeTo(Pt(s, 12, 9.5), Pt(s, 5, 8.5), Pt(s, 4.4, 11.3))
		})
	}
)
