package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func wsDirs(t *testing.T) (a, b, c string) {
	root := t.TempDir()
	for _, f := range []string{"a/x.go", "a/sub/y.go", "b/z.go", "c/w.go"} {
		os.MkdirAll(filepath.Join(root, filepath.Dir(f)), 0o755)
		os.WriteFile(filepath.Join(root, f), []byte("package p\nfunc Needle() {}\n"), 0o644)
	}
	return filepath.Join(root, "a"), filepath.Join(root, "b"), filepath.Join(root, "c")
}

func rowNames(u *UI) []string {
	var out []string
	for _, r := range u.treeRows() {
		out = append(out, strings.Repeat(" ", r.depth)+r.name)
	}
	return out
}

func TestWorkspaceTree(t *testing.T) {
	a, b, c := wsDirs(t)
	u := memUI()
	u.setRoot(a)
	if got := rowNames(u); !reflect.DeepEqual(got, []string{"sub", "x.go"}) {
		t.Fatalf("one folder: %v", got)
	}
	u.addRoot(b)
	got := rowNames(u)
	want := []string{"a", " sub", " x.go", "b", " z.go"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("two folders: %v", got)
	}
	if !u.multiRoot() || !reflect.DeepEqual(u.roots(), []string{a, b}) {
		t.Errorf("roots %v", u.roots())
	}
	// the same folder, or one inside or around another, is refused
	u.addRoot(b)
	u.addRoot(filepath.Join(a, "sub"))
	if len(u.roots()) != 2 {
		t.Errorf("added what is already there: %v", u.roots())
	}
	u.addRoot(c)
	// folding a folder row hides its files
	u.treeActivate(u.treeRows()[0])
	if got := rowNames(u); !reflect.DeepEqual(got, []string{"a", "b", " z.go", "c", " w.go"}) {
		t.Errorf("a closed: %v", got)
	}
	// taking the main folder away promotes the next one
	u.removeRoot(a)
	if u.gen.root != b || !reflect.DeepEqual(u.gen.extra, []string{c}) {
		t.Errorf("after removing the main folder: %q %v", u.gen.root, u.gen.extra)
	}
	u.removeRoot(c)
	if u.multiRoot() || !reflect.DeepEqual(rowNames(u), []string{"z.go"}) {
		t.Errorf("back to one folder: %v", rowNames(u))
	}
	u.removeRoot(b) // the last one stays
	if u.gen.root != b {
		t.Error("removed the last folder")
	}
	// opening a folder replaces the workspace
	u.addRoot(c)
	u.setRoot(a)
	if u.multiRoot() {
		t.Error("setRoot kept the other folders")
	}
}

func TestWorkspaceSearch(t *testing.T) {
	a, b, c := wsDirs(t)
	u := memUI()
	u.setRoot(a)
	u.addRoot(b)
	u.srch.wordOn.Value = true
	u.startSearch("Needle", true)
	if !pump(u, func() bool { return !u.srch.running && len(u.srch.hits) > 0 }) {
		t.Fatalf("hits %d, running %v", len(u.srch.hits), u.srch.running)
	}
	var names []string
	for _, h := range u.srch.hits {
		names = append(names, filepath.ToSlash(u.hitName(h)))
	}
	if len(names) != 3 {
		t.Fatalf("hits %v", names)
	}
	joined := strings.Join(names, ",")
	for _, w := range []string{"a/x.go", "a/sub/y.go", "b/z.go"} {
		if !strings.Contains(joined, w) {
			t.Errorf("no %s in %v", w, names)
		}
	}
	for _, h := range u.srch.hits {
		if _, err := os.Stat(filepath.Join(h.root, h.rel)); err != nil {
			t.Errorf("hit path does not exist: %v", err)
		}
	}
	// the search starts again when the folders change
	u.addRoot(c)
	if u.srch.root == u.rootsKey() {
		t.Error("the panel would not notice that a folder was added")
	}
}

func TestWorkspaceFile(t *testing.T) {
	a, b, _ := wsDirs(t)
	base := filepath.Dir(a)
	js := workspaceJSON([]string{a, b}, a)
	if !strings.Contains(js, `"path": "."`) || !strings.Contains(js, `"path": "../b"`) {
		t.Fatalf("json:\n%s", js)
	}
	got, err := parseWorkspace([]byte(`{ // comment
	  "folders": [ { "path": "a" }, { "path": "b", "name": "B" }, { "path": "nope" }, ], "settings": {} }`), base)
	if err != nil || !reflect.DeepEqual(got, []string{a, b}) {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := parseWorkspace([]byte("{ bad"), base); err == nil {
		t.Error("broken file accepted")
	}

	// save and open it again
	u := memUI()
	u.setRoot(a)
	u.addRoot(b)
	u.saveWorkspace()
	u.pal.askFn("team") // the answer typed into the palette
	p := filepath.Join(a, "team"+workspaceExt)
	if !pump(u, func() bool { _, err := os.Stat(p); return err == nil }) {
		t.Fatalf("not saved at %s", p)
	}
	u2 := memUI()
	u2.openPath(p)
	if !reflect.DeepEqual(u2.roots(), []string{a, b}) {
		t.Errorf("opened workspace: %v", u2.roots())
	}
}
