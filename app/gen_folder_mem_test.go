package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"radgin/core"
)

func memUI() *UI {
	u := &UI{f: loadFonts("", ""), cfg: core.Settings{FontSize: 15}, S: &State{}}
	u.mode = modeGen
	return u
}

func names(u *UI) string {
	var s []string
	for _, t := range u.gen.tabs {
		s = append(s, filepath.Base(t.path))
	}
	return strings.Join(s, ",")
}

func TestFolderTabsComeBack(t *testing.T) {
	root := t.TempDir()
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	for _, f := range []string{"a/x.go", "a/y.py", "a/z.txt", "b/w.go"} {
		os.MkdirAll(filepath.Join(root, filepath.Dir(f)), 0o755)
		os.WriteFile(filepath.Join(root, f), []byte("x := 1\n"), 0o644)
	}
	u := memUI()

	u.setRoot(a)
	u.openPath(filepath.Join(a, "x.go"))
	u.openPath(filepath.Join(a, "y.py"))
	u.openPath(filepath.Join(a, "z.txt"))
	u.selectTab(1) // y.py is the one shown

	u.setRoot(b)
	if names(u) != "" {
		t.Fatalf("tabs of the old folder stayed: %s", names(u))
	}
	u.openPath(filepath.Join(b, "w.go"))

	u.setRoot(a)
	if got := names(u); got != "x.go,y.py,z.txt" {
		t.Fatalf("tabs of a: %s", got)
	}
	if got := filepath.Base(u.curTab().path); got != "y.py" {
		t.Errorf("shown tab: %s", got)
	}

	u.setRoot(b)
	if got := names(u); got != "w.go" {
		t.Errorf("tabs of b: %s", got)
	}

	// a folder never worked in opens with no tabs; an unsaved tab stays
	c := filepath.Join(root, "c")
	os.Mkdir(c, 0o755)
	u.curTab().ed.SetText("changed\n") // w.go has unsaved text now
	u.setRoot(c)
	if got := names(u); got != "w.go" {
		t.Errorf("unsaved tab was closed: %q", got)
	}
	if !strings.Contains(u.msg, "保存していない") {
		t.Errorf("no word about the kept tab: %q", u.msg)
	}

	// the same folder again changes nothing
	n := len(u.gen.tabs)
	u.setRoot(c)
	if len(u.gen.tabs) != n {
		t.Error("the same folder closed tabs")
	}
}

func TestFolderMemKeepsFew(t *testing.T) {
	u := memUI()
	root := t.TempDir()
	u.gen.root = root
	for i := 0; i < maxFolderMem+5; i++ {
		u.gen.root = filepath.Join(root, "d", strings.Repeat("x", i+1))
		u.rememberFolder()
		u.S.Folders[folderKey(u.gen.root)].At = int64(i) // later is newer
	}
	if len(u.S.Folders) > maxFolderMem {
		t.Errorf("%d folders kept", len(u.S.Folders))
	}
}
