package editor

import (
	"image"
	"math/rand/v2"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"radgin/theme"
)

// osu! mode (a hidden easter egg, turned on from the command palette): typed
// characters fade in, deleted ones drop off the line and fade out, and each
// key calls OnOsuHit (the app plays a sound). Nothing here runs while Osu is
// off, and the effects keep at most a few dozen entries for under a second.

const (
	osuInDur   = 140 * time.Millisecond
	osuFallDur = 650 * time.Millisecond
	osuMaxFx   = 96
)

// osuIn is text just typed, fading in.
type osuIn struct {
	off, n int
	t0     time.Time
}

// osuDrop is one deleted character, falling.
type osuDrop struct {
	s      string
	x, y   float32 // where it stood (the middle of its cell), as drawn then
	vx, vy float32 // px/s
	t0     time.Time
}

// osuEdit notes an edit for the effects, before it is applied.
func (e *CodeEditor) osuEdit(start, end int, s, kind string) {
	if !e.Osu {
		return
	}
	now := time.Now()
	if end > start && end-start <= 64 && e.charW > 0 {
		for off := start; off < end; off++ {
			r := e.Buf.at(off)
			if r == '\n' || r == ' ' || r == '\t' {
				continue
			}
			x, y := e.offsetXY(off)
			if len(e.osuDrops) >= osuMaxFx {
				e.osuDrops = e.osuDrops[1:]
			}
			e.osuDrops = append(e.osuDrops, osuDrop{s: string(r), x: float32(x), y: float32(y),
				vx: (rand.Float32() - 0.5) * 60, vy: -40 - rand.Float32()*40, t0: now})
		}
	}
	if kind == "type" && s != "" {
		if len(e.osuIns) >= osuMaxFx {
			e.osuIns = e.osuIns[1:]
		}
		e.osuIns = append(e.osuIns, osuIn{off: start, n: len([]rune(s)), t0: now})
	}
	if (kind == "type" || kind == "delete") && e.OnOsuHit != nil {
		e.OnOsuHit(kind)
	}
}

// offsetXY is the middle of the character at off, as last drawn.
func (e *CodeEditor) offsetXY(off int) (int, int) {
	l := e.Buf.lineOf(off)
	line := e.Buf.line(l)
	col := 0
	for k := 0; k < off-e.Buf.lineStart(l) && k < len(line); k++ {
		col += runeCols(line[k], col)
	}
	return e.PointAt(l, col)
}

// layoutOsu draws the effects over the text.
func (e *CodeEditor) layoutOsu(gtx layout.Context) {
	if len(e.osuIns) == 0 && len(e.osuDrops) == 0 {
		return
	}
	now := gtx.Now
	// typed text: a cover of the background that clears away
	ins := e.osuIns[:0]
	for _, in := range e.osuIns {
		p := float32(now.Sub(in.t0)) / float32(osuInDur)
		if p >= 1 || in.off+in.n > e.Buf.Len() {
			continue
		}
		ins = append(ins, in)
		a := uint8(220 * (1 - p) * (1 - p))
		for k := 0; k < in.n; k++ {
			x, y := e.offsetXY(in.off + k)
			w := int(e.charW*float32(runeCols(e.Buf.at(in.off+k), 0))) + 1
			r := image.Rect(x-int(e.charW/2)-1, y-e.lineH/2, x-int(e.charW/2)+w, y+e.lineH/2)
			theme.Fill(gtx, r, theme.Alpha(theme.Bg1, a))
		}
	}
	e.osuIns = ins
	// deleted text: thrown up a little, then falling, shrinking and fading
	drops := e.osuDrops[:0]
	g := float32(gtx.Dp(1400))
	for _, d := range e.osuDrops {
		t := float32(now.Sub(d.t0).Seconds())
		p := t / float32(osuFallDur.Seconds())
		if p >= 1 {
			continue
		}
		drops = append(drops, d)
		x := d.x + d.vx*t
		y := d.y + d.vy*t + 0.5*g*t*t
		col := theme.Alpha(theme.Fg3, uint8(230*(1-p)))
		size := e.FontSize * unit.Sp(1-0.35*p)
		m := op.Record(gtx.Ops)
		lg := gtx
		lg.Constraints.Min = image.Point{}
		dim := theme.Label(lg, e.f.Shaper, e.f.Mono, size, col, d.s)
		call := m.Stop()
		st := op.Offset(image.Pt(int(x)-dim.Size.X/2, int(y)-dim.Size.Y/2)).Push(gtx.Ops)
		call.Add(gtx.Ops)
		st.Pop()
	}
	e.osuDrops = drops
	if len(e.osuIns) > 0 || len(e.osuDrops) > 0 {
		gtx.Execute(op.InvalidateCmd{})
	}
}

// DeleteForTest and InsertForTest edit as a key would (for tests).
func (e *CodeEditor) DeleteForTest(a, b int)         { e.edit(a, b, "", "delete") }
func (e *CodeEditor) InsertForTest(at int, s string) { e.edit(at, at, s, "type") }
