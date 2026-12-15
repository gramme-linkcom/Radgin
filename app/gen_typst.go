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

	"gioui.org/io/pointer"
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
	pinned    bool // keeps showing beside other files (see typstTarget)
	exe       string
	view      *pdfView
	file      string // the PDF on screen
	id, seq   int
	seen      int    // the buffer version last noticed
	done      int    // what was last compiled (or is being compiled): the buffer version, or in a project the saves (typstSig); -1 none
	entry     string // the project's main.typ when the tab is a part of one (compiled in its place)
	changedAt time.Time
	cancel    context.CancelFunc
	state     string              // the line under the preview
	bad       bool                // the last compile failed
	deps      map[string]depStamp // the files the last compile read, as they were
	nextPoll  time.Time
}

// depStamp is a file as it was when the document was compiled.
type depStamp struct {
	mod  time.Time
	size int64
}

// typstPoll is how often the files a document reads are looked at.
const typstPoll = time.Second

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
		u.status(tr("Typst のファイル (.typ) を開いてから使ってください"), msgNormal)
		return
	}
	if t.typ != nil && t.typ.on {
		u.typstStop(t)
		return
	}
	u.typstStart(t)
}

// typstTarget is the tab whose preview is on screen: the current tab when its
// preview is on, else the pinned one (it stays beside whatever file is open).
func (u *UI) typstTarget() *genTab {
	if t := u.curTab(); isTypstTab(t) && t.typ != nil && t.typ.on {
		return t
	}
	if p := u.typstPin; p != nil {
		if u.tabIndex(p) >= 0 && isTypstTab(p) && p.typ != nil && p.typ.on && p.typ.pinned {
			return p
		}
		u.typstPin = nil
	}
	return nil
}

// toggleTypstPin pins the preview of the current tab (or lets go of it).
func (u *UI) toggleTypstPin() {
	t := u.typstTarget()
	if t == nil {
		u.status(tr("先に Typst のライブ プレビューを出してください"), msgNormal)
		return
	}
	if t.typ.pinned {
		t.typ.pinned = false
		if u.typstPin == t {
			u.typstPin = nil
		}
		u.status(tr("Typst のプレビューの固定を外しました"), msgNormal)
		return
	}
	if u.typstPin != nil && u.typstPin != t && u.typstPin.typ != nil {
		u.typstPin.typ.pinned = false // one pinned preview
	}
	t.typ.pinned, u.typstPin = true, t
	u.status(tr("Typst のプレビューを固定しました（他のファイルを開いても残ります）"), msgNormal)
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
	ty.bad, ty.state = false, tr("コンパイルしています…")
}

// typstStop turns the preview off and lets go of its files.
func (u *UI) typstStop(t *genTab) {
	ty := t.typ
	if ty == nil {
		return
	}
	ty.on, ty.pinned = false, false
	if u.typstPin == t {
		u.typstPin = nil
	}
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
	t := u.typstTarget()
	if t == nil {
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
		u.typstWatchDeps(gtx, ty)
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
		r, err := core.TypstCompile(ctx, core.TypstJob{Exe: exe, Root: root, Entry: entry, Src: src, Out: out, Self: path, Fonts: core.TypstFontPaths(ws)})
		if ctx.Err() != nil { // typed again, or turned off
			os.Remove(out)
			return
		}
		u.post(func() { u.typstDone(t, ty, v, entry, out, r, err, time.Since(start)) })
	}()
}

