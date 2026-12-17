package main

import (
	"image"
	"os"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"radgin/editor"
	"radgin/theme"
)

// ---------------------------------------------------------------- osu! mode
//
// A hidden easter egg. Typing "welcome_to_osu!" in the command palette and
// pressing Enter turns it on, and from then on the settings (エディター)
// show "osu!モード" to switch it. While it is on: typed characters fade in,
// deleted ones fall off the line, the pointer leaves a short trail, and each
// key plays the WAV the user chose (nothing when none is set; Radgin ships no
// sound of osu!'s). Off, none of it runs.

const osuWord = "welcome_to_osu!"

// osuPalette takes the palette's text when it is the secret word.
func (u *UI) osuPalette(text string) bool {
	if strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), ">")) != osuWord {
		return false
	}
	u.cfg.OsuUnlocked, u.cfg.OsuMode = true, true
	u.sOsu.Value = true
	if u.eng != nil {
		if err := u.eng.SaveSettings(u.cfg); err != nil {
			u.status(err.Error(), msgBad)
			return true
		}
	}
	u.status(tr("osu!モード: オン — 設定の「エディター」で切り替えられます"), msgNormal)
	return true
}

// osuApply sets an editor's effects from the setting.
func (u *UI) osuApply(ed *editor.CodeEditor) {
	if ed == nil {
		return
	}
	ed.Osu = u.cfg.OsuMode
	if ed.Osu {
		ed.OnOsuHit = u.osuHit
	} else {
		ed.OnOsuHit = nil
	}
}

// osuHit plays the WAV for the key: one for typing, one for Backspace and
// Delete (the typing one when that is empty). Each file is read once.
func (u *UI) osuHit(kind string) {
	p := u.cfg.OsuSound
	if kind == "delete" && strings.TrimSpace(u.cfg.OsuSoundDel) != "" {
		p = u.cfg.OsuSoundDel
	}
	p = strings.Trim(strings.TrimSpace(p), `"`)
	if p == "" {
		return
	}
	b, ok := u.osuWavs[p]
	if !ok {
		if u.osuWavs == nil || len(u.osuWavs) >= 4 { // a few files at most
			stopWAV() // one may be playing from a buffer let go here
			u.osuWavs = map[string][]byte{}
		}
		if fi, err := os.Stat(p); err == nil && fi.Size() <= 2<<20 {
			if d, err := os.ReadFile(p); err == nil && len(d) > 12 && string(d[:4]) == "RIFF" && string(d[8:12]) == "WAVE" {
				b = d
			}
		}
		u.osuWavs[p] = b
		if len(b) == 0 {
			u.status(tr("osu!モードの音を読めません（2 MB までの WAV を指定してください）"), msgBad)
		}
	}
	if len(b) > 0 {
		osuPlay(b)
	}
}

// osuTrail is where the pointer has been, for the trail.
type osuPt struct {
	p image.Point
	t time.Time
}

const osuTrailDur = 260 * time.Millisecond

// osuTrack notes a pointer position for the trail.
func (u *UI) osuTrack(p image.Point, now time.Time) {
	if !u.cfg.OsuMode {
		u.osuTrail = u.osuTrail[:0]
		return
	}
	if n := len(u.osuTrail); n > 0 && u.osuTrail[n-1].p == p {
		return
	}
	if len(u.osuTrail) >= 64 {
		u.osuTrail = u.osuTrail[1:]
	}
	u.osuTrail = append(u.osuTrail, osuPt{p, now})
}

// osuTrailLayout draws the trail as in osu!: a thin white line along the
// path the pointer took, fading and thinning toward its tail, gone after a
// moment.
func (u *UI) osuTrailLayout(gtx layout.Context) {
	if !u.cfg.OsuMode || len(u.osuTrail) == 0 {
		return
	}
	keep := u.osuTrail[:0]
	for _, q := range u.osuTrail {
		if gtx.Now.Sub(q.t) < osuTrailDur {
			keep = append(keep, q)
		}
	}
	u.osuTrail = keep
	w := float32(gtx.Dp(2))
	for i := 1; i < len(keep); i++ {
		a, b := keep[i-1], keep[i]
		age := float32(gtx.Now.Sub(b.t)) / float32(osuTrailDur) // 0 new .. 1 gone
		if age >= 1 {
			continue
		}
		var path clip.Path
		path.Begin(gtx.Ops)
		path.MoveTo(f32.Pt(float32(a.p.X), float32(a.p.Y)))
		path.LineTo(f32.Pt(float32(b.p.X), float32(b.p.Y)))
		st := clip.Stroke{Path: path.End(), Width: w * (1 - 0.6*age)}.Op().Push(gtx.Ops)
		paint.ColorOp{Color: theme.Alpha(theme.RGB(0xffffff), uint8(235*(1-age)*(1-age)))}.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		st.Pop()
	}
	if len(keep) > 0 {
		gtx.Execute(op.InvalidateCmd{})
	}
}

// osuPlay plays a sound (a test swaps it).
var osuPlay = playWAV
