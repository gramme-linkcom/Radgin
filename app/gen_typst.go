package main

import (
	"context"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"

	"radgin/core"
	"radgin/editor"
	"radgin/theme"
)

// ---------------------------------------------------------------- Typst: live PDF preview
//
// For a .typ tab, the editor area splits: the source on the left and the
// PDF on the right. A moment after typing stops, the text on screen (saved or
// not) is handed to typst.exe, which writes a PDF and exits; the PDF viewer
// swaps to it, keeping its scroll and zoom. Nothing stays running between
// compiles. typst.exe is the one on PATH, or the copy downloaded with the
// user's consent (core/typst.go).

const typstDelay = 400 * time.Millisecond // after typing stops

// typstTab is a tab's preview.
type typstTab struct {
	on        bool
	exe       string
	view      *pdfView
	file      string // the PDF on screen
	id, seq   int
	seen      int    // the buffer version last noticed
	done      int    // what was last compiled (or is being compiled): the buffer version, or in a project the saves (typstSig); -1 none
	entry     string // the project's main.typ when the tab is a part of one (compiled in its place)
	changedAt time.Time
	cancel    context.CancelFunc
	state     string // the line under the preview
	bad       bool   // the last compile failed
}

var (
	typstTabSeq int
	typstSweep  sync.Once
)

func isTypstTab(t *genTab) bool {
	return t != nil && t.ed != nil && t.nb == nil && t.hex == nil && t.data == nil && t.pdf == nil &&
		t.diff == nil && t.big == nil && t.ed.Lang == editor.LangTypst
}

// typstPreviewDir holds the PDFs being shown. They are throwaway: each
// compile writes a new file, and the earlier one is deleted.
func typstPreviewDir() string {
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, "radgin", "typst-preview")
}

func (u *UI) toggleTypstPreview() {
	t := u.curTab()
	if !isTypstTab(t) {
		u.status("Typst のファイル (.typ) を開いてから使ってください", msgNormal)
		return
	}
	if t.typ != nil && t.typ.on {
		u.typstStop(t)
		return
	}
	u.typstStart(t)
}

func (u *UI) typstStart(t *genTab) {
	exe := core.TypstExe()
	if exe == "" {
		u.askTypstInstall(func() {
			if u.tabIndex(t) >= 0 {
				u.typstStart(t)
			}
		})
		return
	}
	typstSweep.Do(func() { go sweepTypstPreviews() })
	if t.typ == nil {
		typstTabSeq++
		t.typ = &typstTab{id: typstTabSeq}
	}
	ty := t.typ
	ty.on, ty.exe = true, exe
	ty.seen, ty.done = -1, -1
	ty.bad, ty.state = false, "コンパイルしています…"
}

// typstStop turns the preview off and lets go of its files.
func (u *UI) typstStop(t *genTab) {
	ty := t.typ
	if ty == nil {
		return
	}
	ty.on = false
	u.typstRelease(t)
	t.ed.SetToolDiagnostics("typst", "", nil)
}

// typstRelease ends the compile, closes the viewer and removes the PDF.
func (u *UI) typstRelease(t *genTab) {
	ty := t.typ
	if ty == nil {
		return
	}
	if ty.cancel != nil {
		ty.cancel()
		ty.cancel = nil
	}
	if ty.view != nil {
		ty.view.close()
		ty.view = nil
	}
	if ty.file != "" {
		removeSoon(ty.file)
		ty.file = ""
	}
}

// removeSoon deletes a preview PDF. The viewer lets go of its file a moment
// after it is closed, so the first try waits; a file that stays is swept
// away at the next start.
func removeSoon(path string) {
	go func() {
		for i := 0; i < 5; i++ {
			time.Sleep(time.Second)
			if os.Remove(path) == nil || os.IsNotExist(statErr(path)) {
				return
			}
		}
	}()
}

func statErr(path string) error { _, err := os.Stat(path); return err }

