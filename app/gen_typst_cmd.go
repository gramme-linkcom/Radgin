package main

import (
	"context"
	"fmt"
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
func (u *UI) typstExport() {
	t := u.curTab()
	if !isTypstTab(t) {
		u.status(tr("Typst のファイル (.typ) を開いてから使ってください"), msgNormal)
		return
	}
	if t.path == "" {
		u.status(tr("先にファイルを保存してください（PDF は同じフォルダーに作ります）"), msgNormal)
		return
	}
	exe := core.TypstExe()
	if exe == "" {
		u.askTypstInstall(u.typstExport)
		return
	}
	path := t.path
	out := strings.TrimSuffix(path, filepath.Ext(path)) + ".pdf"
	src, v, ws := []byte(t.ed.Text()), t.ed.Buf.Version, u.gen.root
	u.status(tr("PDF を書き出しています…"), msgNormal)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		entry, root := core.TypstProject(path, ws)
		if entry != "" { // a part of a project: the PDF is the whole project's, named after the main file
			out = strings.TrimSuffix(entry, filepath.Ext(entry)) + ".pdf"
		}
		r, err := core.TypstCompile(ctx, core.TypstJob{Exe: exe, Root: root, Entry: entry, Src: src, Out: out, Self: path, Fonts: core.TypstFontPaths(ws)})
		u.post(func() {
			switch {
			case err != nil:
				u.status(tr("typst を実行できません: ")+err.Error(), msgBad)
			case !r.OK:
				if t.ed.Buf.Version == v {
					t.ed.SetToolDiagnostics("typst", "typst", r.Diags)
				}
				msg := r.Other
				if len(r.Diags) > 0 {
					msg = fmt.Sprintf(tr("行 %d: %s"), r.Diags[0].Line, r.Diags[0].Message)
				}
				u.status(tr("PDF を書き出せません  ")+msg, msgBad)
			default:
				if t.ed.Buf.Version == v {
					t.ed.SetToolDiagnostics("typst", "typst", r.Diags)
				}
				u.status(tr("PDF を書き出しました: ")+filepath.Base(out), msgGood)
				u.dropOpen([]string{out})
			}
		})
	}()
}
