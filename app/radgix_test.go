package main

import (
	"archive/zip"
	"image"
	"os"
	"path/filepath"
	"radgin/i18n"
	"strings"
	"testing"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"radgin/core"
	"radgin/radgix"
)

func rgxTestPack(t *testing.T, dir string) string {
	t.Helper()
	p := filepath.Join(dir, "hello.rep")
	f, _ := os.Create(p)
	zw := zip.NewWriter(f)
	add := func(n, c string) { w, _ := zw.Create(n); w.Write([]byte(c)) }
	add("extension.json", `{"id":"hello","name":"Hello","version":"1.0.0","api":1,"publisher":"me","permissions":["ui","editor.read"]}`)
	add("main.js", `
		let n = 0;
		radgix.command("hi", "あいさつ", function () { n++; radgix.ui.status("hi " + n); });
		radgix.ui.panel({ title: "Hello", render: function () { return { type: "button", id: "b", text: "押す" }; },
			onEvent: function (id) { n += 10; radgix.ui.status("ev " + n); } });
	`)
	zw.Close()
	f.Close()
	return p
}

func rgxFrame(u *UI, f func(layout.Context)) {
	var ops op.Ops
	gtx := layout.Context{Ops: &ops, Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(900, 700))}
	f(gtx)
}

// With the setting off nothing starts, and a dropped pack says it is disabled.
func TestRadgixOffIsInert(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RADGIX_DIR", filepath.Join(dir, "ext"))
	u := memUI()
	u.initRadgix()
	if u.rgx != nil {
		t.Fatal("started with the setting off")
	}
	if !u.rgxDrop([]string{rgxTestPack(t, dir)}) {
		t.Fatal("a .rep was not taken")
	}
	if u.rgxDlg == nil || !strings.Contains(u.rgxDlg.notice, rgxDisabledMsg) {
		t.Fatalf("no 'disabled' message: %+v", u.rgxDlg)
	}
	if u.rgxDrop([]string{"a.txt"}) {
		t.Error("a normal file was taken")
	}
	if _, err := os.Stat(filepath.Join(dir, "ext")); err == nil {
		t.Error("the extensions folder was created while Radgix is off")
	}
	if len(u.rgxCommands()) != 1 { // only the one that explains it
		t.Errorf("commands with Radgix off: %d", len(u.rgxCommands()))
	}
}

