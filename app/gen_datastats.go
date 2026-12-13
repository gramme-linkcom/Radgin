package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"math"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"

	"radgin/theme"
)

// ---------------------------------------------------------------- statistics and graphs for CSV / JSONL (training logs, datasets)

const seriesPts = 400 // points kept per column for the graph

type colStats struct {
	name                 string
	n, missing, nums     int64
	min, max, sum, sumSq float64
	uniq                 map[string]struct{} // up to uniqCap values
	series               []float64           // bucket means, for the graph
	bucket               []float64           // the bucket being filled
	every                int64               // rows per bucket
}

const uniqCap = 1000

type dataStats struct {
	cols  []*colStats
	rows  int64
	done  bool
	byKey map[string]*colStats
}

type statsUI struct {
	on   bool
	bTog widget.Clickable
	st   *dataStats
	list layout.List
	pick []widget.Bool // which numeric columns the graph shows
	busy bool
	cmp  widget.Bool // draw the same columns of the other open logs too
}

func (c *colStats) add(v string, every int64) {
	c.n++
	v = strings.TrimSpace(v)
	if v == "" || v == "null" || v == "NaN" || v == "nan" || v == "None" {
		c.missing++
		return
	}
	if len(c.uniq) < uniqCap {
		c.uniq[v] = struct{}{}
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
		return
	}
	if c.nums == 0 || f < c.min {
		c.min = f
	}
	if c.nums == 0 || f > c.max {
		c.max = f
	}
	c.nums++
	c.sum += f
	c.sumSq += f * f
	c.bucket = append(c.bucket, f)
	if int64(len(c.bucket)) >= every {
		c.flush()
	}
}

func (c *colStats) flush() {
	if len(c.bucket) == 0 {
		return
	}
	s := 0.0
	for _, f := range c.bucket {
		s += f
	}
	c.series = append(c.series, s/float64(len(c.bucket)))
	c.bucket = c.bucket[:0]
}

// computeStats reads every row once (in the background).
func (d *dataView) computeStats() *dataStats {
	st := &dataStats{byKey: map[string]*colStats{}}
	n := d.count()
	every := max(n/seriesPts, 1)
	col := func(name string) *colStats {
		if c, ok := st.byKey[name]; ok {
			return c
		}
		c := &colStats{name: name, uniq: map[string]struct{}{}}
		st.byKey[name] = c
		st.cols = append(st.cols, c)
		return c
	}
	if d.kind == dataCSV {
		for _, h := range d.header {
			col(h)
		}
	}
	for i := int64(0); i < n && !d.stop.Load(); i++ {
		switch d.kind {
		case dataCSV:
			f := d.cells(i)
			for k, c := range st.cols {
				v := ""
				if k < len(f) {
					v = f[k]
				}
				c.add(v, every)
			}
		case dataJSONL:
			var m map[string]any
			if json.Unmarshal(d.line(i), &m) != nil {
				continue
			}
			keys := make([]string, 0, len(m))
			for k := range m {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				var v string
				switch x := m[k].(type) {
				case float64:
					v = strconv.FormatFloat(x, 'g', -1, 64)
				case string:
					v = x
				case nil:
					v = ""
				case bool:
					v = strconv.FormatBool(x)
				default:
					b, _ := json.Marshal(x)
					if len(b) > 80 {
						b = b[:80]
					}
					v = string(b)
				}
				c := col(k)
				// keys missing from earlier rows count as missing
				for c.n < st.rows {
					c.n++
					c.missing++
				}
				c.add(v, every)
			}
		}
		st.rows++
	}
	for _, c := range st.cols {
		c.missing += st.rows - c.n
		c.n = st.rows
		c.flush()
	}
	st.done = true
	return st
}

func fmtNum(f float64) string {
	a := math.Abs(f)
	switch {
	case f == 0:
		return "0"
	case a >= 1e6 || a < 1e-3:
		return strconv.FormatFloat(f, 'e', 3, 64)
	case a >= 100:
		return strconv.FormatFloat(f, 'f', 1, 64)
	}
	return strconv.FormatFloat(f, 'f', 4, 64)
}

var seriesColors = []uint32{0x4fc1ff, 0xf0a04b, 0x73c991, 0xe06c75, 0xc678dd, 0xe5c07b}

