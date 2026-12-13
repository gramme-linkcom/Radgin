package app

import (
	"sync/atomic"

	"gioui.org/gpu"
)

// ---------------------------------------------------------------- frames that were not drawn

var (
	framesDrawn   atomic.Uint64
	framesSkipped atomic.Uint64
	lastSkipped   atomic.Bool
	keepAllFrames atomic.Bool
)

// FrameStats reports how many frames were drawn and presented, and how many
// were left out because they equalled the one on the screen.
func FrameStats() (drawn, skipped uint64) {
	return framesDrawn.Load(), framesSkipped.Load()
}

// LastFrameSkipped reports whether the latest frame was left out. A loop that
// waits for the display to take a frame (vsync) does not wait then, so the
// client has to keep its own pace.
func LastFrameSkipped() bool { return lastSkipped.Load() }

// PathStats is what gpu.PathStats says: clip paths seen, found in the cache of
// coverage, put into it, and left out of it (too large, or not paths).
func PathStats() (total, hit, added, skipped uint64) { return gpu.PathStats() }

// DrawEveryFrame turns the leaving out of equal frames off (true) or on.
func DrawEveryFrame(on bool) { keepAllFrames.Store(on) }

// DamageStats is what gpu.DamageStats says.
func DamageStats() (full, part, area, comp uint64) { return gpu.DamageStats() }
