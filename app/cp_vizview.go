package main

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"sort"
	"strconv"

	"gioui.org/f32"
	"gioui.org/gesture"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"radgin/theme"
)

// ---------------------------------------------------------------- input visualizer: view
//
// The "図" tab draws a sample or the custom input as a graph (vertices
// can be dragged), a grid or points on a plane.

type vizState struct {
	src      int // -1: the custom input of the Run tab; otherwise a sample
	mode     vizKind
	directed bool
	connect  bool // points: join them in order

	key    string
	data   vizData
	msg    string
	pos    []f32.Point // graph vertices, in [0,1]²
	layers int

	srcBtns              []widget.Clickable
	modeBtns             [4]widget.Clickable
	bDir, bConn, bLayout widget.Clickable

	drag     gesture.Drag
	dragNode int
	hoverPt  image.Point
	hoverOn  bool

	// mapping of the last frame, for pointer hit tests
	pad, scaleX, scaleY float32
	offX, offY          float32
}

func (u *UI) vizInput() string {
	v := &u.viz
	if v.src >= 0 && v.src < len(u.cards) {
		return u.cards[v.src].in.Text()
	}
	return u.runIn.Text()
}

func (u *UI) vizPanel(gtx layout.Context) layout.Dimensions {
	v := &u.viz
	if v.src >= len(u.cards) {
		v.src = -1
	}
	// controls
	for len(v.srcBtns) < len(u.cards)+1 {
		v.srcBtns = append(v.srcBtns, widget.Clickable{})
	}
	for i := 0; i <= len(u.cards); i++ {
		if v.srcBtns[i].Clicked(gtx) {
			v.src = i - 1
		}
	}
	for i := range v.modeBtns {
		if v.modeBtns[i].Clicked(gtx) {
			v.mode = vizKind(i)
		}
	}
	if v.bDir.Clicked(gtx) {
		v.directed = !v.directed
	}
	if v.bConn.Clicked(gtx) {
		v.connect = !v.connect
	}
	if v.bLayout.Clicked(gtx) {
		v.key = "" // lay the graph out again
	}
	in := u.vizInput()
	if key := fmt.Sprint(v.mode, "\x00", in); key != v.key {
		v.key = key
		v.data, v.msg = parseViz(in, v.mode)
		v.pos = nil
		if v.data.kind == vizGraph {
			v.pos = layoutGraph(v.data)
			v.layers = maxDepthOf(v.pos)
		}
		v.dragNode = -1
	}

	chip := func(c *widget.Clickable, text string, on bool) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			col := theme.Fg3
			if on {
				col = theme.Amber
			}
			return u.button(gtx, c, btnOpt{text: text, h: 26, color: col, textSz: 12})
		})
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: 10, Right: 10, Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				ch := []layout.FlexChild{
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return theme.Label(gtx, u.f.Shaper, u.f.UI, 11, theme.Fg4, tr("入力"))
						})
					}),
				}
				for i := range u.cards {
					ch = append(ch, chip(&v.srcBtns[i+1], tr("サンプル")+strconv.Itoa(i+1), v.src == i))
				}
				ch = append(ch, chip(&v.srcBtns[0], tr("カスタム"), v.src == -1))
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx, ch...)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: 10, Right: 10, Top: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				names := []string{tr("自動"), tr("グラフ"), tr("グリッド"), tr("点")}
				ch := []layout.FlexChild{
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return theme.Label(gtx, u.f.Shaper, u.f.UI, 11, theme.Fg4, tr("種類"))
						})
					}),
				}
				for i, n := range names {
					ch = append(ch, chip(&v.modeBtns[i], n, v.mode == vizKind(i)))
				}
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx, ch...)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			var opts []layout.FlexChild
			switch v.data.kind {
			case vizGraph:
				opts = []layout.FlexChild{chip(&v.bDir, tr("有向"), v.directed), chip(&v.bLayout, tr("並べ直す"), false)}
			case vizPoints:
				opts = []layout.FlexChild{chip(&v.bConn, tr("順に線で結ぶ"), v.connect)}
			default:
				return layout.Dimensions{}
			}
			return layout.Inset{Left: 10, Right: 10, Top: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				ch := []layout.FlexChild{layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return theme.Label(gtx, u.f.Shaper, u.f.UI, 11, theme.Fg4, tr("表示"))
					})
				})}
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx, append(ch, opts...)...)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: 14, Right: 10, Top: 4, Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				s, c := v.data.note, theme.Fg3
				if v.msg != "" {
					s, c = v.msg, theme.WA
				}
				if s2 := u.vizHoverText(); s2 != "" && v.msg == "" {
					s += "    " + s2
				}
				return theme.Label(gtx, u.f.Shaper, u.f.Mono, 11.5, c, s)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			size := gtx.Constraints.Max
			theme.Fill(gtx, image.Rectangle{Max: size}, theme.Bg1)
			if v.msg != "" {
				return layout.Dimensions{Size: size}
			}
			defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
			u.vizPointer(gtx, size)
			switch v.data.kind {
			case vizGraph:
				u.drawGraph(gtx, size)
			case vizGrid:
				u.drawGrid(gtx, size)
			case vizPoints:
				u.drawPoints(gtx, size)
			}
			return layout.Dimensions{Size: size}
		}),
	)
}