// statsView draws the per-column summary and the graphs of the numeric
// columns (loss, accuracy, lr...) the user picks.
func (u *UI) statsView(gtx layout.Context, d *dataView, top int) {
	s := &d.stats
	size := gtx.Constraints.Max
	if s.st == nil {
		u.ensureStats(d)
		theme.At(gtx, gtx.Dp(12), top+gtx.Dp(10), func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg3, tr("集計しています…"))
		})
		return
	}
	st := s.st
	var nums []*colStats
	for _, c := range st.cols {
		if c.nums > 0 && c.nums*2 >= c.n-c.missing && len(c.series) > 1 {
			nums = append(nums, c)
		}
	}
	if len(s.pick) != len(nums) {
		s.pick = make([]widget.Bool, len(nums))
		// at first, the columns whose names look like training metrics
		shown := 0
		for i, c := range nums {
			l := strings.ToLower(c.name)
			if strings.Contains(l, "loss") || strings.Contains(l, "acc") || strings.Contains(l, "score") {
				s.pick[i].Value = true
				shown++
			}
		}
		for i := 0; shown == 0 && i < min(len(nums), 2); i++ {
			s.pick[i].Value = true
		}
	}
	for i := range s.pick {
		s.pick[i].Update(gtx)
	}
	pad := gtx.Dp(12)
	y := top + gtx.Dp(6)
	// the graph
	graphH := 0
	if len(nums) > 0 {
		graphH = min(gtx.Dp(260), (size.Y-top)/2)
		r := image.Rect(pad+gtx.Dp(60), y+gtx.Dp(6), size.X-pad, y+graphH-gtx.Dp(20))
		cols, pick := nums, s.pick
		if s.cmp.Value {
			cols, pick = u.compareSeries(d, nums, s.pick)
		}
		u.plotSeries(gtx, r, cols, pick)
		s.cmp.Update(gtx)
		theme.At(gtx, size.X-pad-gtx.Dp(200), y+gtx.Dp(10), func(gtx layout.Context) layout.Dimensions {
			return s.cmp.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				mark := "☐"
				if s.cmp.Value {
					mark = "☑"
				}
				return theme.Label(gtx, u.f.Shaper, u.f.UI, 11.5, theme.Fg2, trf("%s 開いている他のログと比較", mark))
			})
		})
		y += graphH
	}
	// the table: one row per column
	rowH := gtx.Dp(24)
	head := []string{tr("列"), tr("欠損"), tr("数値"), tr("最小"), tr("最大"), tr("平均"), tr("標準偏差"), tr("種類")}
	xs := []int{0, 160, 215, 275, 365, 455, 545, 635}
	colX := func(k int) int { return pad + gtx.Dp(14) + gtx.Dp(unit.Dp(xs[k])) }
	theme.Fill(gtx, image.Rect(0, y, size.X, y+rowH), theme.Bg2)
	for k, h := range head {
		theme.At(gtx, colX(k), y+gtx.Dp(4), func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UIBold, 12, theme.Fg2, h)
		})
	}
	y += rowH
	s.list.Axis = layout.Vertical
	theme.At(gtx, 0, y, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints = layout.Exact(image.Pt(size.X, max(size.Y-y, 0)))
		return s.list.Layout(gtx, len(st.cols), func(gtx layout.Context, i int) layout.Dimensions {
			c := st.cols[i]
			pi := -1
			for k, nc := range nums {
				if nc == c {
					pi = k
				}
			}
			cells := []string{c.name, fmt.Sprintf("%d", c.missing), fmt.Sprintf("%d", c.nums), "", "", "", "", ""}
			if c.nums > 0 {
				mean := c.sum / float64(c.nums)
				sd := math.Sqrt(max(c.sumSq/float64(c.nums)-mean*mean, 0))
				cells[3], cells[4], cells[5], cells[6] = fmtNum(c.min), fmtNum(c.max), fmtNum(mean), fmtNum(sd)
			}
			cells[7] = strconv.Itoa(len(c.uniq))
			if len(c.uniq) >= uniqCap {
				cells[7] += "+"
			}
			if i%2 == 1 {
				theme.Fill(gtx, image.Rect(0, 0, size.X, rowH), theme.Alpha(theme.Bg2, 0x80))
			}
			if pi >= 0 {
				b := &s.pick[pi]
				col := color.NRGBA(theme.Fg4)
				if b.Value {
					col = theme.RGB(seriesColors[pi%len(seriesColors)])
				}
				theme.At(gtx, pad-gtx.Dp(4), 0, func(gtx layout.Context) layout.Dimensions {
					return b.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						sq := image.Rect(gtx.Dp(2), gtx.Dp(7), gtx.Dp(12), gtx.Dp(17))
						if b.Value {
							theme.FillRound(gtx, sq, gtx.Dp(2), col)
						} else {
							theme.StrokeRound(gtx, sq, gtx.Dp(2), 1, col)
						}
						return layout.Dimensions{Size: image.Pt(gtx.Dp(16), rowH)}
					})
				})
			}
			for k, v := range cells {
				v := v
				theme.At(gtx, colX(k), gtx.Dp(4), func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Max.X = gtx.Dp(unit.Dp(xs[min(k+1, len(xs)-1)]-xs[k])) - gtx.Dp(8)
					if k == len(cells)-1 {
						gtx.Constraints.Max.X = gtx.Dp(80)
					}
					f := u.f.Mono
					if k == 0 {
						f = u.f.UI
					}
					return theme.Label(gtx, u.f.Shaper, f, 12, theme.Fg, v)
				})
			}
			return layout.Dimensions{Size: image.Pt(size.X, rowH)}
		})
	})
}

