package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gioui.org/layout"
)

func TestWorkspaceSymbols(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "pkg"), 0o755)
	os.MkdirAll(filepath.Join(dir, "node_modules", "x"), 0o755)
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n\nfunc Alpha() {}\n\ntype Beta struct{}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "pkg", "b.py"), []byte("class Gamma:\n    def delta(self):\n        pass\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "node_modules", "x", "c.go"), []byte("package c\n\nfunc Skipped() {}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("func NotCode() {}\n"), 0o644)
	u := memUI()
	u.setRoot(dir)
	u.openPalette("#")
	u.listWorkspaceSymbols() // the palette does this when it draws
	if !pump(u, func() bool { return u.pal.ws != nil }) {
		t.Fatal("symbols were not gathered")
	}
	var names []string
	for _, it := range u.workspaceSymbolItems() {
		names = append(names, it.label)
	}
	got := strings.Join(names, ",")
	for _, want := range []string{"Alpha", "Beta", "Gamma", "delta"} {
		if !strings.Contains(got, want) {
			t.Errorf("%s missing from %s", want, got)
		}
	}
	for _, bad := range []string{"Skipped", "NotCode"} {
		if strings.Contains(got, bad) {
			t.Errorf("%s should not be listed: %s", bad, got)
		}
	}
	// choosing one opens the file at its line
	for _, it := range u.workspaceSymbolItems() {
		if it.label == "Gamma" {
			it.run(layout.Context{})
		}
	}
	if t2 := u.curTab(); t2 == nil || filepath.Base(t2.path) != "b.py" {
		t.Fatalf("not at b.py: %+v", t2)
	}
	// the list is dropped when the palette closes
	u.pal.open = false
	u.releaseWorkspaceSymbols()
	if u.pal.ws != nil || u.pal.wsOf != "" {
		t.Error("the symbols stayed in memory")
	}
}

func TestTaskList(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n// TODO: later\nfunc f() {}\n// fixme lower\n// FIXME: now\n"), 0o644)
	u := memUI()
	u.setRoot(dir)
	u.openTaskList()
	if !pump(u, func() bool { return !u.srch.running && len(u.srch.hits) > 0 }) {
		t.Fatalf("no hits: %+v", u.srch.hits)
	}
	if len(u.srch.hits) != 2 { // case matters: "fixme" is not a note
		t.Errorf("hits %+v", u.srch.hits)
	}
}
