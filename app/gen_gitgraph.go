package main

import (
	"image"
	"math"
	"strings"

	"gioui.org/f32"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"

	"radgin/theme"
)

// ---------------------------------------------------------------- the commit graph (git log --graph), under the changed files

// graphRow is one line of `git log --graph`: the lanes drawn as text
// (*, |, /, \, _) and, on commit lines, the commit.
type graphRow struct {
	lanes                     string
	hash, refs, subj, who, at string
}

type gitGraph struct {
	rows []graphRow
	list layout.List
	btn  []widget.Clickable
	sel  int // the commit row shown in full, or -1
}

const logSep = "\x01"

// parseGraph reads `git log --graph --format=<logSep>%h<logSep>%d...`.
func parseGraph(out string) []graphRow {
	var rows []graphRow
	for _, l := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if l == "" {
			continue
		}
		f := strings.Split(l, logSep)
		r := graphRow{lanes: strings.TrimRight(f[0], " ")}
		if len(f) >= 6 {
			r.lanes = f[0]
			r.hash, r.refs, r.subj, r.who, r.at = f[1], strings.TrimSpace(f[2]), f[3], f[4], f[5]
			r.refs = strings.TrimSuffix(strings.TrimPrefix(r.refs, "("), ")")
		}
		rows = append(rows, r)
	}
	return rows
}

// gitLog reads the last commits of all branches (with gitStatus).
func gitLog(root string) []graphRow {
	out, err := gitCmd(root, "log", "--graph", "--all", "--date-order", "-n", "300",
		"--format="+logSep+"%h"+logSep+"%d"+logSep+"%s"+logSep+"%an"+logSep+"%ar")
	if err != nil {
		return nil
	}
	return parseGraph(string(out))
}

var laneColors = []uint32{0x4fc1ff, 0xf0a04b, 0x73c991, 0xe06c75, 0xc678dd, 0xe5c07b, 0x56b6c2}

// drawLanes draws the graph characters of one row as lines and dots.
func drawLanes(gtx layout.Context, lanes string, cw, h int) {
	half := float32(cw) / 2
	w := float32(gtx.Dp(1)) * 1.6
	for i, ch := range lanes {
		col := theme.RGB(laneColors[(i/2)%len(laneColors)])
		x := float32(i*cw) + half
		switch ch {
		case '|':
			theme.StrokePath(gtx, col, w, func(p *clip.Path) {
				p.MoveTo(f32.Pt(x, 0))
				p.LineTo(f32.Pt(x, float32(h)))
			})
		case '/':
			theme.StrokePath(gtx, col, w, func(p *clip.Path) {
				p.MoveTo(f32.Pt(x+half, 0))
				p.LineTo(f32.Pt(x-half, float32(h)))
			})
		case '\\':
			col = theme.RGB(laneColors[((i-1)/2)%len(laneColors)])
			theme.StrokePath(gtx, col, w, func(p *clip.Path) {
				p.MoveTo(f32.Pt(x-half, 0))
				p.LineTo(f32.Pt(x+half, float32(h)))
			})
		case '_':
			theme.StrokePath(gtx, col, w, func(p *clip.Path) {
				p.MoveTo(f32.Pt(x-half, float32(h)))
				p.LineTo(f32.Pt(x+half, float32(h)))
			})
		case '*':
			theme.StrokePath(gtx, col, w, func(p *clip.Path) {
				p.MoveTo(f32.Pt(x, 0))
				p.LineTo(f32.Pt(x, float32(h)))
			})
			r := float32(gtx.Dp(4))
			cy := float32(h) / 2
			e := image.Rect(int(x-r), int(cy-r), int(x+r), int(cy+r))
			paint.FillShape(gtx.Ops, theme.Bg2, clip.Ellipse(e).Op(gtx.Ops))
			theme.StrokePath(gtx, col, w, func(p *clip.Path) {
				for k := 0; k <= 16; k++ {
					a := float64(k) / 16 * 6.283185
					pt := f32.Pt(x+r*float32(math.Cos(a)), cy+r*float32(math.Sin(a)))
					if k == 0 {
						p.MoveTo(pt)
					} else {
						p.LineTo(pt)
					}
				}
			})
		}
	}
}

