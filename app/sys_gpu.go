package main

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"

	"radgin/core"
	"radgin/theme"
)

// ---------------------------------------------------------------- the GPU in the status bar
//
// nvidia-smi is asked every few seconds, only while the window is in front
// and the setting is on; it runs as its own process, so the editor's memory
// does not grow. Without an NVIDIA GPU (no nvidia-smi) nothing is shown.

type gpuStat struct {
	name            string
	util            int     // %
	memUsed, memAll float64 // MiB
	temp            int     // °C
	ok              bool
}

var (
	gpuMu      sync.Mutex
	gpuNow     gpuStat
	gpuHist    []gpuStat // the last samples, oldest first (gpuHistN at most)
	appInFront atomic.Bool
	gpuWanted  atomic.Bool // the status bar shows the GPU (set while drawing)
)

func (u *UI) gpuLoop() {
	exe, err := exec.LookPath("nvidia-smi")
	if err != nil {
		return
	}
	for {
		if appInFront.Load() && gpuWanted.Load() {
			s := readGPU(exe)
			gpuMu.Lock()
			changed := s != gpuNow
			gpuNow = s
			if s.ok {
				gpuHist = append(gpuHist, s)
				if len(gpuHist) > gpuHistN {
					gpuHist = append(gpuHist[:0], gpuHist[len(gpuHist)-gpuHistN:]...)
				}
			}
			gpuMu.Unlock()
			if changed || u.gpuOpen.Load() {
				u.post(func() {})
			}
		}
		time.Sleep(3 * time.Second)
	}
}

func readGPU(exe string) gpuStat {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, exe, "--query-gpu=name,utilization.gpu,memory.used,memory.total,temperature.gpu", "--format=csv,noheader,nounits")
	core.HideWindow(c)
	out, err := c.Output()
	if err != nil {
		return gpuStat{}
	}
	return parseGPU(string(out))
}

// parseGPU reads nvidia-smi's first line: "name, util, used, total, temp".
func parseGPU(out string) gpuStat {
	line, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
	f := strings.Split(line, ",")
	if len(f) < 5 {
		return gpuStat{}
	}
	num := func(s string) float64 {
		v, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
		return v
	}
	return gpuStat{name: strings.TrimSpace(f[0]), util: int(num(f[1])), memUsed: num(f[2]), memAll: num(f[3]), temp: int(num(f[4])), ok: num(f[3]) > 0}
}

// gpuText is the status bar's GPU part, and whether the memory is nearly full.
func (u *UI) gpuText() (string, bool) {
	gpuWanted.Store(!u.cfg.NoGPU && u.mode == modeGen)
	if !gpuWanted.Load() {
		return "", false
	}
	gpuMu.Lock()
	s := gpuNow
	gpuMu.Unlock()
	if !s.ok {
		return "", false
	}
	return fmt.Sprintf("GPU %d%%  %.1f/%.0f GB  %d°C", s.util, s.memUsed/1024, s.memAll/1024, s.temp), s.memUsed >= s.memAll*0.9
}

const gpuHistN = 200 // 10 minutes at one sample every 3 s

