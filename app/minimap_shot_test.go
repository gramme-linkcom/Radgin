package main

import (
	"image"
	"os"
	"testing"

	"gioui.org/layout"

	"radgin/core"
	"radgin/editor"
)

func TestShotMinimap(t *testing.T) {
	u := &UI{f: loadFonts("", ""), cfg: core.Settings{FontSize: 15}}
	src, _ := os.ReadFile("gen_search.go")
	e := editor.NewCodeEditor(u.f)
	e.SetText(string(src))
	e.Minimap = true
	e.GitMarks = map[int]byte{3: 'a', 4: 'a', 20: 'm'}
	shot(t, "minimap", image.Pt(900, 500), func(gtx layout.Context) { e.Layout(gtx) })
}
