package main

import (
	"image"
	"testing"

	"gioui.org/layout"

	"radgin/core"
)

func TestShotPalette(t *testing.T) {
	u := &UI{f: loadFonts("", ""), cfg: core.Settings{FontSize: 15}}
	u.openPalette(">保存")
	shot(t, "palette", image.Pt(800, 360), func(gtx layout.Context) { u.paletteView(gtx) })
}
