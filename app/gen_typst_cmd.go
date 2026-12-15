package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"radgin/core"
)

// Typst commands that are not the live preview: getting typst, and the PDF
// export.

// ---------------------------------------------------------------- getting typst

// askTypstInstall asks before anything is downloaded.
func (u *UI) askTypstInstall(after func()) {
	u.askConfirm(tr("Typst が入っていません。Typst の公式の配布（GitHub の typst/typst、約 22 MB）をダウンロードして、Radgin 専用のフォルダーに入れますか？ 入れたものはコンパイルのときだけ動き、チェックサムを確かめてから入れます。"),
		func() { u.installTypst(after) })
}

func (u *UI) installTypst(after func()) {
	if u.typInstalling {
		return
	}
	u.typInstalling = true
	u.status(tr("Typst をダウンロードしています…"), msgNormal)
	go func() {
		var last time.Time
		tag, err := core.TypstInstall(context.Background(), func(done, total int64) {
			if time.Since(last) < 300*time.Millisecond {
				return
			}
			last = time.Now()
			u.post(func() {
				u.status(fmt.Sprintf(tr("Typst をダウンロードしています… %.1f / %.1f MB"), float64(done)/1e6, float64(total)/1e6), msgNormal)
			})
		})
		u.post(func() {
			u.typInstalling = false
			if err != nil {
				u.status(tr("Typst を入れられませんでした: ")+err.Error(), msgBad)
				return
			}
			u.status(trf("Typst %s を入れました", tag), msgGood)
			if after != nil {
				after()
			}
		})
	}()
}

// ---------------------------------------------------------------- PDF export

// typstExport writes the document's PDF next to it and opens it.
func (u *UI) typstExport() { u.typstExportAs(u.curTab(), "pdf") }

// typstExportAs writes the document t as a PDF, PNG pictures (one a page, in
// a folder "<name>-png") or HTML, next to it, and shows the result: the PDF in
// a tab, the pictures' folder in Explorer, the HTML in the browser.
func (u *UI) typstExportAs(t *genTab, format string) {
	if !isTypstTab(t) {
		u.status(tr("Typst のファイル (.typ) を開いてから使ってください"), msgNormal)
		return
	}
	if t.path == "" {
		u.status(tr("先にファイルを保存してください（書き出したファイルは同じフォルダーに作ります）"), msgNormal)
		return
	}
	exe := core.TypstExe()
	if exe == "" {
		u.askTypstInstall(func() { u.typstExportAs(t, format) })
		return
	}
	kind := strings.ToUpper(format)
	path := t.path
	src, v, ws := []byte(t.ed.Text()), t.ed.Buf.Version, u.gen.root
	u.status(fmt.Sprintf(tr("%s を書き出しています…"), kind), msgNormal)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		entry, root := core.TypstProject(path, ws)
		base := strings.TrimSuffix(path, filepath.Ext(path))
		if entry != "" { // a part of a project: the whole project is written, named after the main file
			base = strings.TrimSuffix(entry, filepath.Ext(entry))
		}
		out, shown := base+"."+format, ""
		if format == "png" {
			dir := base + "-png"
			os.MkdirAll(dir, 0o755)
			// the pages of an earlier export go, so a shorter document leaves no old pages
			old, _ := filepath.Glob(filepath.Join(dir, filepath.Base(base)+"-*.png"))
			for _, f := range old {
				os.Remove(f)
			}
			out, shown = filepath.Join(dir, filepath.Base(base)+"-{p}.png"), dir
		}
		r, err := core.TypstCompile(ctx, core.TypstJob{Exe: exe, Root: root, Entry: entry, Src: src, Out: out, Self: path,
			Fonts: core.TypstFontPaths(ws), Format: format, PPI: 144})
		u.post(func() {
			if err == nil && t.ed.Buf.Version == v {
				t.ed.SetToolDiagnostics("typst", "typst", r.Diags)
			}
			switch {
			case err != nil:
				u.status(tr("typst を実行できません: ")+err.Error(), msgBad)
			case !r.OK:
				msg := r.Other
				if len(r.Diags) > 0 {
					msg = fmt.Sprintf(tr("行 %d: %s"), r.Diags[0].Line, r.Diags[0].Message)
				}
				u.status(fmt.Sprintf(tr("%s を書き出せません  "), kind)+msg, msgBad)
			case format == "png":
				u.status(fmt.Sprintf(tr("PNG を書き出しました: %s（1 ページ 1 枚）"), filepath.Base(shown)), msgGood)
				showFolder(shown)
			case format == "html":
				u.status(fmt.Sprintf(tr("HTML を書き出しました: %s（Typst の HTML 出力は試験中で、PDF と同じ見た目にはなりません）"), filepath.Base(out)), msgGood)
				showURL(out)
			default:
				u.status(fmt.Sprintf(tr("%s を書き出しました: "), kind)+filepath.Base(out), msgGood)
				u.dropOpen([]string{out})
			}
		})
	}()
}

// showFolder and showURL show an export's result outside Radgin (tests
// swap them, so no window opens).
var showFolder, showURL = openFolder, openURL
