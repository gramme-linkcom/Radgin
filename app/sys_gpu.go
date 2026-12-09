package main

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"radgin/core"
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
			gpuMu.Unlock()
			if changed {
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
