//go:build windows

package main

import (
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"radgin/i18n"
	"testing"
	"time"

	"gioui.org/gpu/headless"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"radgin/theme"
)

// TestShotUpdater draws the updater's pages off screen:
// RADGIN_SHOT=dir go test ./installer -run ShotUpdater
func TestShotUpdater(t *testing.T) {
	dir := os.Getenv("RADGIN_SHOT")
	if dir == "" {
		t.Skip("RADGIN_SHOT is not set")
	}
	if l := os.Getenv("RADGIN_SHOT_LANG"); l != "" {
		i18n.Set(l)
		defer i18n.Set("ja")
	}
	f := theme.LoadFonts("", "")
	size := image.Pt(780, 495) // 520×330 dp at 1.5
	for _, c := range []struct {
		name string
		g    *wizard
	}{
		{"upd_ask", &wizard{upd: &updState{tag: "v0.4.0", size: 30_600_000}}},
		{"upd_work", &wizard{upd: &updState{tag: "v0.4.0", size: 30_600_000}, page: pgWork, step: "12.3 / 30.6 MB", frac: 0.4}},
		{"upd_latest", &wizard{upd: &updState{note: "お使いの Radgin は最新の版です（0.4.0）。"}, page: pgDone}},
		{"upd_err", &wizard{upd: &updState{}, page: pgDone, err: errors.New("更新を確認できません（ネットにつながっていますか？）")}},
	} {
		c.g.f = f
		w, err := headless.NewWindow(size.X, size.Y)
		if err != nil {
			t.Skip("no GPU:", err)
		}
		var ops op.Ops
		c.g.layout(layout.Context{Ops: &ops, Now: time.Now(), Metric: unit.Metric{PxPerDp: 1.5, PxPerSp: 1.5},
			Constraints: layout.Exact(size)})
		if err := w.Frame(&ops); err != nil {
			t.Fatal(err)
		}
		img := image.NewRGBA(image.Rectangle{Max: size})
		w.Screenshot(img)
		w.Release()
		out, _ := os.Create(filepath.Join(dir, c.name+".png"))
		png.Encode(out, img)
		out.Close()
	}
}

// TestShotSetup draws the setup's pages off screen:
// RADGIN_SHOT=dir go test ./installer -run ShotSetup
func TestShotSetup(t *testing.T) {
	dir := os.Getenv("RADGIN_SHOT")
	if dir == "" {
		t.Skip("RADGIN_SHOT is not set")
	}
	f := theme.LoadFonts("", "")
	size := image.Pt(840, 705) // 560×470 dp at 1.5
	fresh := func() *wizard {
		g := &wizard{}
		g.startMenu.Value, g.desktop.Value, g.menu.Value, g.assoc.Value = true, true, true, true
		g.launchNow.Value, g.openDefaults.Value = true, true
		return g
	}
	maint := fresh()
	maint.maint, maint.instVer = true, "0.8.2"
	repair := fresh()
	repair.repair, repair.instVer = true, "0.8.2"
	done := fresh()
	done.page, done.didAssoc = pgDone, true
	for _, c := range []struct {
		name string
		g    *wizard
	}{
		{"setup_fresh", fresh()},
		{"setup_maint", maint},
		{"setup_repair", repair},
		{"setup_done", done},
	} {
		c.g.f = f
		w, err := headless.NewWindow(size.X, size.Y)
		if err != nil {
			t.Skip("no GPU:", err)
		}
		var ops op.Ops
		c.g.layout(layout.Context{Ops: &ops, Now: time.Now(), Metric: unit.Metric{PxPerDp: 1.5, PxPerSp: 1.5},
			Constraints: layout.Exact(size)})
		if err := w.Frame(&ops); err != nil {
			t.Fatal(err)
		}
		img := image.NewRGBA(image.Rectangle{Max: size})
		w.Screenshot(img)
		w.Release()
		out, _ := os.Create(filepath.Join(dir, c.name+".png"))
		png.Encode(out, img)
		out.Close()
	}
}
