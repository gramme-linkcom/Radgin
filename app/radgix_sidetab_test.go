package main

import (
	"archive/zip"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"radgin/core"
	"radgin/theme"
)

// A panel with tab: true gets its own icon in the activity bar; clicking it
// shows the panel in the side panel, and its buttons work there. The
// extensions view only points at the tab.
func TestRadgixSideTab(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RADGIX_DIR", filepath.Join(dir, "ext"))
	p := filepath.Join(dir, "side.rep")
	f, _ := os.Create(p)
	zw := zip.NewWriter(f)
	add := func(n, c string) { w, _ := zw.Create(n); w.Write([]byte(c)) }
	add("extension.json", `{"id":"side","name":"Side","version":"1.0.0","api":2,"publisher":"me","permissions":["ui"]}`)
	add("main.js", `
		let n = 0;
		radgix.ui.panel({ title: "Cloudy", tab: true, icon: "cloud",
			render: function () { return { type: "button", id: "b", text: "押す " + n }; },
			onEvent: function () { n++; radgix.ui.status("n " + n); } });
	`)
	zw.Close()
	f.Close()
	u := memUI()
	u.cfg = core.Settings{FontSize: 15, Radgix: true}
	u.initRadgix()
	u.rgxDrop([]string{p})
	u.rgxDlg.agree.Value = true
	u.rgxDlg.bOK.Click()
	rgxFrame(u, func(g layout.Context) { u.rgxDialogView(g) })
	if u.rgxDlg != nil {
		t.Fatalf("not installed: %q", u.rgxDlg.err)
	}

	top, _ := u.activityItems()
	var it *activityItem
	for i := range top {
		if top[i].ext == "side" {
			it = &top[i]
		}
	}
	if it == nil || it.label != "Cloudy" || it.view != sideExtTab {
		t.Fatalf("no tab in the activity bar: %+v", top)
	}
	it.c.Click()
	rgxFrame(u, func(g layout.Context) { u.activityBar(g) })
	if u.gen.sideView != sideExtTab || u.gen.sideExtID != "side" || u.gen.sideHidden {
		t.Fatalf("view %d ext %q hidden %v", u.gen.sideView, u.gen.sideExtID, u.gen.sideHidden)
	}
	rgxFrame(u, func(g layout.Context) { u.sidePanel(g) })
	if os.Getenv("RADGIN_SHOT") != "" {
		shot(t, "radgix_sidetab", image.Pt(420, 480), func(g layout.Context) {
			theme.Fill(g, image.Rectangle{Max: g.Constraints.Max}, theme.Bg1)
			ga := g
			ga.Constraints = layout.Exact(image.Pt(g.Dp(48), g.Constraints.Max.Y))
			u.activityBar(ga)
			defer op.Offset(image.Pt(g.Dp(48), 0)).Push(g.Ops).Pop()
			g.Constraints = layout.Exact(image.Pt(g.Constraints.Max.X-g.Dp(48), g.Constraints.Max.Y))
			u.sidePanel(g)
		})
	}
	u.rgxW("side/n").click.Click()
	rgxFrame(u, func(g layout.Context) { u.sidePanel(g) })
	if u.rgxStatusText() != "n 1" {
		t.Fatalf("button in the tab: status %q", u.rgxStatusText())
	}
	// clicking the tab again hides the side panel, as the other views
	it.c.Click()
	rgxFrame(u, func(g layout.Context) { u.activityBar(g) })
	if !u.gen.sideHidden {
		t.Error("not hidden on the second click")
	}
	// another view clears the extension
	u.showSide(sideExplorer)
	if u.gen.sideExtID != "" {
		t.Error("extension kept after switching views")
	}
	// turned off: the tab goes away, and a shown tab falls back to the explorer
	u.gen.sideView, u.gen.sideExtID, u.gen.sideHidden = sideExtTab, "side", false
	u.rgxToggle(u.rgx.store.List()[0])
	top, _ = u.activityItems()
	for _, x := range top {
		if x.ext == "side" {
			t.Fatal("tab still there after turning it off")
		}
	}
	rgxFrame(u, func(g layout.Context) { u.sidePanel(g) })
	if u.gen.sideView != sideExplorer {
		t.Errorf("view %d after the extension stopped", u.gen.sideView)
	}
}

// When the icons do not fit above the settings, the upper ones scroll with
// the wheel; the settings stay put.
func TestActivityBarScrolls(t *testing.T) {
	u := memUI()
	r := new(input.Router)
	size := image.Pt(48, 200) // room for 3 upper icons (5 are there)
	frame := func() {
		var ops op.Ops
		gtx := layout.Context{Ops: &ops, Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(size), Source: r.Source()}
		u.activityBar(gtx)
		r.Frame(&ops)
	}
	frame()
	r.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(24, 40)})
	r.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(24, 40), Scroll: f32.Pt(0, 500)})
	frame()
	top, _ := u.activityItems()
	if want := len(top)*48 - (200 - 48 - 4); u.gen.actScroll != want {
		t.Fatalf("scrolled to %d, want the end %d", u.gen.actScroll, want)
	}
	// the last upper icon is now clickable, and the settings still are
	r.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(24, 130)},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(24, 130)})
	frame()
	frame()
	if u.gen.sideView != top[len(top)-1].view {
		t.Errorf("view %d after clicking the last icon", u.gen.sideView)
	}
	// the settings stay at the bottom and still answer
	// (pressed only: opening them needs the engine)
	r.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(24, 175)})
	frame()
	if !u.gen.bActSettings.Pressed() {
		t.Error("the settings icon is not under the pointer while scrolled")
	}
	r.Queue(pointer.Event{Kind: pointer.Cancel})
	frame()
	// back up
	r.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(24, 40), Scroll: f32.Pt(0, -1000)})
	frame()
	if u.gen.actScroll != 0 {
		t.Errorf("scroll %d after scrolling back", u.gen.actScroll)
	}
}
