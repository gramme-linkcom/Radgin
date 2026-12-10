package main

import (
	"testing"

	"radgin/core"
)

func TestShotSplit(t *testing.T) {
	u := &UI{f: loadFonts("", ""), cfg: core.Settings{FontSize: 15}}
	a := u.newTab("a.go")
	a.ed.SetText("package main\n\nfunc a() {}\n")
	b := u.newTab("b.py")
	b.ed.SetText("def b():\n    return 1\n")
	u.gen.tabs = []*genTab{a, b}
	u.gen.cur = 1
	u.toggleSplit()
	if !u.splitEd.on || u.splitEd.other != a {
		t.Fatal("split")
	}
	u.toggleSplit()
	if u.splitEd.on {
		t.Fatal("unsplit")
	}
}
