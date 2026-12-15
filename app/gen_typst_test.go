package main

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"radgin/core"
	"radgin/editor"
)

// typstForTest makes a typst available (RADGIN_TYPST names one; or the one
// on PATH is used) or skips the test.
func typstForTest(t *testing.T) {
	t.Helper()
	if exe := os.Getenv("RADGIN_TYPST"); exe != "" {
		b, err := os.ReadFile(exe)
		if err != nil {
			t.Skip("RADGIN_TYPST is unreadable")
		}
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "typst.exe"), b, 0o755)
		t.Setenv("RADGIN_TYPST_DIR", dir)
	}
	if core.TypstExe() == "" {
		t.Skip("typst is not installed")
	}
}

func typstFrame(u *UI) {
	var ops op.Ops
	gtx := layout.Context{Ops: &ops, Now: time.Now(), Constraints: layout.Exact(image.Pt(800, 600))}
	u.syncTypst(gtx)
}

func TestTypstLivePreview(t *testing.T) {
	typstForTest(t)
	root := t.TempDir()
	p := filepath.Join(root, "doc.typ")
	os.WriteFile(filepath.Join(root, "inc.typ"), []byte("included\n"), 0o644)
	os.WriteFile(p, []byte("= こんにちは\n#include \"inc.typ\"\n"), 0o644)
	u := memUI()
	u.setRoot(root)
	u.openPath(p)
	tab := u.curTab()
	if !isTypstTab(tab) {
		t.Fatalf("not a typst tab: lang %v", tab.ed.Lang == editor.LangTypst)
	}
	u.toggleTypstPreview()
	ty := tab.typ
	if ty == nil || !ty.on {
		t.Fatal("the preview did not start")
	}
	ok := func() bool {
		typstFrame(u)
		return ty.view != nil && ty.view.ready() && strings.HasPrefix(ty.state, "コンパイル済み")
	}
	if !pump(u, ok) {
		t.Fatalf("no first PDF: %q", ty.state)
	}
	if !pump(u, func() bool { return ty.view.pageCount() == 1 }) {
		t.Fatalf("pages = %d, err %q", ty.view.pageCount(), ty.view.err)
	}
	first := ty.file
	if _, err := os.Stat(first); err != nil {
		t.Fatalf("the PDF is gone: %v", err)
	}

	// a mistake: the earlier PDF stays, the error is shown
	tab.ed.SetText("abc #foo\n")
	if !pump(u, func() bool { typstFrame(u); return strings.HasPrefix(ty.state, "エラー") }) {
		t.Fatalf("no error shown: %q", ty.state)
	}
	if !strings.Contains(ty.state, "unknown variable") || !strings.Contains(ty.state, "行 1") {
		t.Errorf("state = %q", ty.state)
	}
	if ty.view == nil || ty.file != first {
		t.Error("the earlier PDF should stay on screen")
	}

	// fixed: a new PDF replaces it in the same viewer
	view := ty.view
	tab.ed.SetText("= 直した\n\n二ページ目\n#pagebreak()\n三\n")
	if !pump(u, func() bool {
		typstFrame(u)
		return strings.HasPrefix(ty.state, "コンパイル済み") && ty.file != first
	}) {
		t.Fatalf("not recompiled: %q", ty.state)
	}
	if ty.view != view {
		t.Error("the viewer should be kept, not replaced")
	}
	if !pump(u, func() bool { return ty.view.pageCount() == 2 }) {
		t.Fatalf("the new PDF was not loaded: %d pages", ty.view.pageCount())
	}

	u.toggleTypstPreview() // off
	if ty.on || ty.view != nil || ty.file != "" {
		t.Errorf("not released: on=%v view=%v file=%q", ty.on, ty.view != nil, ty.file)
	}
}

func TestTypstExport(t *testing.T) {
	typstForTest(t)
	root := t.TempDir()
	p := filepath.Join(root, "memo.typ")
	os.WriteFile(p, []byte("= memo\n"), 0o644)
	u := memUI()
	u.setRoot(root)
	u.openPath(p)
	u.typstExport()
	out := filepath.Join(root, "memo.pdf")
	if !pump(u, func() bool { return strings.Contains(u.msg, "書き出しました") }) {
		t.Fatalf("message = %q", u.msg)
	}
	if b, _ := os.ReadFile(out); !strings.HasPrefix(string(b), "%PDF") {
		t.Error("no PDF written")
	}
	for _, tb := range u.gen.tabs {
		if tb.pdf != nil {
			tb.pdf.close()
		}
	}
}

