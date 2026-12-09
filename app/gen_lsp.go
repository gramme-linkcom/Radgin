package main

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/op"

	"radgin/core"
	"radgin/cxx"
	"radgin/editor"
)

// ---------------------------------------------------------------- language servers
//
// For the languages turned on in the settings, a language server gives
// completion, hover, go to definition and errors (core/lsp.go). A server
// starts when a file of its language is opened, serves every tab of its
// project folder, sleeps after a while unused (the next edit or request
// wakes it) and stops when its last tab closes.

const (
	lspSyncDelay = 400 * time.Millisecond
	lspIdle      = 3 * time.Minute
	lspMaxBytes  = 2 << 20 // larger files are left alone
)

// lspInst is one server for one project folder.
type lspInst struct {
	key      string
	srv      *core.LSPServer
	root     string
	cl       *core.LSPClient // nil while starting or asleep
	starting bool
	failed   bool // could not start: tried again once the settings are saved
	crashes  int
	lastUse  time.Time
	waiting  []func(*core.LSPClient) // to run once it has started
}

// tabLSP links a tab to its server.
type tabLSP struct {
	key       string // the path and settings it was chosen for
	path      string
	inst      *lspInst
	sentVer   int // the editor version the server has (-1: none)
	sentCl    *core.LSPClient
	seenVer   int
	changedAt time.Time
}

// jumpMark is where a jump to a definition started (Alt+← goes back).
type jumpMark struct {
	path string
	off  int
}

// syncGenLSP runs every frame.
func (u *UI) syncGenLSP(gtx layout.Context) {
	for _, in := range u.lsps {
		if in.cl == nil {
			continue
		}
		if !in.cl.Alive() { // it ended by itself: the next use starts it again
			in.cl = nil
			if in.crashes++; in.crashes >= 3 {
				in.failed = true
				u.status(in.srv.Name+" が何度も終了したので止めました（設定を保存すると再開します）", msgBad)
			}
			continue
		}
		if idle := in.lastUse.Add(lspIdle); gtx.Now.After(idle) {
			u.sleepLSP(in)
		} else {
			gtx.Execute(op.InvalidateCmd{At: idle.Add(time.Second)})
		}
	}
	t := u.curTab()
	if t == nil || t.nb != nil || t.big != nil {
		return
	}
	u.attachLSP(t)
	l := &t.lsp
	in := l.inst
	if in == nil || in.failed {
		return
	}
	if in.cl != nil && l.sentCl != in.cl {
		l.sentVer = -1 // a new server: it needs the text again
	}
	v := t.ed.Buf.Version
	if v == l.sentVer {
		return
	}
	if l.sentVer >= 0 { // edits go once typing pauses, a newly opened file at once
		if v != l.seenVer {
			l.seenVer, l.changedAt = v, gtx.Now
		}
		if due := l.changedAt.Add(lspSyncDelay); gtx.Now.Before(due) {
			gtx.Execute(op.InvalidateCmd{At: due})
			return
		}
	}
	l.sentVer, l.sentCl = v, in.cl
	d := core.LSPDoc{Path: l.path, Text: t.ed.Text(), Ver: v}
	u.useLSP(in, func(cl *core.LSPClient) { cl.Update(d) })
}

// attachLSP links t to the server for its file once the file or the
// settings changed.
func (u *UI) attachLSP(t *genTab) {
	key := t.path + "\x00" + strconv.Itoa(u.lspGen)
	if t.lsp.key == key {
		return
	}
	var in *lspInst
	if t.path != "" && t.nb == nil && t.big == nil && t.ed.Buf.NBytes <= lspMaxBytes {
		if srv, root := u.eng.LSPFor(t.path); srv != nil {
			k := srv.Key() + "\x00" + root
			if in = u.lsps[k]; in == nil {
				in = &lspInst{key: k, srv: srv, root: root}
				if u.lsps == nil {
					u.lsps = map[string]*lspInst{}
				}
				u.lsps[k] = in
			}
		}
	}
	if in != nil && in == t.lsp.inst && t.lsp.path == t.path {
		t.lsp.key = key
		return
	}
	u.detachLSP(t)
	t.lsp.key = key
	if in == nil {
		return
	}
	t.lsp.inst, t.lsp.path, t.lsp.sentVer, t.lsp.seenVer = in, t.path, -1, -1
	u.hookLSP(t, in)
}

// detachLSP unlinks t from its server, which stops when no tab is left.
func (u *UI) detachLSP(t *genTab) {
	l := &t.lsp
	in := l.inst
	if in == nil {
		l.key = ""
		return
	}
	if cl := in.cl; cl != nil {
		path := l.path
		go cl.CloseDoc(path)
	}
	t.ed.Remote, t.ed.RemoteHover, t.ed.Definition = nil, nil, nil
	t.ed.SetToolDiagnostics("lsp", "", nil)
	if !slices.ContainsFunc(t.lint.runs, func(s *lintState) bool { return s.run.Names }) {
		t.ed.SetNamesChecked(false)
	}
	*l = tabLSP{}
	for _, o := range u.gen.tabs {
		if o.lsp.inst == in {
			return
		}
	}
	delete(u.lsps, in.key)
	in.waiting = nil
	u.sleepLSP(in)
}

// sleepLSP stops a server; its marks stay, and the next use starts it again.
func (u *UI) sleepLSP(in *lspInst) {
	if cl := in.cl; cl != nil {
		in.cl = nil
		go cl.Close()
	}
}