// typstWatchDeps: a file the document reads (an include, an image, data) was
// changed on disk (by another program, say): compile again.
func (u *UI) typstWatchDeps(gtx layout.Context, ty *typstTab) {
	if len(ty.deps) == 0 || ty.cancel == nil {
		return
	}
	if gtx.Now.Before(ty.nextPoll) {
		gtx.Execute(op.InvalidateCmd{At: ty.nextPoll})
		return
	}
	ty.nextPoll = gtx.Now.Add(typstPoll)
	gtx.Execute(op.InvalidateCmd{At: ty.nextPoll})
	for p, st := range ty.deps {
		if fi, err := os.Stat(p); err != nil || !fi.ModTime().Equal(st.mod) || fi.Size() != st.size {
			ty.done = -1 // at once
			return
		}
	}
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
		ty.bad, ty.state = true, tr("typst を実行できません: ")+err.Error()
		if exe := core.TypstExe(); exe != ty.exe { // removed or moved: look again
			ty.exe = exe
			ty.done = -1
		}
		return
	}
	// also after an error: fixing the included file should bring the PDF back
	ty.deps = map[string]depStamp{}
	for _, p := range r.Deps {
		if fi, err := os.Stat(p); err == nil {
			ty.deps[p] = depStamp{fi.ModTime(), fi.Size()}
		}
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
			first = fmt.Sprintf(tr("行 %d: %s"), d.Line, d.Message)
		}
	}
	if !r.OK {
		os.Remove(out)
		if first == "" {
			first = r.Other
		} else if r.Other != "" {
			first += trf("（ほか %s）", r.Other)
		}
		if first == "" {
			first = tr("コンパイルに失敗しました")
		}
		ty.bad, ty.state = true, tr("エラー  ")+first
		if entry != "" {
			ty.state += tr("　メイン: ") + filepath.Base(entry)
		}
		return
	}
	ty.bad = false
	ty.state = fmt.Sprintf(tr("コンパイル済み（%.1f 秒）"), took.Seconds())
	if warns > 0 {
		ty.state += fmt.Sprintf(tr("　警告 %d 件"), warns)
	}
	if entry != "" {
		ty.state += tr("　メイン: ") + filepath.Base(entry) + tr("（保存すると反映）")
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
	t := u.typstTarget()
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
		name := ""
		if t != u.curTab() { // pinned, beside another file
			name = " [" + filepath.Base(t.path) + "]"
		}
		return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, c, "Typst"+name+"　"+ty.state)
	})
	// the export buttons and the pin button, at the right end of the line
	exps := []string{"pdf", "png", "html"}
	for i, f := range exps {
		if u.bTypstExp[i].Clicked(gtx) {
			u.typstExportAs(t, f)
		}
	}
	if u.bTypstPin.Clicked(gtx) {
		u.toggleTypstPin()
	}
	pinLabel := tr("固定")
	if ty.pinned {
		pinLabel = tr("固定中")
	}
	pw := func(gtx layout.Context) layout.Dimensions {
		fg := theme.Fg2
		if ty.pinned {
			fg = theme.Amber
		}
		return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, fg, pinLabel)
	}
	pd := theme.Measure(gtx, pw)
	bw := pd.Size.X + gtx.Dp(20)
	func() {
		defer op.Offset(image.Pt(r.Dx()-bw, paneH+1)).Push(gtx.Ops).Pop()
		gtx := gtx
		gtx.Constraints = layout.Exact(image.Pt(bw, barH-1))
		u.bTypstPin.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			pointer.CursorPointer.Add(gtx.Ops)
			if u.bTypstPin.Hovered() {
				theme.Fill(gtx, image.Rect(0, 0, bw, barH-1), theme.Bg3)
			}
			theme.At(gtx, gtx.Dp(10), (barH-1-pd.Size.Y)/2, pw)
			return layout.Dimensions{Size: image.Pt(bw, barH-1)}
		})
	}()
	// right to left: HTML, PNG, PDF, then "書き出し"
	x := r.Dx() - bw - gtx.Dp(8)
	for i := len(exps) - 1; i >= 0; i-- {
		c := &u.bTypstExp[i]
		lw := func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg2, strings.ToUpper(exps[i]))
		}
		ld := theme.Measure(gtx, lw)
		ew := ld.Size.X + gtx.Dp(14)
		x -= ew
		func() {
			defer op.Offset(image.Pt(x, paneH+1)).Push(gtx.Ops).Pop()
			gtx := gtx
			gtx.Constraints = layout.Exact(image.Pt(ew, barH-1))
			c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(gtx.Ops)
				if c.Hovered() {
					theme.Fill(gtx, image.Rect(0, 0, ew, barH-1), theme.Bg3)
				}
				theme.At(gtx, gtx.Dp(7), (barH-1-ld.Size.Y)/2, lw)
				return layout.Dimensions{Size: image.Pt(ew, barH-1)}
			})
		}()
	}
	head := func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg3, tr("書き出し:"))
	}
	hd := theme.Measure(gtx, head)
	theme.At(gtx, x-hd.Size.X-gtx.Dp(2), paneH+(barH-hd.Size.Y)/2, head)
	return layout.Dimensions{Size: size}
}