// graphView lists the commits with their lanes in the rect below y.
func (u *UI) graphView(gtx layout.Context, gg *gitGraph, y int) {
	size := gtx.Constraints.Max
	pad := gtx.Dp(12)
	theme.Fill(gtx, image.Rect(0, y, size.X, y+1), theme.Line)
	theme.At(gtx, pad, y+gtx.Dp(6), func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, u.f.Shaper, u.f.UIBold, 11.5, theme.Fg2, tr("履歴（グラフ）"))
	})
	y += gtx.Dp(28)
	if len(gg.rows) == 0 {
		theme.At(gtx, pad, y, func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg3, tr("コミットはまだありません"))
		})
		return
	}
	if len(gg.btn) < len(gg.rows) {
		gg.btn = make([]widget.Clickable, len(gg.rows)+16)
	}
	cw := gtx.Dp(9)
	gg.list.Axis = layout.Vertical
	theme.At(gtx, 0, y, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints = layout.Exact(image.Pt(size.X, max(size.Y-y, 0)))
		return gg.list.Layout(gtx, len(gg.rows), func(gtx layout.Context, i int) layout.Dimensions {
			r := gg.rows[i]
			h := gtx.Dp(24)
			if r.hash == "" {
				h = gtx.Dp(10) // a row of lanes only
			}
			open := gg.sel == i && r.hash != ""
			if open {
				h = gtx.Dp(62)
			}
			c := &gg.btn[i]
			if c.Clicked(gtx) && r.hash != "" {
				if gg.sel == i {
					gg.sel = -1
				} else {
					gg.sel = i
				}
			}
			return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				full := image.Rect(0, 0, size.X, h)
				if c.Hovered() && r.hash != "" {
					theme.Fill(gtx, full, theme.Bg3)
				}
				st := clip.Rect(full).Push(gtx.Ops)
				func() {
					gtx := gtx
					lh := h
					if open {
						lh = gtx.Dp(24)
					}
					st := clip.Rect{Min: image.Pt(pad/2, 0), Max: image.Pt(size.X, h)}.Push(gtx.Ops)
					defer st.Pop()
					defer op.Offset(image.Pt(pad/2, 0)).Push(gtx.Ops).Pop()
					drawLanes(gtx, r.lanes, cw, lh)
					if open {
						// the lanes go on through the details
						st := op.Offset(image.Pt(0, lh)).Push(gtx.Ops)
						drawLanes(gtx, strings.NewReplacer("*", "|", "/", " ", "\\", " ", "_", " ").Replace(r.lanes), cw, h-lh)
						st.Pop()
					}
				}()
				if r.hash != "" {
					x := pad/2 + len(strings.TrimRight(r.lanes, " "))*cw + gtx.Dp(6)
					tx := x
					if r.refs != "" {
						for _, ref := range strings.Split(r.refs, ", ") {
							ref = strings.TrimPrefix(ref, "HEAD -> ")
							col := theme.RGB(0x73c991)
							if strings.HasPrefix(ref, "origin/") {
								col = theme.RGB(0x4fc1ff)
							} else if strings.HasPrefix(ref, "tag: ") {
								col = theme.RGB(0xe5c07b)
							}
							d := theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions {
								return theme.Label(gtx, u.f.Shaper, u.f.UI, 10.5, col, ref)
							})
							rr := image.Rect(tx, gtx.Dp(4), tx+d.Size.X+gtx.Dp(8), gtx.Dp(20))
							theme.StrokeRound(gtx, rr, gtx.Dp(8), 1, col)
							theme.At(gtx, tx+gtx.Dp(4), gtx.Dp(5), func(gtx layout.Context) layout.Dimensions {
								return theme.Label(gtx, u.f.Shaper, u.f.UI, 10.5, col, ref)
							})
							tx += rr.Dx() + gtx.Dp(4)
						}
					}
					theme.At(gtx, tx, gtx.Dp(4), func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Max.X = max(size.X-tx-pad, 0)
						return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg, r.subj)
					})
					if open {
						for k, s := range []string{r.hash + "  " + r.who, r.at} {
							s := s
							theme.At(gtx, x, gtx.Dp(24)+k*gtx.Dp(18), func(gtx layout.Context) layout.Dimensions {
								gtx.Constraints.Max.X = max(size.X-x-pad, 0)
								return theme.Label(gtx, u.f.Shaper, u.f.Mono, 11, theme.Fg3, s)
							})
						}
					}
					pointer.CursorPointer.Add(gtx.Ops)
				}
				st.Pop()
				return layout.Dimensions{Size: full.Max}
			})
		})
	})
}