// ---------------------------------------------------------------- pointer

func (u *UI) vizPointer(gtx layout.Context, size image.Point) {
	v := &u.viz
	for {
		ev, ok := v.drag.Update(gtx.Metric, gtx.Source, gesture.Both)
		if !ok {
			break
		}
		p := ev.Position
		switch ev.Kind {
		case pointer.Press:
			v.dragNode = -1
			if v.data.kind == vizGraph {
				best, bestD := -1, float32(gtx.Dp(18))
				for i, q := range v.pos {
					s := v.toScreen(q)
					if d := float32(math.Hypot(float64(s.X-p.X), float64(s.Y-p.Y))); d < bestD {
						best, bestD = i, d
					}
				}
				v.dragNode = best
			}
		case pointer.Drag:
			if v.dragNode >= 0 && v.dragNode < len(v.pos) {
				v.pos[v.dragNode] = v.fromScreen(p)
			}
		case pointer.Release, pointer.Cancel:
			v.dragNode = -1
		}
	}
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: v, Kinds: pointer.Move | pointer.Leave | pointer.Enter})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok {
			v.hoverOn = e.Kind != pointer.Leave
			v.hoverPt = image.Pt(int(e.Position.X), int(e.Position.Y))
		}
	}
	st := clip.Rect{Max: size}.Push(gtx.Ops)
	v.drag.Add(gtx.Ops)
	event.Op(gtx.Ops, v)
	if v.data.kind == vizGraph {
		pointer.CursorGrab.Add(gtx.Ops)
	} else {
		pointer.CursorCrosshair.Add(gtx.Ops)
	}
	st.Pop()
}

func (v *vizState) toScreen(p f32.Point) f32.Point {
	return f32.Pt(v.offX+p.X*v.scaleX, v.offY+p.Y*v.scaleY)
}

func (v *vizState) fromScreen(p f32.Point) f32.Point {
	if v.scaleX == 0 || v.scaleY == 0 {
		return p
	}
	return f32.Pt((p.X-v.offX)/v.scaleX, (p.Y-v.offY)/v.scaleY)
}

// vizHoverText describes what is under the mouse (grid cell, point).
func (u *UI) vizHoverText() string {
	v := &u.viz
	if !v.hoverOn || v.scaleX == 0 {
		return ""
	}
	q := v.fromScreen(f32.Pt(float32(v.hoverPt.X), float32(v.hoverPt.Y)))
	switch v.data.kind {
	case vizGrid:
		r, c := int(math.Floor(float64(q.Y))), int(math.Floor(float64(q.X)))
		if r < 0 || r >= len(v.data.cells) || c < 0 || c >= len(v.data.cells[r]) {
			return ""
		}
		return fmt.Sprintf("(%d, %d) = %s   [1-indexed: (%d, %d)]", r, c, v.data.cells[r][c], r+1, c+1)
	case vizPoints:
		return fmt.Sprintf("x = %.4g, y = %.4g", q.X, q.Y)
	}
	return ""
}

// ---------------------------------------------------------------- graph

