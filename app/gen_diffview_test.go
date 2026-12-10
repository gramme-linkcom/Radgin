package main

import (
	"image"
	"testing"

	"gioui.org/layout"

	"radgin/core"
)

func TestShotDiff(t *testing.T) {
	a := "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"hi\")\n\tx := 1\n}\n"
	b := "package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n)\n\nfunc main() {\n\tfmt.Println(\"hello\")\n}\n"
	d := newDiffTab(a, b, "old.go", "new.go")
	if d.adds == 0 || d.dels == 0 {
		t.Fatal(d.adds, d.dels)
	}
	u := &UI{f: loadFonts("", ""), cfg: core.Settings{FontSize: 15}}
	shot(t, "diff", image.Pt(900, 340), func(gtx layout.Context) { u.diffTabView(gtx, &genTab{diff: d}) })
}
