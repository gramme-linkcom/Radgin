package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/app"
	"gioui.org/layout"
	"gioui.org/op"

	"radgin/core"
	"radgin/cxx"
	"radgin/editor"
)

// The tabs' language server (lsptest's, played by the test binary): it
// starts for an opened file and draws its errors there, answers through the
// editor's hooks, serves the other tabs of its folder, sleeps when unused,
// wakes on an edit and stops with the last tab.
func TestLanguageServerOfTheTabs(t *testing.T) {
	t.Setenv("RADGIN_LSP_HELPER", "1")
	self, _ := os.Executable()
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.fk"), filepath.Join(dir, "b.fk")
	os.WriteFile(a, []byte("def alpha():\nalpha() bad\n"), 0o644)
	os.WriteFile(b, []byte("meh\n"), 0o644)
	eng := core.New()
	s := eng.GetSettings()
	s.LSPServers = []core.LSPServer{{Name: "fake", Ext: []string{"fk"}, Cmd: self}}
	eng.UseSettings(s)
	u := &UI{mode: modeGen, w: new(app.Window), eng: eng, cfg: s}
	open := func(path string) *genTab {
		tab := &genTab{path: path, ed: editor.NewCodeEditor(nil)}
		text, _ := os.ReadFile(path)
		tab.ed.SetFileText(string(text))
		tab.saved = tab.ed.Buf.Version
		u.gen.tabs = append(u.gen.tabs, tab)
		u.gen.cur = len(u.gen.tabs) - 1
		return tab
	}
	now := time.Now() // the server's last use is wall-clock time
	frame := func(d time.Duration) {
		now = now.Add(d)
		var ops op.Ops
		u.syncGenLSP(layout.Context{Ops: &ops, Now: now})
	}
	wait := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			u.drain()
			if ok() {
				return
			}
		}
		t.Fatal(what)
	}
	msgAt := func(tab *genTab, off int) string {
		tab.ed.PlaceCaret(off)
		m, _ := tab.ed.DiagAtCaret()
		return m
	}

	ta := open(a)
	frame(0)
	in := ta.lsp.inst
	if in == nil || ta.ed.Remote == nil || ta.ed.RemoteHover == nil || ta.ed.Definition == nil {
		t.Fatal("no server for the tab")
	}
	wait("the error of a.fk", func() bool { return msgAt(ta, 13) == "fake: bad here" })
	if st := u.lspState(ta); st != "fake" {
		t.Fatal(st)
	}

	var items []editor.CompItem
	ta.ed.Remote(ta.ed.Text(), 1, 2, func(its []editor.CompItem) { items = its })
	wait("completions", func() bool { return items != nil })
	if items[0].Label != "alpha" || len(items) != 3 {
		t.Fatalf("completions %+v", items)
	}
	var hv *cxx.Hover
	ta.ed.RemoteHover(ta.ed.Text(), 1, 1, func(h *cxx.Hover) { hv = h })
	wait("hover", func() bool { return hv != nil })
	if hv.Kind != "fake" || hv.Title != "func alpha()" {
		t.Fatalf("hover %+v", hv)
	}
	ta.ed.PlaceCaret(13)
	ta.ed.Definition(ta.ed.Text(), 1, 0)
	wait("the jump to the definition", func() bool { return ta.ed.Caret() == 4 })
	u.jumpBack()
	if ta.ed.Caret() != 13 || len(u.jumps) != 0 {
		t.Fatal("not back:", ta.ed.Caret())
	}

	tb := open(b) // the same folder: the same server
	frame(0)
	if tb.lsp.inst != in {
		t.Fatal("a second server")
	}
	wait("the warning of b.fk", func() bool { return msgAt(tb, 0) == "fake: meh here" })

	tb.ed.SetSearch("meh", true)
	tb.ed.ReplaceAll("bad")
	frame(0)
	frame(100 * time.Millisecond)
	if tb.lsp.sentVer == tb.ed.Buf.Version {
		t.Fatal("sent while typing")
	}
	frame(time.Second)
	wait("the error after the edit", func() bool { return msgAt(tb, 0) == "fake: bad here" })

	frame(4 * time.Minute) // unused: asleep, the marks stay
	if in.cl != nil || u.lspState(tb) != "fake（休止中）" || msgAt(tb, 0) != "fake: bad here" {
		t.Fatalf("not asleep: %v %q", in.cl != nil, u.lspState(tb))
	}
	tb.ed.SetSearch("bad", true)
	tb.ed.ReplaceAll("meh")
	frame(0)
	frame(time.Second) // an edit wakes it
	wait("awake again", func() bool { return in.cl != nil && msgAt(tb, 0) == "fake: meh here" })

	// turned off in the settings: the tabs let go of it
	s.LSPServers = []core.LSPServer{{Ext: []string{"fk"}}}
	eng.UseSettings(s)
	u.cfg = s
	u.lspGen++
	running := in.cl
	for _, tab := range u.gen.tabs {
		u.attachLSP(tab)
	}
	if ta.lsp.inst != nil || tb.ed.Remote != nil || msgAt(tb, 0) != "" || len(u.lsps) != 0 {
		t.Fatal("still attached")
	}
	wait("the server's end", func() bool { return !running.Alive() })

	// on again; closing the last tab stops it
	s.LSPServers = []core.LSPServer{{Name: "fake", Ext: []string{"fk"}, Cmd: self}}
	eng.UseSettings(s)
	u.cfg = s
	u.lspGen++
	frame(0)
	in = tb.lsp.inst
	wait("started again", func() bool { return in != nil && in.cl != nil })
	running = in.cl
	tb.saved = tb.ed.Buf.Version
	u.closeTab(1)
	u.closeTab(0)
	if len(u.lsps) != 0 {
		t.Fatal("left running")
	}
	wait("the server's end after the last tab", func() bool { return !running.Alive() })
}