// layoutGraph places vertices: trees in layers from vertex 0, other graphs
// with a force-directed layout. Positions are in [0,1]².
func layoutGraph(d vizData) []f32.Point {
	n := d.n
	pos := make([]f32.Point, n)
	if n == 0 {
		return pos
	}
	adj := make([][]int, n)
	for _, e := range d.edges {
		adj[e.a] = append(adj[e.a], e.b)
		adj[e.b] = append(adj[e.b], e.a)
	}
	if d.tree {
		depth := make([]int, n)
		seen := make([]bool, n)
		leaf := 0.0
		maxDepth := 0
		var xs = make([]float64, n)
		var dfs func(x int)
		dfs = func(x int) {
			seen[x] = true
			kids := 0
			sum := 0.0
			sort.Ints(adj[x])
			for _, y := range adj[x] {
				if !seen[y] {
					depth[y] = depth[x] + 1
					maxDepth = max(maxDepth, depth[y])
					dfs(y)
					sum += xs[y]
					kids++
				}
			}
			if kids == 0 {
				xs[x] = leaf
				leaf++
			} else {
				xs[x] = sum / float64(kids)
			}
		}
		dfs(0)
		for i := range pos {
			x := 0.5
			if leaf > 1 {
				x = xs[i] / (leaf - 1)
			}
			y := 0.5
			if maxDepth > 0 {
				y = float64(depth[i]) / float64(maxDepth)
			}
			pos[i] = f32.Pt(float32(x), float32(y))
		}
		return pos
	}
	// Fruchterman–Reingold with a little gravity so components stay close
	px, py := make([]float64, n), make([]float64, n)
	for i := range px {
		a := 2 * math.Pi * float64(i) / float64(n)
		px[i], py[i] = 0.5+0.4*math.Cos(a), 0.5+0.4*math.Sin(a)
	}
	k := math.Sqrt(1 / float64(n))
	iters := min(300, int(3e7/float64(n*n+len(d.edges)+1))) + 30
	temp := 0.1
	dx, dy := make([]float64, n), make([]float64, n)
	for it := 0; it < iters; it++ {
		for i := range dx {
			dx[i], dy[i] = 0, 0
		}
		for i := 0; i < n; i++ {
			for j := i + 1; j < n; j++ {
				ex, ey := px[i]-px[j], py[i]-py[j]
				dist := math.Max(math.Hypot(ex, ey), 1e-4)
				f := k * k / dist
				dx[i] += ex / dist * f
				dy[i] += ey / dist * f
				dx[j] -= ex / dist * f
				dy[j] -= ey / dist * f
			}
		}
		for _, e := range d.edges {
			if e.a == e.b {
				continue
			}
			ex, ey := px[e.a]-px[e.b], py[e.a]-py[e.b]
			dist := math.Max(math.Hypot(ex, ey), 1e-4)
			f := dist * dist / k
			dx[e.a] -= ex / dist * f
			dy[e.a] -= ey / dist * f
			dx[e.b] += ex / dist * f
			dy[e.b] += ey / dist * f
		}
		for i := 0; i < n; i++ {
			dx[i] += (0.5 - px[i]) * 0.05 * k * 10
			dy[i] += (0.5 - py[i]) * 0.05 * k * 10
			l := math.Max(math.Hypot(dx[i], dy[i]), 1e-9)
			step := math.Min(l, temp)
			px[i] += dx[i] / l * step
			py[i] += dy[i] / l * step
		}
		temp = math.Max(temp*0.97, 0.002)
	}
	minX, maxX, minY, maxY := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for i := range px {
		minX, maxX = math.Min(minX, px[i]), math.Max(maxX, px[i])
		minY, maxY = math.Min(minY, py[i]), math.Max(maxY, py[i])
	}
	for i := range pos {
		x, y := 0.5, 0.5
		if maxX > minX {
			x = (px[i] - minX) / (maxX - minX)
		}
		if maxY > minY {
			y = (py[i] - minY) / (maxY - minY)
		}
		pos[i] = f32.Pt(float32(x), float32(y))
	}
	return pos
}