// Install: a wrong checksum blocks, the box must be ticked, then the
// extension runs with the permissions that were shown.
func TestRadgixInstallFlow(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RADGIX_DIR", filepath.Join(dir, "ext"))
	u := memUI()
	u.cfg = core.Settings{FontSize: 15, Radgix: true}
	u.initRadgix()
	if u.rgx == nil {
		t.Fatal("not started")
	}
	pack := rgxTestPack(t, dir)
	u.rgxDrop([]string{pack})
	d := u.rgxDlg
	if d == nil || d.notice != "" || d.info.Manifest.ID != "hello" || len(d.info.SHA256) != 64 {
		t.Fatalf("dialog %+v", d)
	}
	click := func() {
		rgxFrame(u, func(g layout.Context) { u.rgxDialogView(g) })
		d.bOK.Click()
		rgxFrame(u, func(g layout.Context) { u.rgxDialogView(g) })
	}

	click() // not agreed yet
	if u.rgxDlg == nil || len(u.rgx.store.List()) != 0 {
		t.Fatal("installed without agreeing")
	}
	d.agree.Value = true
	d.sum.SetText("sha256:" + strings.Repeat("0", 64))
	click() // wrong checksum
	if u.rgxDlg == nil || len(u.rgx.store.List()) != 0 {
		t.Fatal("installed with a wrong checksum")
	}
	d.sum.SetText(strings.ToUpper(d.info.SHA256))
	click()
	if u.rgxDlg != nil {
		t.Fatalf("not installed: %q", d.err)
	}
	list := u.rgx.store.List()
	if len(list) != 1 || !list[0].State.Enabled || len(list[0].Granted()) != 2 || list[0].State.Sum != d.info.SHA256 {
		t.Fatalf("installed state: %+v", list)
	}
	// it runs: a palette command, and the panel's button
	var run func(layout.Context)
	for _, c := range u.rgxCommands() {
		if c.label == "Hello: あいさつ" {
			run = c.run
		}
	}
	if run == nil {
		t.Fatal("no palette command")
	}
	run(layout.Context{})
	if u.rgxStatusText() != "hi 1" {
		t.Fatalf("status %q", u.rgxStatusText())
	}
	rgxFrame(u, func(g layout.Context) { u.rgxPanel(g) })
	u.rgxW("hello/n").click.Click()
	rgxFrame(u, func(g layout.Context) { u.rgxPanel(g) })
	if u.rgxStatusText() != "ev 11" {
		t.Fatalf("panel event: status %q", u.rgxStatusText())
	}
	// turn off: its command and status go away
	u.rgxToggle(u.rgx.store.List()[0])
	if u.rgxStatusText() != "" || len(u.rgx.host.Commands()) != 0 {
		t.Error("still active after turning it off")
	}
	// take a permission back: the API stops working
	u.rgxToggle(u.rgx.store.List()[0])
	u.rgx.store.Update("hello", func(s *radgix.State) { s.Approved = []string{"editor.read"} })
	u.rgxReload()
	u.rgx.host.RunCommand("hello", "hi")
	if u.rgxStatusText() != "" {
		t.Error("ui API worked without the permission")
	}
}

func TestRadgixShots(t *testing.T) {
	if os.Getenv("RADGIN_SHOT_LANG") != "" {
		i18n.Set(os.Getenv("RADGIN_SHOT_LANG"))
		defer i18n.Set("ja")
	}
	dir := t.TempDir()
	t.Setenv("RADGIX_DIR", filepath.Join(dir, "ext"))
	u := memUI()
	u.cfg = core.Settings{FontSize: 15, Radgix: true}
	u.initRadgix()
	u.rgxDrop([]string{rgxTestPack(t, dir)})
	d := u.rgxDlg
	d.agree.Value = true
	shot(t, "radgix_install", image.Pt(900, 860), func(g layout.Context) { u.rgxDialogView(g) })
	d.bOK.Click()
	rgxFrame(u, func(g layout.Context) { u.rgxDialogView(g) })
	u.rgx.sel = "hello"
	shot(t, "radgix_panel", image.Pt(340, 600), func(g layout.Context) { u.rgxPanel(g) })
}

// The extensions tab opens once, is not kept between runs, and draws.
func TestRadgixTab(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RADGIX_DIR", filepath.Join(dir, "ext"))
	u := memUI()
	u.cfg = core.Settings{FontSize: 15, Radgix: true}
	u.initRadgix()
	u.rgxDrop([]string{rgxTestPack(t, dir)})
	u.rgxDlg.agree.Value = true
	u.rgxDlg.bOK.Click()
	rgxFrame(u, func(g layout.Context) { u.rgxDialogView(g) })
	u.openRgxTab("hello")
	u.openRgxTab("hello")
	n := 0
	for _, tb := range u.gen.tabs {
		if tb.rgxTab {
			n++
			if tb.dirty() || tb.name() != "拡張機能" {
				t.Errorf("tab: dirty %v name %q", tb.dirty(), tb.name())
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d extension tabs", n)
	}
	if s, _ := u.genSnapshot(true); len(s.Tabs) != 0 {
		t.Errorf("the tab was kept: %+v", s.Tabs)
	}
	shot(t, "radgix_tab", image.Pt(900, 600), func(g layout.Context) { u.rgxTabView(g) })
	u.rgx.sel = ""
	rgxFrame(u, func(g layout.Context) { u.rgxTabView(g) })
}
