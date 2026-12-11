package main

import (
	"image"
	"testing"

	"gioui.org/layout"
	"gioui.org/op"

	"radgin/editor"
	"radgin/theme"
)

const mdPreviewSample = "# Radgin\n\nAtCoder 向けの **軽い** エディター。~~重くない~~ `go build` で作れる。\n\n" +
	"## やること\n\n- [x] 分割エディター\n- [ ] Markdown プレビュー\n  - 入れ子の項目\n1. 番号付き\n2. [リンク](https://atcoder.jp)\n\n" +
	"![ロゴ](logo.png)\n\n```cpp\nint main() { return 0; }\n```\n\n> 引用文です。\n\n---\n\n| キー | 動作 |\n|:-|:-|\n| Ctrl+Shift+V | プレビュー |\n"

func TestMDPreviewToggle(t *testing.T) {
	u := &UI{f: loadFonts("", "")}
	u.toggleMDPreview() // no tab: refused
	if u.mdPrev.on {
		t.Fatal("on without a tab")
	}
	a := u.newTab("README.md")
	a.ed.Lang = editor.LangMarkdown
	u.gen.tabs = []*genTab{a}
	u.mode, u.gen.cur = modeGen, 0
	if !isMDTab(a) {
		t.Fatal("md tab")
	}
	u.toggleMDPreview()
	if !u.mdPrev.on {
		t.Fatal("toggle")
	}
	sp := u.mdSpans("a ~~b~~ ![x](y)", 14, false)
	if sp[len(sp)-1].Content != "[画像: x]" {
		t.Fatalf("%+v", sp)
	}
}

func TestShotMDPreview(t *testing.T) {
	u := &UI{f: loadFonts("", "")}
	shot(t, "mdpreview", image.Pt(700, 760), func(gtx layout.Context) {
		theme.Fill(gtx, image.Rectangle{Max: gtx.Constraints.Max}, theme.Bg1)
		defer op.Offset(image.Pt(28, 20)).Push(gtx.Ops).Pop()
		gtx.Constraints.Max.X -= 56
		gtx.Constraints.Min = image.Point{}
		u.renderMarkdown(gtx, mdPreviewSample)
	})
}
