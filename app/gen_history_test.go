package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gioui.org/layout"
)

// isolate points the cache folder at a temporary one.
func isolate(t *testing.T) {
	d := t.TempDir()
	t.Setenv("LocalAppData", d)
	t.Setenv("XDG_CACHE_HOME", d)
	t.Setenv("HOME", d)
	histPrune.Do(func() {}) // not the real pruning
}

func TestLocalHistory(t *testing.T) {
	isolate(t)
	f := filepath.Join(t.TempDir(), "a.txt")
	write := func(s string) {
		os.WriteFile(f, []byte(s), 0o644)
		historyKeep(f, 0)
		time.Sleep(2 * time.Millisecond)
	}
	write("one\n")
	write("one\n") // same: no new version
	write("two\n")
	vs := historyList(f)
	if len(vs) != 2 {
		t.Fatalf("versions %d", len(vs))
	}
	if b, _ := os.ReadFile(vs[0].file); string(b) != "two\n" {
		t.Errorf("newest is %q", b)
	}
	if b, _ := os.ReadFile(vs[1].file); string(b) != "one\n" {
		t.Errorf("oldest is %q", b)
	}
	// the cap
	for i := 0; i < maxHistVersions+10; i++ {
		write(strings.Repeat("x", i+1))
	}
	if n := len(historyList(f)); n != maxHistVersions {
		t.Errorf("%d versions kept, want %d", n, maxHistVersions)
	}
	// an auto save within the gap is not a version
	os.WriteFile(f, []byte("auto\n"), 0o644)
	historyKeep(f, time.Hour)
	if vs := historyList(f); len(vs) != maxHistVersions || strings.Contains(readFile(vs[0].file), "auto") {
		t.Error("an auto save made a version")
	}
	// binary and big files are left alone
	g := filepath.Join(t.TempDir(), "b.bin")
	os.WriteFile(g, []byte{0xff, 0xfe, 0x00, 0x80}, 0o644)
	historyKeep(g, 0)
	if len(historyList(g)) != 0 {
		t.Error("non-UTF-8 file kept")
	}
}

func readFile(p string) string { b, _ := os.ReadFile(p); return string(b) }

func TestHistoryRestore(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	f := filepath.Join(dir, "a.txt")
	os.WriteFile(f, []byte("old text\n"), 0o644)
	u := memUI()
	u.setRoot(dir)
	u.openPath(f)
	tab := u.curTab()
	u.saveTab(tab, false) // the first save keeps the old text and the new one
	tab.ed.ReplaceText("new text\n")
	u.saveTab(tab, false)
	vs := historyList(f)
	if len(vs) != 2 {
		t.Fatalf("versions %d", len(vs))
	}
	if readFile(vs[1].file) != "old text\n" || readFile(vs[0].file) != "new text\n" {
		t.Errorf("versions %q %q", readFile(vs[1].file), readFile(vs[0].file))
	}
	u.historyActions(tab, vs[1]) // opens the choice
	if len(u.pal.choices) != 2 {
		t.Fatalf("choices %d", len(u.pal.choices))
	}
	u.pal.choices[1].run(layout.Context{}) // 戻す
	if tab.ed.Text() != "old text\n" {
		t.Errorf("not restored: %q", tab.ed.Text())
	}
	tab.ed.Undo()
	if tab.ed.Text() != "new text\n" {
		t.Errorf("restore is not undoable: %q", tab.ed.Text())
	}
}

func TestUndoBatch(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.txt"), filepath.Join(dir, "b.txt")
	os.WriteFile(a, []byte("foo foo\n"), 0o644)
	os.WriteFile(b, []byte("foo bar\n"), 0o644)
	u := memUI()
	u.setRoot(dir)
	u.openPath(a) // a is open, b is not
	u.srch.caseOn.Value = true
	u.srch.repl.SetText("baz")
	files := map[string]bool{a: true, b: true}
	u.replaceInFiles(files, "foo", "baz")
	if readFile(b) != "baz bar\n" || u.curTab().ed.Text() != "baz baz\n" {
		t.Fatalf("replace: b=%q a=%q", readFile(b), u.curTab().ed.Text())
	}
	u.undoBatch()
	if readFile(b) != "foo bar\n" || u.curTab().ed.Text() != "foo foo\n" {
		t.Errorf("undo: b=%q a=%q", readFile(b), u.curTab().ed.Text())
	}
	if loadUndoOp() != nil {
		t.Error("the record stayed after undo")
	}
	// a file changed after the replace is not touched
	u.replaceInFiles(files, "foo", "baz")
	os.WriteFile(b, []byte("my own change\n"), 0o644)
	u.undoBatch()
	if readFile(b) != "my own change\n" {
		t.Errorf("a later change was overwritten: %q", readFile(b))
	}
}

func TestCleanupCmd(t *testing.T) {
	u := memUI()
	dir := t.TempDir()
	f := filepath.Join(dir, "a.txt")
	os.WriteFile(f, []byte("a  \nb\t\n\n\n"), 0o644)
	u.setRoot(dir)
	u.openPath(f)
	u.cleanupCmd()
	if got := u.curTab().ed.Text(); got != "a\nb\n" {
		t.Errorf("cleaned %q", got)
	}
}
