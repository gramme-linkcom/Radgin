package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"radgin/core"
)

// ---------------------------------------------------------------- Typst: fonts for Typst only
//
// A font added here is copied to Radgin's own folder (core.TypstFontDir) and
// handed to typst.exe with --font-path on each compile. It is not installed
// in Windows and Radgin does not load it. A "fonts" folder in the opened
// folder is used the same way, with no command at all.

const typstFontNote = "（Typst のコンパイルだけで使われ、PC には入れていません）"

// typstAddFontFile asks for a font file and adds it.
func (u *UI) typstAddFontFile() {
	u.pickOrType(false, tr("Typst で使うフォントのファイルを選ぶ"), tr("フォント (*.ttf, *.otf, *.ttc, *.otc)"), "*.ttf;*.otf;*.ttc;*.otc",
		tr("フォントのファイルのパス"), func(p string) {
			u.typstAddFonts(func() ([]string, error) { return core.TypstAddFonts([]string{p}) })
		})
}

// typstAddFontFolder asks for a folder and adds the fonts in it.
func (u *UI) typstAddFontFolder() {
	u.pickOrType(true, tr("フォントの入ったフォルダーを選ぶ"), "", "", tr("フォントのフォルダーのパス"), func(p string) {
		u.typstAddFonts(func() ([]string, error) { return core.TypstAddFontDir(p) })
	})
}

// typstAddFonts runs add (the copying, which may be large) off the UI thread,
// then reports and compiles the open previews again with the new fonts.
func (u *UI) typstAddFonts(add func() ([]string, error)) {
	u.status(tr("フォントを追加しています…"), msgNormal)
	go func() {
		added, err := add()
		u.post(func() {
			switch {
			case len(added) > 0 && err != nil:
				u.status(fmt.Sprintf(tr("フォントを %d 個追加しました。%s"), len(added), err.Error()), msgBad)
			case len(added) > 0:
				u.status(fmt.Sprintf(tr("フォントを %d 個追加しました%s"), len(added), typstFontNote), msgGood)
			case err != nil:
				u.status(err.Error(), msgBad)
			}
			if len(added) > 0 {
				u.typstRecompileAll()
			}
		})
	}()
}

// typstRecompileAll makes every open preview compile again (new fonts).
func (u *UI) typstRecompileAll() {
	for _, t := range u.gen.tabs {
		if t.typ != nil && t.typ.on {
			t.typ.done = -1
		}
	}
}

// typstOpenFontDir opens Radgin's own folder of Typst fonts.
func (u *UI) typstOpenFontDir() {
	dir := core.TypstFontDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		u.status(tr("フォルダーを作れません: ")+err.Error(), msgBad)
		return
	}
	openFolder(dir)
}

// typstListFonts opens a new tab that lists the font families Typst can use.
func (u *UI) typstListFonts() {
	exe := core.TypstExe()
	if exe == "" {
		u.askTypstInstall(u.typstListFonts)
		return
	}
	ws := u.gen.root
	u.status(tr("フォントの一覧を調べています…"), msgNormal)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		fonts := core.TypstFontPaths(ws)
		fam, err := core.TypstFonts(ctx, exe, fonts)
		u.post(func() {
			if err != nil {
				u.status(tr("フォントの一覧を調べられませんでした: ")+err.Error(), msgBad)
				return
			}
			var b strings.Builder
			fmt.Fprintf(&b, tr("Typst で使えるフォント（%d 種類）\n"), len(fam))
			b.WriteString(tr("使うときは  #set text(font: \"名前\")  と書く。\n\n追加したフォントの置き場所:\n"))
			b.WriteString("  " + core.TypstFontDir() + "\n")
			if ws != "" {
				b.WriteString("  " + ws + tr("\\fonts（開いているフォルダーの中の fonts フォルダーも、あれば使われる）\n"))
			}
			b.WriteString("\n")
			for _, f := range fam {
				b.WriteString(f + "\n")
			}
			t := u.newTab("")
			t.ed.SetText(b.String())
			u.addTab(t)
			u.status("", msgNormal)
		})
	}()
}