func TestTypstPreviewRefusals(t *testing.T) {
	u := memUI()
	u.toggleTypstPreview() // no tab
	if !strings.Contains(u.msg, ".typ") {
		t.Errorf("message = %q", u.msg)
	}
	a := u.newTab("a.go")
	u.gen.tabs, u.gen.cur = []*genTab{a}, 0
	u.toggleTypstPreview()
	if a.typ != nil {
		t.Error("a Go tab got a Typst preview")
	}
	u.typstExport()
	if !strings.Contains(u.msg, ".typ") {
		t.Errorf("export message = %q", u.msg)
	}
}

const typstSample = `#set page(width: 12cm, height: 9cm, margin: 1cm)
#set text(size: 11pt)
= 二分探索のメモ

$ f(m) = cases(
  "true" & "if" a_m >= x,
  "false" & "otherwise"
) $

#table(
  columns: 3,
  [区間], [中央], [判定],
  [0..8], [4], [右へ],
  [4..8], [6], [左へ],
)

計算量は $O(log N)$。#lorem(12)
`

// TestShotTypstPreview draws the editor with the preview beside it:
// RADGIN_SHOT=dir go test ./app -run ShotTypst
func TestShotTypstPreview(t *testing.T) {
	if os.Getenv("RADGIN_SHOT") == "" {
		t.Skip("RADGIN_SHOT is not set")
	}
	typstForTest(t)
	root := t.TempDir()
	p := filepath.Join(root, "memo.typ")
	os.WriteFile(p, []byte(typstSample), 0o644)
	u := memUI()
	u.setRoot(root)
	u.openPath(p)
	tab := u.curTab()
	u.toggleTypstPreview()
	ty := tab.typ
	defer u.typstRelease(tab)
	if !pump(u, func() bool {
		typstFrame(u)
		return ty.view != nil && ty.view.ready() && strings.HasPrefix(ty.state, "コンパイル済み")
	}) {
		t.Fatalf("state %q", ty.state)
	}
	size := image.Pt(1500, 800)
	frame := func(gtx layout.Context) { u.typstArea(gtx) }
	for i := 0; i < 5; i++ { // the pages are drawn on another thread
		var ops op.Ops
		frame(layout.Context{Ops: &ops, Now: time.Now(), Metric: unit.Metric{PxPerDp: 1.5, PxPerSp: 1.5}, Constraints: layout.Exact(size)})
		time.Sleep(150 * time.Millisecond)
	}
	shot(t, "typst_preview", size, frame)

	tab.ed.SetText(typstSample + "\n#nope(1)\n")
	if !pump(u, func() bool { typstFrame(u); return strings.HasPrefix(ty.state, "エラー") }) {
		t.Fatalf("state %q", ty.state)
	}
	shot(t, "typst_error", size, frame)
}

// TestTypstPartOfProject: a file that main.typ includes is previewed through
// main.typ (so "/assets/…" means what it means in the project), and the
// preview follows saves rather than every keystroke.
func TestTypstPartOfProject(t *testing.T) {
	typstForTest(t)
	root := t.TempDir()
	w := func(rel, body string) string {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
		return p
	}
	w("src/assets/note.txt", "from assets") // the opened folder is the root of "/…" paths
	w("src/main.typ", "= Report\n#include \"style/part.typ\"\n")
	part := w("src/style/part.typ", "#read(\"/src/assets/note.txt\")\n")

	u := memUI()
	u.setRoot(root)
	u.openPath(part)
	tab := u.curTab()
	u.toggleTypstPreview()
	ty := tab.typ
	if !pump(u, func() bool { typstFrame(u); return strings.HasPrefix(ty.state, "コンパイル済み") }) {
		t.Fatalf("not compiled (the old behaviour fails on /assets): %q", ty.state)
	}
	if !strings.Contains(ty.state, "メイン: main.typ") || ty.entry == "" {
		t.Errorf("state = %q, entry = %q", ty.state, ty.entry)
	}
	first := ty.file

	// typing without saving does not compile again…
	tab.ed.SetText("changed but not saved\n")
	for i := 0; i < 8; i++ {
		typstFrame(u)
		time.Sleep(100 * time.Millisecond)
	}
	if ty.file != first {
		t.Error("compiled again before a save")
	}
	// …saving does, and the error is marked in this file
	tab.ed.SetText("ok\n\n#nope(1)\n")
	u.saveTab(tab, true)
	if !pump(u, func() bool { typstFrame(u); return strings.HasPrefix(ty.state, "エラー") }) {
		t.Fatalf("no error after the save: %q", ty.state)
	}
	if !strings.Contains(ty.state, "行 3") {
		t.Errorf("state = %q", ty.state)
	}
	u.typstRelease(tab)
}

