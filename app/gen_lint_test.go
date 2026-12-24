package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/app"
	"gioui.org/layout"
	"gioui.org/op"

	"radgin/core"
	"radgin/core/lsptest"
	"radgin/editor"
)

// With RADGIN_LINT_HELPER set, the test binary plays an external checker:
// "stdin" reports on line 1 how much it read, "file" an error on line 2.
func TestMain(m *testing.M) {
	if os.Getenv("RADGIN_LSP_HELPER") != "" {
		lsptest.Serve(os.Stdin, os.Stdout) // or a language server (gen_lsp_test.go)
		os.Exit(0)
	}
	if os.Getenv("RADGIN_LINT_HELPER") != "" {
		switch os.Args[len(os.Args)-1] {
		case "stdin":
			b, _ := io.ReadAll(os.Stdin)
			fmt.Printf("-:1:1: warning: read %d bytes\n", len(b))
		case "file":
			fmt.Println("a.lua:2:1: error: from the saved file")
		}
		os.Exit(0)
	}
	// keep away from the user's settings and caches
	dir, err := os.MkdirTemp("", "radgin-app-test")
	if err != nil {
		panic(err)
	}
	os.Setenv("APPDATA", dir)
	os.Setenv("LOCALAPPDATA", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// The current tab's checkers: the one reading the text runs at once on an
// opened file, then once typing pauses; the one reading the file only when
// it is saved.
func TestCheckersOfTheCurrentTab(t *testing.T) {
	t.Setenv("RADGIN_LINT_HELPER", "1")
	self, _ := os.Executable()
	path := filepath.Join(t.TempDir(), "a.lua")
	os.WriteFile(path, []byte("print(1)\nprint(2)\n"), 0o644)
	eng := core.New()
	s := eng.GetSettings()
	s.LintTools = []core.LintTool{
		{Name: "typing", Ext: []string{"lua"}, Cmd: self, Stdin: true, Args: []string{"stdin"}},
		{Name: "saved", Ext: []string{"lua"}, Cmd: self, Args: []string{"file"}},
	}
	eng.UseSettings(s)
	u := &UI{mode: modeGen, w: new(app.Window), eng: eng, cfg: s}
	tab := &genTab{path: path, ed: editor.NewCodeEditor(nil)}
	tab.ed.SetFileText("print(1)\nprint(2)\n")
	tab.saved = tab.ed.Buf.Version
	u.gen.tabs = []*genTab{tab}

	now := time.Unix(1000, 0)
	frame := func(d time.Duration) {
		now = now.Add(d)
		var ops op.Ops
		u.syncGenLint(layout.Context{Ops: &ops, Now: now})
	}
	pending := func() int {
		u.qmu.Lock()
		defer u.qmu.Unlock()
		return len(u.queue)
	}
	answers := func(n int) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			if pending() >= n {
				u.drain()
				return
			}
		}
		t.Fatalf("%d answers did not come", n)
	}
	msgAt := func(off int) string {
		tab.ed.PlaceCaret(off)
		m, _ := tab.ed.DiagAtCaret()
		return m
	}

	frame(0)
	answers(2)
	if m := msgAt(0); m != "typing: read 18 bytes" {
		t.Fatalf("line 1: %q", m)
	}
	if m := msgAt(10); m != "saved: from the saved file" {
		t.Fatalf("line 2: %q", m)
	}

	tab.ed.SetSearch("1", true)
	tab.ed.ReplaceAll("10")
	if m := msgAt(0); m != "" {
		t.Fatalf("the edited line kept %q", m)
	}
	frame(100 * time.Millisecond)
	frame(100 * time.Millisecond)
	time.Sleep(200 * time.Millisecond)
	if pending() != 0 {
		t.Fatal("a check ran while typing")
	}
	frame(time.Second) // the pause: the text is checked again, the unsaved file is not
	answers(1)
	if m := msgAt(0); m != "typing: read 19 bytes" {
		t.Fatalf("line 1 after the pause: %q", m)
	}
	if m := msgAt(11); m != "saved: from the saved file" {
		t.Fatalf("line 2 after the pause: %q", m)
	}

	tab.saved = tab.ed.Buf.Version // saved: the file is checked again, once typing has paused
	frame(0)
	time.Sleep(200 * time.Millisecond)
	if pending() != 0 {
		t.Fatal("the file was checked at once: the autosave saves it again and again while typing")
	}
	frame(genLintFileDelay)
	answers(1)
	if r := tab.lint.runs[1]; r.doneVer != tab.saved {
		t.Fatalf("the file checker did not run after the save: %d, %d", r.doneVer, tab.saved)
	}

	u.cfg.NoLiveCheck = true
	frame(0)
	if m := msgAt(11); m != "" || len(tab.lint.runs) != 0 {
		t.Fatalf("turned off, yet %q", m)
	}
}

// Saving another file of the same kind has the tab checked again, though its
// own text did not change (a Java class made public elsewhere); a file of
// another kind does not.
func TestCheckedAgainAfterAnotherFileIsSaved(t *testing.T) {
	t.Setenv("RADGIN_LINT_HELPER", "1")
	self, _ := os.Executable()
	path := filepath.Join(t.TempDir(), "a.lua")
	os.WriteFile(path, []byte("print(1)\n"), 0o644)
	eng := core.New()
	s := eng.GetSettings()
	s.LintTools = []core.LintTool{{Name: "saved", Ext: []string{"lua"}, Cmd: self, Args: []string{"file"}}}
	eng.UseSettings(s)
	u := &UI{mode: modeGen, w: new(app.Window), eng: eng, cfg: s}
	tab := &genTab{path: path, ed: editor.NewCodeEditor(nil)}
	tab.ed.SetFileText("print(1)\n")
	tab.saved = tab.ed.Buf.Version
	u.gen.tabs = []*genTab{tab}
	now := time.Unix(1000, 0)
	// ran: whether a check answers after two seconds without typing
	ran := func(wait time.Duration) bool {
		for i := 0; i < 2; i++ {
			var ops op.Ops
			u.syncGenLint(layout.Context{Ops: &ops, Now: now})
			now = now.Add(2 * time.Second)
		}
		for end := time.Now().Add(wait); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			u.qmu.Lock()
			n := len(u.queue)
			u.qmu.Unlock()
			if n > 0 {
				u.drain()
				return true
			}
		}
		return false
	}
	if !ran(20 * time.Second) {
		t.Fatal("the opened file was not checked")
	}
	u.noteLintSave(filepath.Join(filepath.Dir(path), "notes.txt"))
	if ran(300 * time.Millisecond) {
		t.Error("checked again for a file of another kind")
	}
	u.noteLintSave(filepath.Join(filepath.Dir(path), "b.LUA"))
	if !ran(20 * time.Second) {
		t.Error("not checked again after another file was saved")
	}
	if ran(300 * time.Millisecond) {
		t.Error("checked over and over")
	}
}
