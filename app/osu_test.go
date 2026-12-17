package main

import (
	"image"
	"os"
	"testing"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"radgin/core"
	"radgin/i18n"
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