// sweepTypstPreviews removes what an earlier run left in the preview folder.
func sweepTypstPreviews() {
	dir := typstPreviewDir()
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > time.Minute && strings.HasSuffix(e.Name(), ".pdf") {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// syncTypst runs every frame: compile the current tab when its text has
// stopped changing.
func (u *UI) syncTypst(gtx layout.Context) {
	t := u.curTab()
	if !isTypstTab(t) || t.typ == nil || !t.typ.on {
		return
	}
	ty := t.typ
	// A part of a project is compiled through its main.typ, which reads the
	// parts from disk: only a save (of any Typst tab) changes the result.
	// A document on its own is compiled from the text on screen.
	v := t.ed.Buf.Version
	if ty.entry != "" {
		v = u.typstSig()
	}
	if v == ty.done {
		return
	}
	if ty.done >= 0 { // the first compile comes at once
		if v != ty.seen {
			ty.seen, ty.changedAt = v, gtx.Now
		}
		if due := ty.changedAt.Add(typstDelay); gtx.Now.Before(due) {
			gtx.Execute(op.InvalidateCmd{At: due})
			return
		}
	}
	ty.done = v
	if ty.cancel != nil {
		ty.cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	ty.cancel = cancel
	ty.seq++
	dir := typstPreviewDir()
	os.MkdirAll(dir, 0o755)
	out := filepath.Join(dir, fmt.Sprintf("p%d-%d-%d.pdf", os.Getpid(), ty.id, ty.seq))
	src, exe := []byte(t.ed.Text()), ty.exe
	path, ws := t.path, u.gen.root
	go func() {
		start := time.Now()
		root, entry := "", ""
		if path != "" {
			entry, root = core.TypstProject(path, ws)
		}
		r, err := core.TypstCompile(ctx, exe, root, entry, src, out, path)
		if ctx.Err() != nil { // typed again, or turned off
			os.Remove(out)
			return
		}
		u.post(func() { u.typstDone(t, ty, v, entry, out, r, err, time.Since(start)) })
	}()
}

// typstSig changes whenever any Typst tab is saved or loaded.
func (u *UI) typstSig() int {
	n := 0
	for _, t := range u.gen.tabs {
		if t.ed != nil && t.ed.Lang == editor.LangTypst {
			n += t.saved + 1
		}
	}
	return n
}

func (u *UI) typstDone(t *genTab, ty *typstTab, v int, entry, out string, r core.TypstResult, err error, took time.Duration) {
	if !ty.on || t.typ != ty {
		os.Remove(out)
		return
	}
	if entry != ty.entry { // the tab turned out to belong to a project (or no longer does)
		ty.entry = entry
		if entry != "" {
			ty.done = u.typstSig()
		} else {
			ty.done = t.ed.Buf.Version
		}
	}
	if err != nil {
		os.Remove(out)
		ty.bad, ty.state = true, "typst を実行できません: "+err.Error()
		if exe := core.TypstExe(); exe != ty.exe { // removed or moved: look again
			ty.exe = exe
			ty.done = -1
		}
		return
	}
	if entry != "" || t.ed.Buf.Version == v {
		t.ed.SetToolDiagnostics("typst", "typst", r.Diags)
	}
	var errs, warns int
	first := ""
	for _, d := range r.Diags {
		if d.Severity == "warning" {
			warns++
			continue
		}
		if errs++; first == "" {
			first = fmt.Sprintf("行 %d: %s", d.Line, d.Message)
		}
	}
	if !r.OK {
		os.Remove(out)
		if first == "" {
			first = r.Other
		} else if r.Other != "" {
			first += "（ほか " + r.Other + "）"
		}
		if first == "" {
			first = "コンパイルに失敗しました"
		}
		ty.bad, ty.state = true, "エラー  "+first
		if entry != "" {
			ty.state += "　メイン: " + filepath.Base(entry)
		}
		return
	}
	ty.bad = false
	ty.state = fmt.Sprintf("コンパイル済み（%.1f 秒）", took.Seconds())
	if warns > 0 {
		ty.state += fmt.Sprintf("　警告 %d 件", warns)
	}
	if entry != "" {
		ty.state += "　メイン: " + filepath.Base(entry) + "（保存すると反映）"
	}
	if ty.view == nil {
		ty.view = openPDFView(out, func() {
			if u.w != nil {
				u.w.Invalidate()
			}
		})
		ty.view.focus = false // the editor keeps the keyboard
	} else {
		ty.view.reload(out)
	}
	if old := ty.file; old != "" {
		removeSoon(old)
	}
	ty.file = out
}

// typstArea is the editor area with the preview beside it.
func (u *UI) typstArea(gtx layout.Context) layout.Dimensions {
	t := u.curTab()
	ty := t.typ
	size := gtx.Constraints.Max
	half := size.X / 2
	func() {
		gtx := gtx
		gtx.Constraints = layout.Exact(image.Pt(half, size.Y))
		u.editorArea(gtx)
	}()
	theme.Fill(gtx, image.Rect(half, 0, half+1, size.Y), theme.Line)
	r := image.Rect(half+1, 0, size.X, size.Y)
	defer op.Offset(r.Min).Push(gtx.Ops).Pop()
	gtx.Constraints = layout.Exact(r.Size())
	defer clip.Rect{Max: r.Size()}.Push(gtx.Ops).Pop()

	barH := gtx.Dp(26)
	paneH := max(r.Dy()-barH, 1)
	func() {
		gtx := gtx
		gtx.Constraints = layout.Exact(image.Pt(r.Dx(), paneH))
		if ty.view != nil {
			u.pdfPane(gtx, ty.view)
			return
		}
		theme.Fill(gtx, image.Rectangle{Max: image.Pt(r.Dx(), paneH)}, theme.Bg1)
		msg, c := ty.state, theme.Fg3
		if ty.bad {
			c = theme.WA
		}
		theme.At(gtx, gtx.Dp(20), gtx.Dp(20), func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 13, c, msg)
		})
	}()
	// the line under the preview
	bar := image.Rect(0, paneH, r.Dx(), r.Dy())
	theme.Fill(gtx, bar, theme.Bg2)
	theme.Fill(gtx, image.Rect(0, paneH, r.Dx(), paneH+1), theme.Line)
	c := theme.Fg3
	if ty.bad {
		c = theme.WA
	}
	theme.At(gtx, gtx.Dp(12), paneH+(barH-gtx.Dp(16))/2, func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, c, "Typst　"+ty.state)
	})
	return layout.Dimensions{Size: size}
}

