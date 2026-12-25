// Radgin — a C++ competitive programming editor, drawn with Gio.
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"sync/atomic"
	"time"

	"gioui.org/app"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/x/explorer"

	"radgin/core"
	"radgin/jupyter"
	"radgin/sense"
)

// winres/app.ico is made from winres/icon.png (the old genicon.go is no longer used)
//go:generate windres -O coff -i ../winres/app.rc -o rsrc_windows_amd64.syso --include-dir ../winres

func main() {
	hideOwnConsole()
	args := cmdPaths()
	if !claimSingleInstance() {
		if len(args) > 0 {
			passToRunning(args)
		}
		return // the running Radgin was brought to the front
	}
	go func() {
		w := new(app.Window)
		w.Option(app.Title("Radgin"), app.Size(unit.Dp(1400), unit.Dp(880)), app.MinSize(unit.Dp(900), unit.Dp(560)),
			app.Decorated(false)) // the toolbar is the title bar (titlebar.go)
		if err := run(w); err != nil {
			log.Println(err)
		}
		exitNow(0)
	}()
	app.Main()
}

// closeLimit is how long closing the terminals, notebooks and debuggers may
// take after the window is gone.
const closeLimit = 5 * time.Second

func run(w *app.Window) error {
	// A GUI build has no console, so keep panics in a file.
	defer func() {
		if r := recover(); r != nil {
			msg := fmt.Appendf(nil, "%s\npanic: %v\n\n%s\n", time.Now().Format(time.RFC3339), r, debug.Stack())
			os.WriteFile(filepath.Join(core.ConfigDir(), "crash.log"), msg, 0o644)
			os.Stderr.Write(msg)
			exitNow(2)
		}
	}()
	// Crashes in other goroutines (and fatal errors) go to the same file.
	if f, err := os.OpenFile(filepath.Join(core.ConfigDir(), "crash.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
		debug.SetCrashOutput(f, debug.CrashOptions{})
		f.Close()
	}
	// A frame that does not finish within a few seconds means a hang: keep
	// every goroutine's stack in hang.log so the cause can be found.
	var frameStart atomic.Int64
	go watchHang(&frameStart)
	// The live heap is small (about 10 MB); collect eagerly so the garbage
	// from redraws and decoded notebook images does not pile up on top of
	// it. No memory limit: with a large file open the live heap is far over
	// any small limit, and the collector would then run without pause.
	debug.SetGCPercent(25)
	if p := os.Getenv("RADGIN_MEMLOG"); p != "" {
		go memLog(p)
	}
	// RADGIN_DRAWALL=1: draw every frame, even one equal to the last (to
	// compare the GPU use)
	if os.Getenv("RADGIN_DRAWALL") != "" {
		app.DrawEveryFrame(true)
	}
	// The Go runtime keeps freed heap pages for reuse, and returns them only
	// slowly. Opening or editing a large file can leave many behind, so hand
	// them back as soon as noticeably more is held than in use.
	go func() {
		var live uint64
		var last time.Time
		for range time.Tick(2 * time.Second) {
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			if held := m.HeapSys - m.HeapReleased; held > live+live/4+2<<20 && time.Since(last) > 5*time.Second || time.Since(last) > 45*time.Second {
				debug.FreeOSMemory()
				runtime.ReadMemStats(&m)
				live, last = m.HeapInuse, time.Now()
			}
		}
	}()
	// In the background (another window active, or minimized) the editor
	// needs almost nothing in RAM: trim once a few seconds after it leaves.
	var away atomic.Int64      // unix nanos when the window went to the background; 0 while in use
	var lastFrame atomic.Int64 // unix nanos when the last frame was drawn
	var frameBegan int64       // unix nanos when the last frame began (the 60 fps cap)
	go func() {
		trimmed := int64(0)
		start, startTrimmed, earlyTrimmed, idleTrimmed := time.Now(), false, false, int64(0)
		for range time.Tick(2 * time.Second) {
			t := away.Load()
			if t != 0 && t != trimmed && time.Since(time.Unix(0, t)) > 5*time.Second {
				trimmed = t
				jupyter.DropImages() // decoded again when drawn
				sense.ReleaseRefs()  // read again when a C# file asks
				trimMemory()
				continue
			}
			if t != 0 {
				continue
			}
			// In use, too: the graphics driver keeps many pages it touched
			// once (start-up, shader set-up) and never again; dropping them
			// costs nothing. Once after start-up, and when nothing has been
			// drawn for a while (never between frames while typing: the
			// pages a frame needs would all have to come back at once).
			// The first trim comes as soon as start-up's frames have settled
			// (nothing drawn for a second), the second at 8 s for what the
			// first windows of use touched once.
			lf := lastFrame.Load()
			quiet := lf != 0 && time.Since(time.Unix(0, lf)) > time.Second
			if !earlyTrimmed && quiet {
				earlyTrimmed = true
				trimMemory()
			} else if !startTrimmed && time.Since(start) > 8*time.Second {
				startTrimmed = true
				trimMemory()
			} else if lf != 0 && lf != idleTrimmed && time.Since(time.Unix(0, lf)) > 30*time.Second {
				idleTrimmed = lf
				jupyter.DropImages()
				sense.ReleaseRefs()
				trimMemory()
			}
		}
	}()
	eng := core.New()
	s := eng.GetSettings()
	sense.SetConfiguration(s.DotnetConfig)
	u := newUI(w, eng, loadFonts(s.CodeFont, s.UIFont), explorer.NewExplorer(w))
	go u.gpuLoop()
	go u.watchOpenRequests()
	go func() { time.Sleep(10 * time.Second); u.post(u.autoUpdateCheck) }()
	if args := cmdPaths(); len(args) > 0 {
		u.post(func() { u.openPaths(args) })
	}
	eng.Emit = func(name string, data interface{}) { u.post(func() { u.onEngineEvent(name, data) }) }
	go eng.WarmPCH()
	// RADGIN_TAB=n opens side tab n at start (for development screenshots)
	if t, err := strconv.Atoi(os.Getenv("RADGIN_TAB")); err == nil && t >= 0 && t < len(u.tabBtns) {
		u.tab = t
	}

	var ops op.Ops
	lastSave := time.Now()
	for {
		ev := w.Event()
		u.expl.ListenEvents(ev)
		if h, ok := nativeWindow(ev); ok {
			if h != 0 && u.hwnd != h {
				w.Run(func() { acceptDrops(h, u.onDrop, u.onDragOver) })
			}
			u.hwnd = h
		}
		switch e := ev.(type) {
		case app.DestroyEvent:
			u.closing = true
			u.persist()
			// Everything is saved: the next launch need not wait for the rest,
			// and whatever is slow to close must not keep the process alive.
			releaseInstance()
			time.AfterFunc(closeLimit, func() { exitNow(0) })
			u.closeAllTerminals()
			for _, t := range u.gen.tabs {
				if t.nb != nil {
					t.nb.close()
				}
				if t.hex != nil {
					t.hex.close()
				}
				if t.data != nil {
					t.data.close()
				}
				if t.pdf != nil {
					t.pdf.close()
				}
				u.typstRelease(t)
			}
			eng.Close()
			return e.Err
		case app.ConfigEvent:
			u.tb.mode = e.Config.Mode
			appInFront.Store(e.Config.Focused && e.Config.Mode != app.Minimized)
			if e.Config.Focused && e.Config.Mode != app.Minimized {
				away.Store(0)
			} else if away.Load() == 0 {
				away.Store(time.Now().UnixNano())
			}
		case app.FrameEvent:
			if !u.cfg.SmoothFrames || app.LastFrameSkipped() {
				// at most 60 frames a second: a 144 Hz display would otherwise
				// redraw the whole window 144 times a second while anything moves.
				// A frame that was left out as equal to the one on the screen is
				// not held back by the display either, so the pace is kept here.
				if wait := frameGap - time.Since(time.Unix(0, frameBegan)); wait > 0 && wait < frameGap {
					time.Sleep(wait)
				}
			}
			frameBegan = time.Now().UnixNano()
			frameStart.Store(time.Now().UnixNano())
			gtx := app.NewContext(&ops, e)
			u.Layout(gtx)
			e.Frame(gtx.Ops)
			jupyter.ImagesFrameDone() // forget notebook images long off screen
			frameStart.Store(0)
			lastFrame.Store(time.Now().UnixNano())
			if u.stateDirty && time.Since(lastSave) > time.Second {
				u.persist()
				lastSave = time.Now()
			}
		}
	}
}

func watchHang(frameStart *atomic.Int64) {
	reported := int64(0)
	for range time.Tick(time.Second) {
		st := frameStart.Load()
		if st == 0 || st == reported || time.Since(time.Unix(0, st)) < 5*time.Second {
			continue
		}
		reported = st
		buf := make([]byte, 1<<20)
		buf = buf[:runtime.Stack(buf, true)]
		msg := fmt.Sprintf("%s\nframe running for %v\n\n%s\n", time.Now().Format(time.RFC3339), time.Since(time.Unix(0, st)).Round(time.Second), buf)
		os.WriteFile(filepath.Join(core.ConfigDir(), "hang.log"), []byte(msg), 0o644)
	}
}

// memLog writes the Go runtime's memory figures to path every second, for
// measuring (RADGIN_MEMLOG=file).
func memLog(path string) {
	start := time.Now()
	for range time.Tick(time.Second) {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		mb := func(v uint64) float64 { return float64(v) / (1 << 20) }
		drawn, skipped := app.FrameStats()
		pt, ph, pa, ps := app.PathStats()
		df, dp, da, dc := app.DamageStats()
		line := fmt.Sprintf("%2.0fs heapAlloc=%.1f heapInuse=%.1f heapIdle-released=%.1f stack=%.1f other(sys-heap-stack)=%.1f sys=%.1f framesDrawn=%d framesSkipped=%d paths=%d hit=%d added=%d skip=%d dmgFull=%d dmgPart=%d dmgArea=%d dmgCopy=%d\n",
			time.Since(start).Seconds(), mb(m.HeapAlloc), mb(m.HeapInuse), mb(m.HeapIdle-m.HeapReleased), mb(m.StackSys),
			mb(m.Sys-m.HeapSys-m.StackSys), mb(m.Sys), drawn, skipped, pt, ph, pa, ps, df, dp, da, dc)
		if f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			f.WriteString(line)
			f.Close()
		}
	}
}

// frameGap is the shortest time between two frames (60 a second) unless
// 設定 > 滑らかな描画 is on.
const frameGap = time.Second / 60
