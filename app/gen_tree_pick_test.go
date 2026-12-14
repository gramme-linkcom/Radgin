package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gioui.org/io/key"
)

// In a workspace, the name box for a new entry in the first folder goes
// under that folder's row, not above everything.
func TestNewEntryBoxInWorkspace(t *testing.T) {
	a, b, _ := wsDirs(t)
	u := memUI()
	u.setRoot(a)
	u.addRoot(b)
	u.askNewEntry(a, true)
	var got []string
	for _, r := range u.inlineRows(u.treeRows()) {
		name := r.name
		if r.path == inlinePath {
			name = "<new>"
		}
		got = append(got, strings.Repeat(" ", r.depth)+name)
	}
	want := []string{"a", " <new>", " sub", " x.go", "b", " z.go"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("rows %v, want %v", got, want)
	}
}

// Ctrl+click adds and takes away rows, Shift+click takes a range; an action
// on a chosen row works on all of them.
func TestTreeMultiSelect(t *testing.T) {
	a, _, _ := wsDirs(t)
	u := memUI()
	u.setRoot(a)
	u.gen.expanded[filepath.Join(a, "sub")] = true
	u.gen.children = map[string][]fnode{}
	rows := u.treeRows() // sub, sub/y.go, x.go
	u.gen.shownRows = rows
	names := func(ns []fnode) (out []string) {
		for _, n := range ns {
			out = append(out, n.name)
		}
		return
	}
	u.gen.sel = rows[0].path
	if !u.treePick(rows[2], key.ModShortcut) {
		t.Fatal("Ctrl+click not taken")
	}
	if got := names(u.chosen(rows[2])); !reflect.DeepEqual(got, []string{"sub", "x.go"}) {
		t.Fatalf("after Ctrl+click: %v", got)
	}
	u.treePick(rows[0], key.ModShortcut) // take sub away again
	if got := names(u.chosen(rows[2])); !reflect.DeepEqual(got, []string{"x.go"}) {
		t.Fatalf("after second Ctrl+click: %v", got)
	}
	u.gen.sel, u.gen.selSet = rows[0].path, nil
	u.treePick(rows[2], key.ModShift)
	if got := names(u.chosen(rows[1])); !reflect.DeepEqual(got, []string{"sub", "y.go", "x.go"}) {
		t.Fatalf("Shift+click range: %v", got)
	}
	// a row outside the chosen ones is acted on alone
	u.gen.selSet = map[string]bool{rows[0].path: true, rows[1].path: true}
	if got := names(u.chosen(rows[2])); !reflect.DeepEqual(got, []string{"x.go"}) {
		t.Fatalf("unchosen row: %v", got)
	}
	if u.treePick(rows[2], 0) {
		t.Fatal("a plain click was taken as a pick")
	}
}

// Deleting files that are open in tabs closes those tabs and moves all the
// chosen files away.
func TestDeleteOpenFiles(t *testing.T) {
	a, _, _ := wsDirs(t)
	var trashed []string
	old := moveToTrash
	moveToTrash = func(p string) error { trashed = append(trashed, p); return os.RemoveAll(p) }
	defer func() { moveToTrash = old }()
	u := memUI()
	u.setRoot(a)
	x := filepath.Join(a, "x.go")
	u.openPath(x)
	if u.tabIndex(u.curTab()) < 0 || u.curTab().path != x {
		t.Fatal("not opened")
	}
	u.curTab().ed.SetText("// edited\n")
	u.curTab().saved = -1 // unsaved
	rows := u.treeRows()
	u.gen.shownRows = rows
	u.gen.selSet = map[string]bool{rows[0].path: true, rows[1].path: true} // sub and x.go
	u.askDelete(rows[1])
	if u.confirm == nil || !strings.Contains(u.confirm.msg, "2") {
		t.Fatalf("confirm: %+v", u.confirm)
	}
	u.confirm.yes()
	if len(trashed) != 2 {
		t.Fatalf("trashed %v", trashed)
	}
	if _, err := os.Stat(x); !os.IsNotExist(err) {
		t.Fatal("x.go still there")
	}
	for _, tb := range u.gen.tabs {
		if tb.path == x {
			t.Fatal("the tab of the deleted file is still open")
		}
	}
}