// useLSP runs f with in's server, starting it first when needed.
func (u *UI) useLSP(in *lspInst, f func(*core.LSPClient)) {
	in.lastUse = time.Now()
	if in.cl != nil {
		go f(in.cl)
		return
	}
	if in.failed || u.lsps[in.key] != in {
		return
	}
	in.waiting = append(in.waiting, f)
	if in.starting {
		return
	}
	in.starting = true
	srv, root := in.srv, in.root
	go func() {
		cl, err := u.eng.StartLSP(srv, root, func(path string, ds []core.Diagnostic) {
			u.post(func() { u.lspDiagnostics(in, path, ds) })
		})
		u.post(func() {
			in.starting = false
			if u.lsps[in.key] != in { // dropped meanwhile
				if cl != nil {
					go cl.Close()
				}
				return
			}
			if err != nil {
				in.failed, in.waiting = true, nil
				u.status(err.Error(), msgBad)
				return
			}
			in.cl, in.lastUse = cl, time.Now()
			for _, f := range in.waiting {
				go f(cl)
			}
			in.waiting = nil
		})
	}()
}

// lspDiagnostics shows a server's errors and warnings in the file's tab.
func (u *UI) lspDiagnostics(in *lspInst, path string, ds []core.Diagnostic) {
	for _, t := range u.gen.tabs {
		if t.lsp.inst != in || !samePath(t.lsp.path, path) {
			continue
		}
		if t.ed.Buf.Version != t.lsp.sentVer {
			return // edited since: the next round has the new text
		}
		t.ed.SetToolDiagnostics("lsp", in.srv.Name, ds)
		t.ed.SetNamesChecked(true)
	}
}

// hookLSP routes t's completion, hover and go to definition to in.
func (u *UI) hookLSP(t *genTab, in *lspInst) {
	ed := t.ed
	doc := func(text string) core.LSPDoc {
		v := ed.Buf.Version
		t.lsp.sentVer = v // the request takes this text to the server
		return core.LSPDoc{Path: t.lsp.path, Text: text, Ver: v}
	}
	ed.Remote = func(text string, line, col int, done func([]editor.CompItem)) {
		d := doc(text)
		u.useLSP(in, func(cl *core.LSPClient) {
			items, err := cl.Complete(d, line, col)
			if err != nil {
				return
			}
			conv := lspItems(items)
			u.post(func() { done(conv) })
		})
	}
	ed.RemoteHover = func(text string, line, col int, done func(*cxx.Hover)) {
		d := doc(text)
		u.useLSP(in, func(cl *core.LSPClient) {
			hv, err := cl.Hover(d, line, col)
			h := hoverOf(in.srv.Name, hv, err)
			u.post(func() { done(h) })
		})
	}
	ed.Definition = func(text string, line, col int) {
		if in.failed {
			u.status(in.srv.Name+" を起動できませんでした（設定を保存すると再開します）", msgBad)
			return
		}
		d := doc(text)
		u.useLSP(in, func(cl *core.LSPClient) {
			locs, err := cl.Definition(d, line, col)
			u.post(func() {
				switch {
				case err != nil:
					u.status(in.srv.Name+": "+err.Error(), msgBad)
				case len(locs) == 0:
					u.status("定義が見つかりませんでした", msgNormal)
				default:
					u.jumpTo(locs[0])
				}
			})
		})
	}
}

// hoverOf makes a server's hover answer the editor's box.
func hoverOf(name string, hv *core.LSPHover, err error) *cxx.Hover {
	if err != nil || hv == nil {
		return nil
	}
	h := &cxx.Hover{Kind: name, Doc: hv.Doc}
	if len(hv.Code) > 0 {
		h.Title, h.Lines = hv.Code[0], hv.Code[1:]
	} else {
		h.Title, h.Doc, _ = strings.Cut(hv.Doc, "\n")
	}
	return h
}

// jumpTo shows a definition, remembering where the jump started.
func (u *UI) jumpTo(loc core.LSPLocation) {
	if t := u.curTab(); t != nil && t.path != "" {
		if len(u.jumps) >= 50 {
			u.jumps = append(u.jumps[:0], u.jumps[1:]...)
		}
		u.jumps = append(u.jumps, jumpMark{t.path, t.ed.Caret()})
	}
	u.openPath(loc.Path)
	if t := u.curTab(); t != nil && t.nb == nil && t.big == nil && samePath(t.path, loc.Path) {
		t.ed.JumpTo(loc.Line, loc.Col)
	}
}

// jumpBack returns to where the last jump started (Alt+←).
func (u *UI) jumpBack() {
	n := len(u.jumps)
	if n == 0 {
		return
	}
	m := u.jumps[n-1]
	u.jumps = u.jumps[:n-1]
	u.openPath(m.path)
	if t := u.curTab(); t != nil && t.nb == nil && t.big == nil && samePath(t.path, m.path) {
		t.ed.PlaceCaret(m.off)
	}
}

// lspState names the current tab's server and how it is, for the status bar.
func (u *UI) lspState(t *genTab) string {
	in := t.lsp.inst
	switch {
	case in == nil:
		return ""
	case in.failed:
		return in.srv.Name + "（失敗）"
	case in.starting:
		return in.srv.Name + "（起動中）"
	case in.cl == nil:
		return in.srv.Name + "（休止中）"
	}
	return in.srv.Name
}

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}
