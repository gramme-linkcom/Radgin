package main

import (
	"image"
	"math"
	"os"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"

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

// osuHit plays the chosen WAV (read once, kept while it is the same file).
func (u *UI) osuHit(kind string) {
	p := strings.Trim(strings.TrimSpace(u.cfg.OsuSound), `"`)
	if p == "" {
		return
	}
	if u.osuSound == nil || u.osuSoundPath != p {
		if len(u.osuSound) > 0 {
			stopWAV() // it may still be playing from the old buffer
		}
		u.osuSoundPath, u.osuSound = p, []byte{}
		if fi, err := os.Stat(p); err == nil && fi.Size() <= 2<<20 {
			if b, err := os.ReadFile(p); err == nil && len(b) > 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WAVE" {
				u.osuSound = b
			}
		}
		if len(u.osuSound) == 0 {
			u.status(tr("osu!モードの音を読めません（2 MB までの WAV を指定してください）"), msgBad)
		}
	}
	if len(u.osuSound) > 0 {
		playWAV(u.osuSound)
	}
}

// osuTrail is where the pointer has been, for the trail.
type osuPt struct {
	p image.Point
	t time.Time
}

const osuTrailDur = 220 * time.Millisecond

// osuTrack notes a pointer position for the trail.
func (u *UI) osuTrack(p image.Point, now time.Time) {
	if !u.cfg.OsuMode {
		u.osuTrail = u.osuTrail[:0]
		return
	}
	if len(u.osuTrail) >= 48 {
		u.osuTrail = u.osuTrail[1:]
	}
	u.osuTrail = append(u.osuTrail, osuPt{p, now})
}

// osuTrailLayout draws the trail: dots along the path, smaller and fainter
// the older they are, gone after a moment.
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
	for i, q := range keep {
		p := float32(gtx.Now.Sub(q.t)) / float32(osuTrailDur)
		// fill the gaps of a fast move
		var prev image.Point
		if i > 0 {
			prev = keep[i-1].p
		} else {
			prev = q.p
		}
		steps := max(1, int(dist(prev, q.p)/float32(gtx.Dp(4))))
		for s := 1; s <= steps; s++ {
			pt := prev.Add(q.p.Sub(prev).Mul(s).Div(steps))
			r := int(float32(gtx.Dp(5)) * (1 - 0.7*p))
			a := uint8(170 * (1 - p))
			c := theme.Alpha(theme.RGB(0xffd6ec), a)
			st := clip.Ellipse(image.Rect(pt.X-r, pt.Y-r, pt.X+r, pt.Y+r)).Push(gtx.Ops)
			theme.Fill(gtx, image.Rect(pt.X-r, pt.Y-r, pt.X+r, pt.Y+r), c)
			st.Pop()
		}
	}
	if len(keep) > 0 {
		gtx.Execute(op.InvalidateCmd{})
	}
}

func dist(a, b image.Point) float32 {
	d := a.Sub(b)
	return float32(math.Hypot(float64(d.X), float64(d.Y)))
}