func (u *UI) drawGraph(gtx layout.Context, size image.Point) {
	v := &u.viz
	d := v.data
	n := d.n
	r := float32(gtx.Dp(13))
	switch {
	case n > 400:
		r = float32(gtx.Dp(3))
	case n > 100:
		r = float32(gtx.Dp(5))
	case n > 30:
		r = float32(gtx.Dp(9))
	}
	pad := r + float32(gtx.Dp(14))
	w, h := float32(size.X)-2*pad, float32(size.Y)-2*pad
	v.offX, v.offY = pad, pad
	v.scaleX, v.scaleY = w, h
	if d.tree && n > 1 {
		// keep tree layers from spreading too far apart
		v.scaleY = min(v.scaleY, float32(gtx.Dp(70))*float32(v.layers))
	} else {
		// same scale on both axes, centred, so the layout is not stretched
		s := min(w, h)
		v.scaleX, v.scaleY = s, s
		v.offX, v.offY = pad+(w-s)/2, pad+(h-s)/2
	}
	sc := make([]f32.Point, n)
	for i, p := range v.pos {
		sc[i] = v.toScreen(p)
	}
	// edges in one path
	ew := float32(gtx.Dp(1)) * 1.4
	var path clip.Path
	path.Begin(gtx.Ops)
	for _, e := range d.edges {
		a, b := sc[e.a], sc[e.b]
		if e.a == e.b { // self loop
			c := f32.Pt(a.X, a.Y-r*1.3)
			path.MoveTo(f32.Pt(c.X+r*0.7, c.Y))
			path.ArcTo(c, c, 2*math.Pi)
			continue
		}
		path.MoveTo(a)
		path.LineTo(b)
	}
	paint.FillShape(gtx.Ops, theme.RGB(0x6b6860), clip.Stroke{Path: path.End(), Width: ew}.Op())
	if v.directed {
		var ap clip.Path
		ap.Begin(gtx.Ops)
		for _, e := range d.edges {
			a, b := sc[e.a], sc[e.b]
			l := float32(math.Hypot(float64(b.X-a.X), float64(b.Y-a.Y)))
			if e.a == e.b || l < r*2 {
				continue
			}
			ux, uy := (b.X-a.X)/l, (b.Y-a.Y)/l
			tip := f32.Pt(b.X-ux*r, b.Y-uy*r)
			s := float32(gtx.Dp(7))
			ap.MoveTo(tip)
			ap.LineTo(f32.Pt(tip.X-ux*s-uy*s*0.55, tip.Y-uy*s+ux*s*0.55))
			ap.LineTo(f32.Pt(tip.X-ux*s+uy*s*0.55, tip.Y-uy*s-ux*s*0.55))
			ap.Close()
		}
		paint.FillShape(gtx.Ops, theme.RGB(0x8f8b80), clip.Outline{Path: ap.End()}.Op())
	}
	// weights
	if len(d.edges) <= 200 && r >= float32(gtx.Dp(9)) {
		for _, e := range d.edges {
			if e.w == "" {
				continue
			}
			a, b := sc[e.a], sc[e.b]
			m := f32.Pt((a.X+b.X)/2, (a.Y+b.Y)/2)
			if e.a == e.b {
				m = f32.Pt(a.X, a.Y-r*2.6)
			}
			u.centerText(gtx, m, e.w, 10.5, theme.Amber, theme.RGB(0x15161a))
		}
	}
	// vertices
	for i, p := range sc {
		col := theme.RGB(0x2b2c31)
		if i == v.dragNode {
			col = theme.RGB(0x4a4535)
		}
		rr := image.Rect(int(p.X-r), int(p.Y-r), int(p.X+r), int(p.Y+r))
		paint.FillShape(gtx.Ops, col, clip.Ellipse(rr).Op(gtx.Ops))
		paint.FillShape(gtx.Ops, theme.Amber, clip.Stroke{Path: clip.Ellipse(rr).Path(gtx.Ops), Width: float32(gtx.Dp(1)) * 1.3}.Op())
		if r >= float32(gtx.Dp(9)) {
			u.centerText(gtx, p, strconv.Itoa(i+d.base), unit.Sp(min(12, float32(r)/gtx.Metric.PxPerDp)), theme.Fg, color.NRGBA{})
		}
	}
}

func maxDepthOf(pos []f32.Point) int {
	// tree layouts use y = depth / maxDepth; recover the layer count
	ys := map[float32]bool{}
	for _, p := range pos {
		ys[p.Y] = true
	}
	return max(1, len(ys)-1)
}

