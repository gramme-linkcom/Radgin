package main

import (
	"image"
	"image/color"
	"path/filepath"
	"strings"

	"gioui.org/f32"
	"gioui.org/gesture"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/widget"

	"radgin/theme"
)

// ---------------------------------------------------------------- the model's structure, drawn as a flowchart

type graphUI struct {
	g     *modelGraph
	err   string
	busy  bool
	list  layout.List
	hx    int // horizontal scroll, px
	drag  gesture.Drag
	from  f32.Point
	hx0   int
	moved bool
	hover []widget.Clickable
	pick  int // the node whose details show, +1 (0: none)
}

// opColor colours ONNX operators by family.
func opColor(op string) color.NRGBA {
	switch {
	case strings.HasPrefix(op, "Conv"):
		return theme.RGB(0x4a7bf7)
	case op == "MatMul" || op == "Gemm" || strings.HasPrefix(op, "Linear") || strings.HasPrefix(op, "Embedding"):
		return theme.RGB(0x9b6bd6)
	case strings.Contains(op, "Norm"):
		return theme.RGB(0x3fa34d)
	case op == "Relu" || op == "Gelu" || op == "Sigmoid" || op == "Tanh" || op == "Softmax" || op == "Erf" || op == "LeakyRelu" || op == "Silu" || op == "HardSwish":
		return theme.RGB(0xd08a2b)
	case strings.Contains(op, "Pool"):
		return theme.RGB(0x2f9aa8)
	case op == "Add" || op == "Mul" || op == "Sub" || op == "Div" || op == "Concat" || op == "Pow" || op == "Sqrt":
		return theme.RGB(0x7d7a70)
	}
	return theme.RGB(0x5b6270)
}

// buildGraph works out the graph in the background, once.
func (u *UI) buildGraph(d *dataView) {
	gv := &d.graph
	if gv.g != nil || gv.busy || gv.err != "" {
		return
	}
	gv.busy = true
	path, tens := d.path, d.tens
	go func() {
		var g *modelGraph
		var err error
		if strings.EqualFold(filepath.Ext(path), ".onnx") {
			g, err = onnxGraph(path)
		} else {
			g = ptGraph(tens)
		}
		u.post(func() {
			gv.busy = false
			if err != nil {
				gv.err = err.Error()
				return
			}
			gv.g = g
			gv.hx = -1 // centre it on the first draw
		})
	}()
}