// plotSeries plots the picked columns in r, each against the row number,
// on one shared vertical scale.
func (u *UI) plotSeries(gtx layout.Context, r image.Rectangle, cols []*colStats, pick []widget.Bool) {
	lo, hi := math.Inf(1), math.Inf(-1)
	any := false
	for i, c := range cols {
		if !pick[i].Value {
			continue
		}
		any = true
		for _, v := range c.series {
			lo, hi = min(lo, v), max(hi, v)
		}
	}
	theme.StrokeRound(gtx, r, 0, 1, theme.Line)
	if !any {
		theme.At(gtx, r.Min.X+gtx.Dp(10), r.Min.Y+gtx.Dp(10), func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg3, tr("下の表の □ を押すと、その列のグラフが出ます"))
		})
		return
	}
	if hi == lo {
		hi, lo = hi+1, lo-1
	}
	// grid lines and labels
	for k := 0; k <= 4; k++ {
		v := lo + (hi-lo)*float64(k)/4
		y := r.Max.Y - int(float64(r.Dy())*float64(k)/4)
		theme.Fill(gtx, image.Rect(r.Min.X, y, r.Max.X, y+1), theme.Alpha(theme.Line, 0x80))
		lbl := fmtNum(v)
		theme.At(gtx, r.Min.X-gtx.Dp(58), y-gtx.Dp(8), func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.Mono, 10.5, theme.Fg3, lbl)
		})
	}
	lx := r.Min.X
	for i, c := range cols {
		if !pick[i].Value || len(c.series) < 2 {
			continue
		}
		col := theme.RGB(seriesColors[i%len(seriesColors)])
		n := len(c.series)
		theme.StrokePath(gtx, col, float32(gtx.Dp(1))*1.5, func(p *clip.Path) {
			for k, v := range c.series {
				x := float32(r.Min.X) + float32(r.Dx())*float32(k)/float32(n-1)
				y := float32(r.Max.Y) - float32(r.Dy())*float32((v-lo)/(hi-lo))
				if k == 0 {
					p.MoveTo(f32.Pt(x, y))
				} else {
					p.LineTo(f32.Pt(x, y))
				}
			}
		})
		name := c.name + "  " + fmtNum(c.series[n-1])
		d := theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 11.5, col, name)
		})
		theme.At(gtx, lx, r.Max.Y+gtx.Dp(3), func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 11.5, col, name)
		})
		lx += d.Size.X + gtx.Dp(16)
	}
}

// ensureStats starts working out d's statistics if they are not there.
func (u *UI) ensureStats(d *dataView) {
	s := &d.stats
	if s.st != nil || s.busy || !d.done.Load() {
		return
	}
	s.busy = true
	go func() {
		st := d.computeStats()
		u.post(func() { s.st, s.busy = st, false })
	}()
}

// compareSeries adds, for every picked column, the column of the same name
// in the other open CSV / JSONL tabs (another run of the experiment).
func (u *UI) compareSeries(d *dataView, nums []*colStats, pick []widget.Bool) ([]*colStats, []widget.Bool) {
	var cols []*colStats
	var on []widget.Bool
	for i, c := range nums {
		if !pick[i].Value {
			continue
		}
		cc := *c
		cc.name = filepath.Base(d.path) + ": " + c.name
		cols = append(cols, &cc)
		on = append(on, widget.Bool{Value: true})
		for _, t := range u.gen.tabs {
			o := t.data
			if o == nil || o == d || o.kind == dataST {
				continue
			}
			u.ensureStats(o)
			if o.stats.st == nil {
				continue
			}
			if oc, ok := o.stats.st.byKey[c.name]; ok && len(oc.series) > 1 {
				x := *oc
				x.name = filepath.Base(o.path) + ": " + c.name
				cols = append(cols, &x)
				on = append(on, widget.Bool{Value: true})
			}
		}
	}
	return cols, on
}