// centerText draws s centred on p, on a small background when bg is set.
func (u *UI) centerText(gtx layout.Context, p f32.Point, s string, size unit.Sp, c, bg color.NRGBA) {
	w := func(gtx layout.Context) layout.Dimensions { return theme.Label(gtx, u.f.Shaper, u.f.Mono, size, c, s) }
	d := theme.Measure(gtx, w)
	x, y := int(p.X)-d.Size.X/2, int(p.Y)-d.Size.Y/2
	if bg.A != 0 {
		theme.FillRound(gtx, image.Rect(x-gtx.Dp(3), y, x+d.Size.X+gtx.Dp(3), y+d.Size.Y), gtx.Dp(3), bg)
	}
	theme.At(gtx, x, y, w)
}

// ---------------------------------------------------------------- grid

func (u *UI) drawGrid(gtx layout.Context, size image.Point) {
	v := &u.viz
	cells := v.data.cells
	h := len(cells)
	if h == 0 {
		return
	}
	w := len(cells[0])
	if h*w > 400000 {
		theme.At(gtx, gtx.Dp(14), gtx.Dp(14), func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg3, tr("大きすぎるので描きません"))
		})
		return
	}
	pad := float32(gtx.Dp(12))
	cell := min((float32(size.X)-2*pad)/float32(w), (float32(size.Y)-2*pad)/float32(h), float32(gtx.Dp(40)))
	v.offX, v.offY = pad, pad
	v.scaleX, v.scaleY = cell, cell
	gap := float32(0)
	if cell >= float32(gtx.Dp(6)) {
		gap = 1
	}
	// value range for numeric grids
	lo, hi := math.Inf(1), math.Inf(-1)
	if v.data.numeric {
		for _, row := range cells {
			for _, s := range row {
				if f, err := strconv.ParseFloat(s, 64); err == nil {
					lo, hi = math.Min(lo, f), math.Max(hi, f)
				}
			}
		}
	}
	// one path per colour
	// (Gio allows only one path under construction, so group cells first)
	groups := map[color.NRGBA][]image.Point{}
	var order []color.NRGBA
	for r, row := range cells {
		for c, s := range row {
			col := cellColor(s, v.data.numeric, lo, hi)
			if _, ok := groups[col]; !ok {
				order = append(order, col)
			}
			groups[col] = append(groups[col], image.Pt(c, r))
		}
	}
	for _, col := range order {
		var p clip.Path
		p.Begin(gtx.Ops)
		for _, q := range groups[col] {
			x0, y0 := pad+float32(q.X)*cell, pad+float32(q.Y)*cell
			x1, y1 := x0+cell-gap, y0+cell-gap
			p.MoveTo(f32.Pt(x0, y0))
			p.LineTo(f32.Pt(x1, y0))
			p.LineTo(f32.Pt(x1, y1))
			p.LineTo(f32.Pt(x0, y1))
			p.Close()
		}
		paint.FillShape(gtx.Ops, col, clip.Outline{Path: p.End()}.Op())
	}
	if cell >= float32(gtx.Dp(14)) {
		for r, row := range cells {
			for c, s := range row {
				if s == "." || s == "#" {
					continue
				}
				m := f32.Pt(pad+(float32(c)+0.5)*cell, pad+(float32(r)+0.5)*cell)
				u.centerText(gtx, m, s, unit.Sp(min(13, cell*0.42/gtx.Metric.PxPerDp)), theme.Fg, color.NRGBA{})
			}
		}
	}
	// highlight the hovered cell
	if v.hoverOn {
		q := v.fromScreen(f32.Pt(float32(v.hoverPt.X), float32(v.hoverPt.Y)))
		r, c := int(math.Floor(float64(q.Y))), int(math.Floor(float64(q.X)))
		if r >= 0 && r < h && c >= 0 && c < w {
			x0, y0 := int(pad+float32(c)*cell), int(pad+float32(r)*cell)
			theme.StrokeRound(gtx, image.Rect(x0, y0, x0+int(cell), y0+int(cell)), 0, 1.5, theme.Amber)
		}
	}
}