// ---------------------------------------------------------------- getting typst

// askTypstInstall asks before anything is downloaded.
func (u *UI) askTypstInstall(after func()) {
	u.askConfirm("Typst が入っていません。Typst の公式の配布（GitHub の typst/typst、約 22 MB）をダウンロードして、Radgin 専用のフォルダーに入れますか？ 入れたものはコンパイルのときだけ動き、チェックサムを確かめてから入れます。",
		func() { u.installTypst(after) })
}

func (u *UI) installTypst(after func()) {
	if u.typInstalling {
		return
	}
	u.typInstalling = true
	u.status("Typst をダウンロードしています…", msgNormal)
	go func() {
		var last time.Time
		tag, err := core.TypstInstall(context.Background(), func(done, total int64) {
			if time.Since(last) < 300*time.Millisecond {
				return
			}
			last = time.Now()
			u.post(func() {
				u.status(fmt.Sprintf("Typst をダウンロードしています… %.1f / %.1f MB", float64(done)/1e6, float64(total)/1e6), msgNormal)
			})
		})
		u.post(func() {
			u.typInstalling = false
			if err != nil {
				u.status("Typst を入れられませんでした: "+err.Error(), msgBad)
				return
			}
			u.status("Typst "+tag+" を入れました", msgGood)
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
		u.status("Typst のファイル (.typ) を開いてから使ってください", msgNormal)
		return
	}
	if t.path == "" {
		u.status("先にファイルを保存してください（PDF は同じフォルダーに作ります）", msgNormal)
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
	u.status("PDF を書き出しています…", msgNormal)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		entry, root := core.TypstProject(path, ws)
		if entry != "" { // a part of a project: the PDF is the whole project's, named after the main file
			out = strings.TrimSuffix(entry, filepath.Ext(entry)) + ".pdf"
		}
		r, err := core.TypstCompile(ctx, exe, root, entry, src, out, path)
		u.post(func() {
			switch {
			case err != nil:
				u.status("typst を実行できません: "+err.Error(), msgBad)
			case !r.OK:
				if t.ed.Buf.Version == v {
					t.ed.SetToolDiagnostics("typst", "typst", r.Diags)
				}
				msg := r.Other
				if len(r.Diags) > 0 {
					msg = fmt.Sprintf("行 %d: %s", r.Diags[0].Line, r.Diags[0].Message)
				}
				u.status("PDF を書き出せません  "+msg, msgBad)
			default:
				if t.ed.Buf.Version == v {
					t.ed.SetToolDiagnostics("typst", "typst", r.Diags)
				}
				u.status("PDF を書き出しました: "+filepath.Base(out), msgGood)
				u.dropOpen([]string{out})
			}
		})
	}()
}
