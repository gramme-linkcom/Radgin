package main

import (
	"image"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"radgin/core"
	"radgin/i18n"
	"radgin/theme"
)

// The secret word in the palette turns osu! mode on, keeps it, and makes its
// settings appear; other text does not. The editors follow the setting.
func TestOsuUnlock(t *testing.T) {
	dir, _ := os.MkdirTemp("", "radgin-osu")
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("APPDATA", dir)
	t.Setenv("LOCALAPPDATA", dir)
	eng := core.New()
	defer eng.Close()
	u := newUI(nil, eng, loadFonts("", ""), nil)
	t.Cleanup(func() { i18n.Set("ja") })
	hasOsu := func() bool {
		u.openSettings()
		var ops op.Ops
		gtx := layout.Context{Ops: &ops, Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(900, 700))}
		for _, it := range u.setItems(gtx) {
			if it.title == tr("osu!モード") { // in the language newUI chose
				return true
			}
		}
		return false
	}
	if hasOsu() || u.osuPalette("welcome to osu") || u.osuPalette("osu") {
		t.Fatal("osu! mode shows before the word, or another word unlocked it")
	}
	if !u.osuPalette("  welcome_to_osu!  ") {
		t.Fatal("the word was not taken")
	}
	if s := eng.GetSettings(); !s.OsuUnlocked || !s.OsuMode {
		t.Fatalf("not kept: %+v", s)
	}
	if !hasOsu() || !u.sOsu.Value {
		t.Fatal("no osu! mode in the settings after the word")
	}
	ed := u.cur()
	if ed == nil {
		t.Skip("no editor")
	}
	u.applyLook(ed)
	if !ed.Osu || ed.OnOsuHit == nil {
		t.Error("the editor did not turn osu! mode on")
	}
	u.cfg.OsuMode = false
	u.applyLook(ed)
	if ed.Osu || ed.OnOsuHit != nil {
		t.Error("the editor kept osu! mode after turning it off")
	}
}

// RADGIN_SHOT=dir: the effects in the middle of a fall, for looking at.
func TestShotOsu(t *testing.T) {
	u := memUI()
	u.cfg.OsuMode = true
	tb := u.newTab("a.ts")
	tb.ed.SetText("function fib(n: number) {\n  if (n <= 1) return n;\n  return fib(n - 1) + fib(n - 2);\n}\n")
	ed := tb.ed
	u.applyLook(ed)
	start := time.Now()
	draw := func(g layout.Context) { ed.Layout(g) }
	// a first frame to place the text
	var ops op.Ops
	draw(layout.Context{Ops: &ops, Now: start, Metric: unit.Metric{PxPerDp: 1.5, PxPerSp: 1.5}, Constraints: layout.Exact(image.Pt(700, 260))})
	ed.OnOsuHit = nil // no sound in a test
	line3 := len("function fib(n: number) {\n  if (n <= 1) return n;\n")
	end := line3 + len("  return fib(n - 1) + fib(n - 2);")
	for i := 0; i < 8; i++ {
		ed.DeleteForTest(end-1-i, end-i)
	}
	ed.InsertForTest(end-8, "x")
	shot(t, "osu", image.Pt(700, 260), func(g layout.Context) {
		g.Now = time.Now().Add(180 * time.Millisecond)
		ed.Layout(g)
	})
}

// Typing and Backspace play their own WAVs; with no Backspace WAV, typing's.
func TestOsuSounds(t *testing.T) {
	dir := t.TempDir()
	wav := func(name string, tag byte) string {
		p := filepath.Join(dir, name)
		os.WriteFile(p, append([]byte("RIFF\x00\x00\x00\x00WAVEfmt "), tag), 0o644)
		return p
	}
	hit, back := wav("hit.wav", 1), wav("back.wav", 2)
	var played []byte
	old := osuPlay
	osuPlay = func(b []byte) { played = append(played, b[len(b)-1]) }
	defer func() { osuPlay = old }()
	u := memUI()
	u.cfg.OsuSound = hit
	u.osuHit("type")
	u.osuHit("delete") // no Backspace sound yet: typing's
	u.cfg.OsuSoundDel = `"` + back + `"`
	u.osuHit("delete")
	u.osuHit("type")
	if string(played) != "\x01\x01\x02\x01" {
		t.Fatalf("played %v", played)
	}
}

// The trail: a line along the recent path, gone after a moment; RADGIN_SHOT
// shows it.
func TestOsuTrail(t *testing.T) {
	u := memUI()
	u.cfg.OsuMode = true
	now := time.Now()
	for i := 0; i <= 30; i++ {
		x := 40 + i*14
		y := 150 + int(80*math.Sin(float64(i)/5))
		u.osuTrack(image.Pt(x, y), now.Add(time.Duration(i-30)*8*time.Millisecond))
	}
	u.osuTrack(image.Pt(460, 150), now) // the same point again is not kept twice
	n := len(u.osuTrail)
	shot(t, "osu-trail", image.Pt(520, 300), func(g layout.Context) {
		g.Now = now
		paintBg(g)
		u.osuTrailLayout(g)
	})
	var ops op.Ops
	u.osuTrailLayout(layout.Context{Ops: &ops, Now: now.Add(time.Second)})
	if n < 20 || len(u.osuTrail) != 0 {
		t.Fatalf("points %d, left after a second %d", n, len(u.osuTrail))
	}
	u.cfg.OsuMode = false
	u.osuTrack(image.Pt(1, 1), now)
	if len(u.osuTrail) != 0 {
		t.Error("kept a point with osu! mode off")
	}
}

func paintBg(g layout.Context) {
	theme.Fill(g, image.Rectangle{Max: g.Constraints.Max}, theme.Bg1)
}