func cellColor(s string, numeric bool, lo, hi float64) color.NRGBA {
	if numeric {
		f, err := strconv.ParseFloat(s, 64)
		if err != nil || hi <= lo {
			return theme.RGB(0x26272c)
		}
		t := (f - lo) / (hi - lo)
		return color.NRGBA{R: uint8(30 + 40*t), G: uint8(36 + 90*t), B: uint8(48 + 150*t), A: 0xff}
	}
	switch s {
	case ".":
		return theme.RGB(0x23242a)
	case "#":
		return theme.RGB(0x6a675e)
	}
	r := []rune(s)[0]
	switch {
	case r >= 'A' && r <= 'Z':
		return theme.RGB(0x6b4f22)
	case r >= '0' && r <= '9':
		return theme.RGB(0x24425e)
	}
	// other symbols: a stable muted colour from the character
	hsh := uint32(r) * 2654435761
	return color.NRGBA{R: uint8(50 + hsh%60), G: uint8(50 + (hsh>>8)%60), B: uint8(50 + (hsh>>16)%60), A: 0xff}
}

// ---------------------------------------------------------------- points

func (u *UI) drawPoints(gtx layout.Context, size image.Point) {
	v := &u.viz
	xs, ys := v.data.xs, v.data.ys
	if len(xs) == 0 {
		return
	}
	minX, maxX, minY, maxY := xs[0], xs[0], ys[0], ys[0]
	for i := range xs {
		minX, maxX = math.Min(minX, xs[i]), math.Max(maxX, xs[i])
		minY, maxY = math.Min(minY, ys[i]), math.Max(maxY, ys[i])
	}
	spanX, spanY := math.Max(maxX-minX, 1e-9), math.Max(maxY-minY, 1e-9)
	pad := float32(gtx.Dp(26))
	s := math.Min(float64(float32(size.X)-2*pad)/spanX, float64(float32(size.Y)-2*pad)/spanY)
	if maxX == minX && maxY == minY {
		s = 1
	}
	// y grows upwards: screen = off + (x - min) * s, flipped for y
	cx := pad + float32((float64(float32(size.X)-2*pad)-spanX*s)/2)
	cy := pad + float32((float64(float32(size.Y)-2*pad)-spanY*s)/2)
	v.scaleX, v.scaleY = float32(s), -float32(s)
	v.offX = cx - float32(minX*s)
	v.offY = cy + float32(maxY*s)
	toS := func(x, y float64) f32.Point { return v.toScreen(f32.Pt(float32(x), float32(y))) }
	// axes through the origin when it is in view
	var ax clip.Path
	ax.Begin(gtx.Ops)
	if minX <= 0 && 0 <= maxX {
		ax.MoveTo(f32.Pt(toS(0, 0).X, 0))
		ax.LineTo(f32.Pt(toS(0, 0).X, float32(size.Y)))
	}
	if minY <= 0 && 0 <= maxY {
		ax.MoveTo(f32.Pt(0, toS(0, 0).Y))
		ax.LineTo(f32.Pt(float32(size.X), toS(0, 0).Y))
	}
	paint.FillShape(gtx.Ops, theme.RGB(0x34353b), clip.Stroke{Path: ax.End(), Width: 1}.Op())
	if v.connect && len(xs) > 1 {
		var p clip.Path
		p.Begin(gtx.Ops)
		p.MoveTo(toS(xs[0], ys[0]))
		for i := 1; i < len(xs); i++ {
			p.LineTo(toS(xs[i], ys[i]))
		}
		p.LineTo(toS(xs[0], ys[0]))
		paint.FillShape(gtx.Ops, theme.RGB(0x6b6860), clip.Stroke{Path: p.End(), Width: float32(gtx.Dp(1)) * 1.3}.Op())
	}
	r := float32(gtx.Dp(3.5))
	for i := range xs {
		p := toS(xs[i], ys[i])
		paint.FillShape(gtx.Ops, theme.Amber, clip.Ellipse(image.Rect(int(p.X-r), int(p.Y-r), int(p.X+r), int(p.Y+r))).Op(gtx.Ops))
		if len(xs) <= 80 {
			u.centerText(gtx, f32.Pt(p.X+r+float32(gtx.Dp(8)), p.Y-r-float32(gtx.Dp(5))), strconv.Itoa(i+1), 10, theme.Fg3, color.NRGBA{})
		}
	}
	// bounds
	theme.At(gtx, gtx.Dp(8), size.Y-gtx.Dp(20), func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, u.f.Shaper, u.f.Mono, 10.5, theme.Fg4, fmt.Sprintf("x: %g … %g   y: %g … %g", minX, maxX, minY, maxY))
	})
}