// gpuPopup draws the last minutes of GPU use and memory above the status bar.
func (u *UI) gpuPopup(gtx layout.Context) {
	open := true
	closeOnAway(gtx, &u.gpuAway, &open)
	if !open {
		u.gpuOpen.Store(false)
		return
	}
	gpuMu.Lock()
	hist := append([]gpuStat(nil), gpuHist...)
	gpuMu.Unlock()
	size := gtx.Constraints.Max
	// presses outside close it
	st := clip.Rect{Max: size}.Push(gtx.Ops)
	event.Op(gtx.Ops, &u.gpuAway)
	st.Pop()
	w, h := min(gtx.Dp(460), size.X-gtx.Dp(20)), gtx.Dp(240)
	x, y := size.X-w-gtx.Dp(10), size.Y-h-gtx.Dp(30)
	defer op.Offset(image.Pt(x, y)).Push(gtx.Ops).Pop()
	r := image.Rect(0, 0, w, h)
	theme.FillRound(gtx, r, gtx.Dp(6), theme.Bg2)
	theme.StrokeRound(gtx, r, gtx.Dp(6), 1, theme.Line2)
	in := clip.Rect(r).Push(gtx.Ops)
	event.Op(gtx.Ops, &u.bGPU) // presses inside stay inside
	in.Pop()
	pad := gtx.Dp(12)
	title := "GPU"
	if len(hist) > 0 {
		title = hist[len(hist)-1].name
	}
	// the legend at the right, measured; the title gets what is left
	legend := func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.UI, 11, theme.RGB(0x4fc1ff), tr("━ 使用率  "))
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.UI, 11, theme.RGB(0xf0a04b), tr("━ メモリ"))
			}),
		)
	}
	lm := op.Record(gtx.Ops)
	lg := gtx
	lg.Constraints.Min = image.Point{}
	ld := legend(lg)
	lcall := lm.Stop()
	lx := w - pad - ld.Size.X
	func() {
		defer op.Offset(image.Pt(lx, gtx.Dp(9))).Push(gtx.Ops).Pop()
		lcall.Add(gtx.Ops)
	}()
	func() {
		defer clip.Rect{Max: image.Pt(max(lx-gtx.Dp(12), 0), gtx.Dp(30))}.Push(gtx.Ops).Pop()
		theme.At(gtx, pad, gtx.Dp(8), func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UIBold, 12, theme.Fg, title)
		})
	}()
	g := image.Rect(pad+gtx.Dp(30), gtx.Dp(34), w-pad, h-gtx.Dp(66))
	theme.StrokeRound(gtx, g, 0, 1, theme.Line)
	for _, p := range []int{0, 50, 100} {
		yy := g.Max.Y - g.Dy()*p/100
		theme.Fill(gtx, image.Rect(g.Min.X, yy, g.Max.X, yy+1), theme.Alpha(theme.Line, 0x80))
		lbl := strconv.Itoa(p) + "%"
		theme.At(gtx, pad, yy-gtx.Dp(8), func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.Mono, 10, theme.Fg3, lbl)
		})
	}
	// the memory limit's warning line
	warnY := g.Max.Y - g.Dy()*90/100
	theme.Fill(gtx, image.Rect(g.Min.X, warnY, g.Max.X, warnY+1), theme.Alpha(theme.WA, 0x90))
	line := func(col color.NRGBA, val func(s gpuStat) float64) {
		if len(hist) < 2 {
			return
		}
		theme.StrokePath(gtx, col, float32(gtx.Dp(1))*1.6, func(p *clip.Path) {
			for i, s := range hist {
				px := float32(g.Max.X) - float32(len(hist)-1-i)*float32(g.Dx())/float32(gpuHistN-1)
				py := float32(g.Max.Y) - float32(g.Dy())*float32(min(max(val(s), 0), 100))/100
				if i == 0 {
					p.MoveTo(f32.Pt(px, py))
				} else {
					p.LineTo(f32.Pt(px, py))
				}
			}
		})
	}
	util := func(s gpuStat) float64 { return float64(s.util) }
	mem := func(s gpuStat) float64 { return s.memUsed / max(s.memAll, 1) * 100 }
	line(theme.RGB(0x4fc1ff), util)
	line(theme.RGB(0xf0a04b), mem)
	// the legend and a warning before memory runs out
	var foot, warn string
	if len(hist) == 0 {
		foot = tr("まだデータがありません（3 秒ごとに記録します）")
	} else {
		last := hist[len(hist)-1]
		foot = fmt.Sprintf(tr("使用率 %d%%　メモリ %.1f / %.1f GB　%d°C"), last.util, last.memUsed/1024, last.memAll/1024, last.temp)
		if n := len(hist); n >= 10 {
			// rising memory: the rate over the last samples, and when it would be full
			a, b := hist[n-10], hist[n-1]
			rate := (b.memUsed - a.memUsed) / 27 // MiB per second (9 steps of 3 s)
			if rate > 1 && b.memUsed < b.memAll {
				if sec := (b.memAll - b.memUsed) / rate; sec < 600 {
					warn = fmt.Sprintf(tr("注意: このままだと約 %.0f 秒で VRAM が一杯"), sec)
				}
			}
		}
		if mem(last) >= 90 {
			warn = tr("注意: VRAM が 90% を超えています（OOM に注意）")
		}
	}
	theme.At(gtx, pad, h-gtx.Dp(46), func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Max.X = w - 2*pad
		return theme.Label(gtx, u.f.Shaper, u.f.UI, 11.5, theme.Fg2, foot)
	})
	if warn != "" {
		theme.At(gtx, pad, h-gtx.Dp(26), func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = w - 2*pad
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 11.5, theme.WA, warn)
		})
	}
	// the time axis
	theme.At(gtx, g.Max.X-gtx.Dp(52), g.Max.Y+gtx.Dp(2), func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, u.f.Shaper, u.f.UI, 10, theme.Fg4, tr("直近 10 分"))
	})
}