func (u *UI) modelChart(gtx layout.Context, d *dataView, top int) {
	gv := &d.graph
	size := gtx.Constraints.Max
	u.buildGraph(d)
	msg := ""
	switch {
	case gv.err != "":
		msg = gv.err
	case gv.g == nil:
		msg = tr("構造を組み立てています…")
	case len(gv.g.nodes) == 0:
		msg = tr("描くものがありません")
	}
	if msg != "" {
		theme.At(gtx, gtx.Dp(12), top+gtx.Dp(10), func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg3, msg)
		})
		return
	}
	g := gv.g
	onnx := strings.EqualFold(filepath.Ext(d.path), ".onnx")
	bw, rowH, boxH := gtx.Dp(150), gtx.Dp(58), gtx.Dp(36)
	if !onnx {
		bw, rowH, boxH = gtx.Dp(340), gtx.Dp(40), gtx.Dp(28)
	}
	totalW := int(g.width * float32(bw))
	viewW := size.X
	maxHx := max(totalW+gtx.Dp(40)-viewW, 0)
	if gv.hx < 0 {
		gv.hx = maxHx / 2
	}
	area := image.Rect(0, top, size.X, size.Y)
	// drag sideways to pan (the wheel scrolls down)
	for {
		ev, ok := gv.drag.Update(gtx.Metric, gtx.Source, gesture.Horizontal)
		if !ok {
			break
		}
		switch ev.Kind {
		case pointer.Press:
			gv.from, gv.hx0, gv.moved = ev.Position, gv.hx, false
		case pointer.Drag:
			gv.hx = gv.hx0 - int(ev.Position.X-gv.from.X)
			gv.moved = true
		}
	}
	gv.hx = min(max(gv.hx, 0), maxHx)
	left := gtx.Dp(20) - gv.hx
	if totalW+gtx.Dp(40) < viewW {
		left = (viewW - totalW) / 2
	}
	cx := func(i int) float32 { return float32(left) + g.nodes[i].x*float32(bw) + float32(bw)/2 }
	if len(gv.hover) < len(g.nodes) {
		gv.hover = make([]widget.Clickable, len(g.nodes))
	}
	st := clip.Rect(area).Push(gtx.Ops)
	gv.drag.Add(gtx.Ops)
	pointer.CursorGrab.Add(gtx.Ops)
	st.Pop()
	gv.list.Axis = layout.Vertical
	theme.At(gtx, 0, top, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints = layout.Exact(area.Size())
		return gv.list.Layout(gtx, len(g.rows), func(gtx layout.Context, r int) layout.Dimensions {
			cy := float32(rowH) / 2
			half := float32(boxH) / 2
			// the edges that pass through or end in this row, under the boxes
			w := float32(gtx.Dp(1)) * 1.4
			for _, k := range g.byRow[r] {
				e := g.edges[k]
				lp, lc := g.nodes[e.from].layer, g.nodes[e.to].layer
				xp, xc := cx(e.from), cx(e.to)
				// an edge that skips rows goes round the boxes on the right
				side := max(xp, xc) + float32(bw)/2 - float32(gtx.Dp(2)) + float32(k%3)*float32(gtx.Dp(4))
				at := func(l float32) float32 {
					switch {
					case lc == lp:
						return xc
					case lc-lp > 1 && l > float32(lp) && l < float32(lc):
						return side
					case l <= float32(lp):
						return xp
					case l >= float32(lc):
						return xc
					}
					return xp + (xc-xp)*(l-float32(lp))/float32(lc-lp)
				}
				fr := float32(r)
				theme.StrokePath(gtx, theme.Alpha(theme.Fg3, 0xb0), w, func(p *clip.Path) {
					if r > lp {
						p.MoveTo(f32.Pt(at(fr-0.5), 0))
						if r == lc {
							p.LineTo(f32.Pt(at(fr), cy-half))
						} else {
							p.LineTo(f32.Pt(at(fr), cy))
						}
					}
					if r < lc {
						if r == lp {
							p.MoveTo(f32.Pt(at(fr), cy+half))
						} else {
							p.MoveTo(f32.Pt(at(fr), cy))
						}
						p.LineTo(f32.Pt(at(fr+0.5), float32(rowH)))
					}
				})
				if r == lc {
					x, y := at(fr), cy-half
					a := float32(gtx.Dp(4))
					theme.FillPath(gtx, theme.Fg3, func(p *clip.Path) {
						p.MoveTo(f32.Pt(x-a, y-a*1.4))
						p.LineTo(f32.Pt(x+a, y-a*1.4))
						p.LineTo(f32.Pt(x, y))
					})
				}
			}
			for _, i := range g.rows[r] {
				n := g.nodes[i]
				x := int(cx(i)) - bw/2 + gtx.Dp(6)
				bwi := bw - gtx.Dp(12)
				if n.kind == gGroup {
				}
				box := image.Rect(x, int(cy-half), x+bwi, int(cy+half))
				col := opColor(n.label)
				switch n.kind {
				case gIO:
					col = theme.RGB(0x3a3f4a)
				case gGroup:
					col = theme.Bg2
				}
				c := &gv.hover[i]
				if c.Clicked(gtx) && !gv.moved {
					if gv.pick == i+1 {
						gv.pick = 0
					} else {
						gv.pick = i + 1
					}
				}
				if gv.pick == i+1 {
					theme.StrokeRound(gtx, box.Inset(-gtx.Dp(3)), gtx.Dp(8), 2, theme.Amber)
				}
				theme.At(gtx, box.Min.X, box.Min.Y, func(gtx layout.Context) layout.Dimensions {
					return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						rr := image.Rectangle{Max: box.Size()}
						fill := theme.Alpha(col, 0x50)
						if n.kind == gGroup {
							fill = theme.Bg1
						}
						theme.FillRound(gtx, rr, gtx.Dp(6), theme.Bg1)
						theme.FillRound(gtx, rr, gtx.Dp(6), fill)
						bd := col
						if c.Hovered() {
							bd = theme.Fg2
						}
						if n.kind == gGroup {
							bd = theme.Line2
						}
						theme.StrokeRound(gtx, rr, gtx.Dp(6), 1, bd)
						label, sub := n.label, n.sub
						if n.kind == gGroup {
							label = "▾ " + label
						}
						one := sub == "" || !c.Hovered() && onnx && n.kind == gOp
						ly := (rr.Dy() - gtx.Dp(16)) / 2
						if !one {
							ly = gtx.Dp(2)
						}
						theme.At(gtx, gtx.Dp(8), ly, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Max.X = rr.Dx() - gtx.Dp(12)
							f := u.f.UIBold
							if n.kind == gGroup {
								f = u.f.UI
							}
							return theme.Label(gtx, u.f.Shaper, f, 12, theme.Fg, label)
						})
						if !one {
							theme.At(gtx, gtx.Dp(8), rr.Dy()/2, func(gtx layout.Context) layout.Dimensions {
								gtx.Constraints.Max.X = rr.Dx() - gtx.Dp(12)
								return theme.Label(gtx, u.f.Shaper, u.f.UI, 10.5, theme.Fg2, sub)
							})
						}
						return layout.Dimensions{Size: rr.Max}
					})
				})
			}
			return layout.Dimensions{Size: image.Pt(size.X, rowH)}
		})
	})
	if p := gv.pick - 1; p >= 0 && p < len(g.nodes) {
		u.nodeDetails(gtx, g.nodes[p], top)
	}
	if g.note != "" {
		theme.At(gtx, gtx.Dp(12), size.Y-gtx.Dp(22), func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 11.5, theme.Fg3, g.note)
		})
	}
}

// nodeDetails is the panel at the right for the picked box.
func (u *UI) nodeDetails(gtx layout.Context, n gNode, top int) {
	size := gtx.Constraints.Max
	pw := min(gtx.Dp(340), size.X/2)
	x := size.X - pw
	r := image.Rect(x, top, size.X, size.Y)
	theme.Fill(gtx, r, theme.Bg2)
	theme.Fill(gtx, image.Rect(x, top, x+1, size.Y), theme.Line)
	pad := gtx.Dp(12)
	lines := append([]string{n.sub}, n.info...)
	if len(n.info) == 0 && n.kind != gGroup {
		lines = append(lines, tr("（ほかの情報はありません）"))
	}
	y := top + gtx.Dp(10)
	theme.At(gtx, x+pad, y, func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, u.f.Shaper, u.f.UIBold, 14, opColor(n.label), n.label)
	})
	y += gtx.Dp(26)
	for _, l := range lines {
		if l == "" {
			continue
		}
		l := l
		d := theme.At(gtx, x+pad, y, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = pw - 2*pad
			return theme.WrapLabel(gtx, u.f.Shaper, u.f.Mono, 11.5, theme.Fg2, l)
		})
		y += d.Size.Y + gtx.Dp(6)
		if y > size.Y {
			break
		}
	}
}
