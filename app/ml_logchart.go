package main

import (
	"image"
	"image/color"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/widget"

	"radgin/theme"
)

// ---------------------------------------------------------------- training logs as a live chart
//
// What the terminals print is scanned for "loss=0.123", "val_acc: 0.9",
// "lr 3e-4" and the like; each name becomes a line in the 学習グラフ tab.
// Each series keeps at most logMaxPts points: when full, every other point
// is dropped, so memory stays small however long the training runs.

const logMaxPts = 2048

var logMetricRe = regexp.MustCompile(`(?i)\b((?:train|val|valid|test|eval)?[_ /-]?(?:loss|acc|accuracy|top1|top5|f1|auc|mae|mse|rmse|lr|learning_rate|perplexity|ppl|bleu|map|iou|dice|reward|score))\b\s*[:=]?\s*(-?\d+(?:\.\d+)?(?:[eE][-+]?\d+)?)`)

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07]*\x07`)

type logSeries struct {
	name string
	v    []float32
	step int // points are every step-th sample (doubles when thinned)
	skip int
}

type logMetrics struct {
	mu     sync.Mutex
	part   []byte // a line not ended yet
	series map[string]*logSeries
	ver    int
}

var logM = &logMetrics{series: map[string]*logSeries{}}

// feed takes terminal output (any session).
func (m *logMetrics) feed(b []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.part = append(m.part, b...)
	for {
		i := strings.IndexAny(string(m.part), "\r\n")
		if i < 0 {
			if len(m.part) > 4096 {
				m.part = m.part[:0]
			}
			return
		}
		line := string(m.part[:i])
		m.part = m.part[:copy(m.part, m.part[i+1:])]
		if len(line) > 2 && len(line) < 2000 {
			m.scan(ansiRe.ReplaceAllString(line, ""))
		}
	}
}

func (m *logMetrics) scan(line string) {
	for _, g := range logMetricRe.FindAllStringSubmatch(line, 16) {
		name := strings.ToLower(strings.Trim(g[1], "_ /-"))
		name = strings.NewReplacer(" ", "_", "/", "_", "-", "_", "learning_rate", "lr", "accuracy", "acc").Replace(name)
		v, err := strconv.ParseFloat(g[2], 32)
		if err != nil {
			continue
		}
		s := m.series[name]
		if s == nil {
			if len(m.series) >= 12 {
				continue
			}
			s = &logSeries{name: name, step: 1}
			m.series[name] = s
		}
		s.skip++
		if s.skip < s.step {
			continue
		}
		s.skip = 0
		s.v = append(s.v, float32(v))
		if len(s.v) >= logMaxPts {
			for k := 0; k < len(s.v)/2; k++ {
				s.v[k] = s.v[2*k]
			}
			s.v = s.v[:len(s.v)/2]
			s.step *= 2
		}
		m.ver++
	}
}

type logChartUI struct {
	bClear widget.Clickable
	hide   map[string]bool
	btns   []widget.Clickable
}

var logPalette = []uint32{0x4fc1ff, 0xf0a04b, 0x89d185, 0xc586c0, 0xf14c4c, 0xdcdcaa, 0x4ec9b0, 0xce9178}

// logChart draws the series; losses (and anything else) each scaled to fit.
func (u *UI) logChart(gtx layout.Context) {
	lc := &u.logc
	if lc.hide == nil {
		lc.hide = map[string]bool{}
	}
	if lc.bClear.Clicked(gtx) {
		logM.mu.Lock()
		logM.series = map[string]*logSeries{}
		logM.ver++
		logM.mu.Unlock()
	}
	logM.mu.Lock()
	var ss []logSeries
	for _, s := range logM.series {
		ss = append(ss, logSeries{name: s.name, v: append([]float32(nil), s.v...), step: s.step})
	}
	logM.mu.Unlock()
	sort.Slice(ss, func(i, j int) bool { return ss[i].name < ss[j].name })
	size := gtx.Constraints.Max
	pad := gtx.Dp(12)
	if len(ss) == 0 {
		theme.At(gtx, pad, pad, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = size.X - 2*pad
			return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg3,
				tr("ターミナルで学習を走らせると、出力の「loss=0.12」「val_acc: 0.9」「lr 3e-4」のような値をここにグラフで出します。"))
		})
		return
	}
	for len(lc.btns) < len(ss) {
		lc.btns = append(lc.btns, widget.Clickable{})
	}
	// legend (click to show or hide a line)
	x := pad
	for i, s := range ss {
		if lc.btns[i].Clicked(gtx) {
			lc.hide[s.name] = !lc.hide[s.name]
		}
		col := theme.RGB(logPalette[i%len(logPalette)])
		txt := "━ " + s.name
		if n := len(s.v); n > 0 {
			txt += " " + strconv.FormatFloat(float64(s.v[n-1]), 'g', 4, 32)
		}
		if lc.hide[s.name] {
			col = theme.Fg3
		}
		b := &lc.btns[i]
		d := theme.At(gtx, x, gtx.Dp(6), func(gtx layout.Context) layout.Dimensions {
			return b.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.Mono, 11.5, col, txt)
			})
		})
		x += d.Size.X + gtx.Dp(14)
	}
	theme.At(gtx, size.X-pad-gtx.Dp(60), gtx.Dp(3), func(gtx layout.Context) layout.Dimensions {
		return u.button(gtx, &lc.bClear, btnOpt{text: tr("クリア"), textSz: 11.5})
	})
	g := image.Rect(pad+gtx.Dp(6), gtx.Dp(32), size.X-pad, size.Y-gtx.Dp(10))
	if g.Dx() < 20 || g.Dy() < 20 {
		return
	}
	theme.StrokeRound(gtx, g, 0, 1, theme.Line)
	for k := 1; k < 4; k++ {
		yy := g.Min.Y + g.Dy()*k/4
		theme.Fill(gtx, image.Rect(g.Min.X, yy, g.Max.X, yy+1), theme.Alpha(theme.Line, 0x60))
	}
	for i, s := range ss {
		if lc.hide[s.name] || len(s.v) < 2 {
			continue
		}
		lo, hi := s.v[0], s.v[0]
		for _, v := range s.v {
			lo, hi = min(lo, v), max(hi, v)
		}
		if hi == lo {
			hi, lo = hi+1, lo-1
		}
		drawSeries(gtx, g, s.v, lo, hi, theme.RGB(logPalette[i%len(logPalette)]))
	}
}

func drawSeries(gtx layout.Context, g image.Rectangle, v []float32, lo, hi float32, col color.NRGBA) {
	n := len(v)
	theme.StrokePath(gtx, col, float32(gtx.Dp(1))*1.5, func(p *clip.Path) {
		for i, y := range v {
			px := float32(g.Min.X) + float32(i)*float32(g.Dx())/float32(n-1)
			py := float32(g.Max.Y) - (y-lo)/(hi-lo)*float32(g.Dy()-4) - 2
			if i == 0 {
				p.MoveTo(f32.Pt(px, py))
			} else {
				p.LineTo(f32.Pt(px, py))
			}
		}
	})
}