// TestTypstFontsOnlyForTypst: a font added from the editor is used by the
// preview (which compiles again by itself) and is not installed anywhere else.
func TestTypstFontsOnlyForTypst(t *testing.T) {
	typstForTest(t)
	font := filepath.Join("assets", "seti.ttf") // a font no PC has installed
	root := t.TempDir()
	p := filepath.Join(root, "doc.typ")
	os.WriteFile(p, []byte("#set text(font: \"seti\")\nabc\n"), 0o644)

	u := memUI()
	u.setRoot(root)
	u.openPath(p)
	tab := u.curTab()
	u.toggleTypstPreview()
	ty := tab.typ
	warned := func() bool { typstFrame(u); return strings.Contains(ty.state, "警告 1 件") }
	if !pump(u, warned) {
		t.Skipf("no warning for the missing font (the PC has it?): %q", ty.state)
	}

	u.typstAddFonts(func() ([]string, error) { return core.TypstAddFonts([]string{font}) })
	clean := func() bool {
		typstFrame(u)
		return strings.HasPrefix(ty.state, "コンパイル済み") && !strings.Contains(ty.state, "警告")
	}
	if !pump(u, clean) {
		t.Fatalf("the preview did not use the added font: %q (status %q)", ty.state, u.msg)
	}
	if !strings.Contains(u.msg, "フォントを 1 個追加しました") || !strings.Contains(u.msg, "PC には入れていません") {
		t.Errorf("status = %q", u.msg)
	}
	if _, err := os.Stat(filepath.Join(core.TypstFontDir(), "seti.ttf")); err != nil {
		t.Error("the font is not in Radgin's folder:", err)
	}
	// a "fonts" folder next to the document works with no command
	os.RemoveAll(core.TypstFontDir())
	tab.typ.done = -1
	if !pump(u, warned) {
		t.Fatalf("without the font the warning should be back: %q", ty.state)
	}
	os.MkdirAll(filepath.Join(root, "fonts"), 0o755)
	b, _ := os.ReadFile(font)
	os.WriteFile(filepath.Join(root, "fonts", "seti.ttf"), b, 0o644)
	ty.done = -1
	if !pump(u, clean) {
		t.Fatalf("the fonts folder of the opened folder was not used: %q", ty.state)
	}
	u.typstRelease(tab)
}

// TestTypstFontList: the list command opens a tab that names the fonts typst
// can use, including the added one, and where to put more.
func TestTypstFontList(t *testing.T) {
	typstForTest(t)
	if _, err := core.TypstAddFonts([]string{filepath.Join("assets", "seti.ttf")}); err != nil {
		t.Fatal(err)
	}
	u := memUI()
	u.setRoot(t.TempDir())
	before := len(u.gen.tabs)
	u.typstListFonts()
	var text string
	ok := pump(u, func() bool {
		if c := u.curTab(); c != nil && len(u.gen.tabs) >= before && strings.HasPrefix(c.ed.Text(), "Typst で使えるフォント") {
			text = c.ed.Text()
			return true
		}
		return false
	})
	if !ok {
		t.Fatal("no list tab; status:", u.msg)
	}
	for _, want := range []string{"seti\n", core.TypstFontDir(), "#set text(font:"} {
		if !strings.Contains(text, want) {
			t.Errorf("the list lacks %q", want)
		}
	}
}

// PNG pictures (one a page, in "<name>-png", old pages gone) and HTML.
func TestTypstExportPNGAndHTML(t *testing.T) {
	typstForTest(t)
	var shown []string
	sf, su := showFolder, showURL
	showFolder = func(p string) { shown = append(shown, p) }
	showURL = func(p string) { shown = append(shown, p) }
	defer func() { showFolder, showURL = sf, su }()
	root := t.TempDir()
	p := filepath.Join(root, "memo.typ")
	os.WriteFile(p, []byte("= memo\n#pagebreak()\n二ページ目\n"), 0o644)
	dir := filepath.Join(root, "memo-png")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "memo-3.png"), []byte("old"), 0o644) // from a longer version
	u := memUI()
	u.setRoot(root)
	u.openPath(p)
	u.typstExportAs(u.curTab(), "png")
	if !pump(u, func() bool { return strings.Contains(u.msg, "PNG を書き出しました") }) {
		t.Fatalf("png: message = %q", u.msg)
	}
	got, _ := filepath.Glob(filepath.Join(dir, "*.png"))
	if len(got) != 2 {
		t.Fatalf("pictures %v", got)
	}
	if b, _ := os.ReadFile(got[0]); !strings.HasPrefix(string(b), "\x89PNG") {
		t.Error("not a PNG")
	}
	u.typstExportAs(u.curTab(), "html")
	if !pump(u, func() bool { return strings.Contains(u.msg, "HTML を書き出しました") }) {
		t.Fatalf("html: message = %q", u.msg)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "memo.html")); !strings.Contains(string(b), "<html") {
		t.Error("no HTML written")
	}
	if len(shown) != 2 || shown[0] != dir || !strings.HasSuffix(shown[1], "memo.html") {
		t.Errorf("shown %v", shown)
	}
}
