package main

import (
	"bytes"
	"fmt"
	"time"

	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"gioui.org/unit"
	"gioui.org/x/explorer"

	"radgin/core"
	"radgin/dap"
	"radgin/editor"
)

// ---------------------------------------------------------------- files

// readTextFile reads a UTF-8 text file (without its BOM; the editor turns
// \r\n into \n).
func readTextFile(path string) (text []byte, crlf, bom bool, err error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, false, false, err
	}
	if fi.IsDir() {
		return nil, false, false, fmt.Errorf(tr("%s はフォルダです"), filepath.Base(path))
	}
	if fi.Size() > maxOpenBytes {
		return nil, false, false, fmt.Errorf(tr("%s は大きすぎます（%d MB まで）"), filepath.Base(path), maxOpenBytes>>20)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, false, false, err
	}
	if bytes.IndexByte(b[:min(len(b), 8000)], 0) >= 0 {
		return nil, false, false, errBinary
	}
	if bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}) {
		b, bom = b[3:], true
	}
	if !utf8.Valid(b) {
		return nil, false, false, errNotUTF8
	}
	return b, bytes.Contains(b, []byte("\r\n")), bom, nil
}

func (u *UI) newTab(path string) *genTab {
	e := editor.NewCodeEditor(u.f)
	e.FontSize = unit.Sp(u.cfg.FontSize)
	e.Lang = editor.LangFor(path)
	e.NoBreakpoints = dap.Lang(path) == ""
	e.NoLint = func() bool { return u.cfg.NoLiveCheck }
	e.Snippets = func() []core.Snippet { return core.WithLibrary(u.cfg.Snippets) }
	e.OnChange = func() { u.stateDirty = true }
	t := &genTab{path: path, ed: e}
	e.FilePath = func() string { return t.path }
	e.Post = u.post
	e.OpenDef = func(path string, line, col int) { // F12 without a language server
		switch {
		case path != "":
			u.jumpTo(core.LSPLocation{Path: path, Line: line, Col: col})
		case t.path != "":
			u.jumpTo(core.LSPLocation{Path: t.path, Line: line, Col: col})
		default:
			t.ed.JumpTo(line, col)
		}
	}
	e.OnEscape = func() {
		if u.find.open {
			u.closeFind()
		}
	}
	e.OnBreakpoint = func(int, bool) { u.syncBreakpoints(t.path, t.ed) }
	return t
}

func (u *UI) loadTab(path string) (*genTab, error) {
	if isPDF(path) {
		return u.openPDFTab(path), nil
	}
	if k, ok := dataKind(path); ok {
		return u.openDataTab(path, k)
	}
	if isNotebook(path) {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		return u.loadNotebook(path, b)
	}
	text, crlf, bom, err := readTextFile(path)
	if err != nil {
		if err == errBinary {
			return u.openHexTab(path)
		}
		if err == errNotUTF8 {
			return u.loadSJISTab(path)
		}
		return nil, err
	}
	t := u.newTab(path)
	if len(text) > plainOverBytes {
		t.ed.Lang = editor.LangPlain
	}
	t.ed.SetFileBytes(text)
	t.saved = t.ed.Buf.Version
	t.crlf, t.bom = crlf, bom
	return t, nil
}

// openPath shows path in a tab, opening it when needed.
func (u *UI) openPath(path string) {
	g := &u.gen
	path = filepath.Clean(path)
	if strings.HasSuffix(strings.ToLower(path), workspaceExt) {
		u.openWorkspaceFile(path)
		return
	}
	for i, t := range g.tabs {
		if t.path != "" && strings.EqualFold(t.path, path) {
			u.selectTab(i)
			return
		}
	}
	if isSolution(path) {
		u.openSolution(path) // and its text in a tab, below
	}
	if isPDF(path) {
		u.addTab(u.openPDFTab(path))
		return
	}
	if k, ok := dataKind(path); ok {
		if t, err := u.openDataTab(path, k); err == nil {
			u.addTab(t)
		} else {
			u.status(err.Error(), msgBad)
		}
		return
	}
	if fileSize(path) > editor.HugeBytes {
		if looksBinary(path) {
			if t, err := u.openHexTab(path); err == nil {
				u.addTab(t)
			} else {
				u.status(err.Error(), msgBad)
			}
			return
		}
		u.openBig(path)
		return
	}
	t, err := u.loadTab(path)
	if err != nil {
		u.status(err.Error(), msgBad)
		return
	}
	u.addTab(t)
	u.status(tr("開きました: ")+path, msgNormal)
}

// addTab shows a newly opened tab.
func (u *UI) addTab(t *genTab) {
	g := &u.gen
	defer func() {
		if t.path != "" {
			u.rgxEmit("open", t.path)
		}
	}()
	// a fresh, untouched Untitled tab gives way to the opened file
	if c := u.curTab(); c != nil && c.path == "" && !c.dirty() && c.ed.Buf.Len() == 0 {
		g.tabs[g.cur] = t
	} else {
		g.tabs = append(g.tabs, t)
		g.cur = len(g.tabs) - 1
	}
	u.selectTab(g.cur)
}

func fileSize(path string) int64 {
	fi, err := os.Stat(path)
	if err != nil || fi.IsDir() {
		return -1
	}
	return fi.Size()
}

func (u *UI) selectTab(i int) {
	g := &u.gen
	if i < 0 || i >= len(g.tabs) {
		return
	}
	if i != g.cur && g.cur < len(g.tabs) {
		u.splitEd.prev = g.tabs[g.cur]
		// the tab is the one in the other pane: the focus goes over there and
		// both tabs stay where they are (it used to move into this pane)
		if s := &u.splitEd; s.on && s.other == g.tabs[i] {
			s.other, s.right = g.tabs[g.cur], !s.right
		}
	}
	old := u.cur()
	g.cur = i
	ed := u.cur()
	if u.find.open && old != ed {
		old.SetSearch("", false)
		ed.SetSearch(u.find.query.Text(), u.find.matchCase)
	}
	ed.Focus()
	if t := g.tabs[i]; t.hex != nil {
		t.hex.focusNext = true
	}
	if t := g.tabs[i]; t.data != nil {
		t.data.focus = true
	}
	if t := g.tabs[i]; t.pdf != nil {
		t.pdf.focus = true
	}
	u.stateDirty = true
}

func (u *UI) genNew() {
	g := &u.gen
	g.untitled++
	t := u.newTab("")
	t.untitled = g.untitled
	t.saved = t.ed.Buf.Version
	g.tabs = append(g.tabs, t)
	u.selectTab(len(g.tabs) - 1)
}

func (u *UI) genOpenFile() {
	go func() {
		rc, err := u.expl.ChooseFile()
		if err != nil {
			if err != explorer.ErrUserDecline {
				u.post(func() { u.status(err.Error(), msgBad) })
			}
			return
		}
		name := ""
		if f, ok := rc.(*os.File); ok {
			name = f.Name()
		}
		rc.Close()
		u.post(func() {
			if name == "" {
				u.status(tr("ファイルのパスを取得できませんでした"), msgBad)
				return
			}
			u.openPath(name)
		})
	}()
}

func (u *UI) genOpenFolder() {
	hwnd := u.hwnd
	go func() {
		dir, err := pickFolder(hwnd, tr("フォルダを開く"))
		u.post(func() {
			if err != nil {
				if err != errCancelled {
					u.status(err.Error(), msgBad)
				}
				return
			}
			u.setRoot(dir)
		})
	}()
}

// genSave writes the current tab; asAs (or an untitled tab) asks for a name.
func (u *UI) genSave(saveAs bool) {
	t := u.curTab()
	if t == nil {
		return
	}
	if t.path != "" && !saveAs {
		if u.cfg.FormatOnSave && core.CanFormat(t.path) {
			// format first, then write what the formatter made
			u.formatTab(t, true, func() { u.saveTab(t, false) })
			return
		}
		u.saveTab(t, false)
		return
	}
	if t.nb != nil {
		u.saveNotebook(t, false) // says how to give it a name
		return
	}
	if t.hex != nil {
		u.saveTab(t, false)
		return
	}
	if t.data != nil || t.pdf != nil {
		return
	}
	u.saveTabAs(t)
}

// saveTab writes a tab that has a name; quiet (auto save) reports only errors.
func (u *UI) saveTab(t *genTab, quiet bool) {
	if t.data != nil || t.pdf != nil { // a viewer: nothing to write
		return
	}
	if t.hex != nil {
		if err := t.hex.save(); err != nil {
			u.status(err.Error(), msgBad)
		} else if !quiet {
			u.status(tr("保存しました"), msgNormal)
		}
		return
	}
	if t.nb != nil {
		u.saveNotebook(t, quiet)
		return
	}
	ver := t.ed.Buf.Version
	snap := t.ed.Buf.Snapshot() // stays as it is while the text changes
	crlf, bom, sjis := t.crlf, t.bom, t.sjis
	path := t.path
	big := t.ed.Buf.NBytes > 8<<20
	if big {
		u.status(tr("保存しています…"), msgNormal)
	}
	if len(historyList(path)) == 0 {
		historyKeep(path, 0) // the first save also keeps what the file was
	}
	save := func() {
		err := editor.SaveTextEnc(path, snap, crlf, bom, encoderFor(sjis))
		if err == nil {
			gap := time.Duration(0)
			if quiet {
				gap = 2 * time.Minute // an auto save is not a version of its own
			}
			historyKeep(path, gap)
		}
		u.post(func() {
			if err != nil {
				u.status(err.Error(), msgBad)
				return
			}
			t.saved = ver
			u.noteLintSave(path)
			u.refreshDirOf(path)
			u.rgxEmit("save", path)
			u.stateDirty = true
			if !quiet {
				u.status(tr("保存しました"), msgNormal)
			}
		})
	}
	if big {
		go save() // a large file takes a while: keep the window responsive
	} else {
		save()
	}
}

// saveTabAs asks where to write the tab.
func (u *UI) saveTabAs(t *genTab) {
	ver := t.ed.Buf.Version
	snap := t.ed.Buf.Snapshot()
	crlf, bom, sjis := t.crlf, t.bom, t.sjis
	suggest := t.name()
	if t.path == "" {
		suggest = "untitled.txt"
	}
	go func() {
		wc, err := u.expl.CreateFile(suggest)
		if err != nil {
			if err != explorer.ErrUserDecline {
				u.post(func() { u.status(err.Error(), msgBad) })
			}
			return
		}
		err = editor.WriteTextEnc(wc, snap, crlf, bom, encoderFor(sjis))
		if cerr := wc.Close(); err == nil {
			err = cerr
		}
		name := ""
		if f, ok := wc.(*os.File); ok {
			name = f.Name()
		}
		u.post(func() {
			if err != nil {
				u.status(err.Error(), msgBad)
				return
			}
			t.path = name
			t.saved = ver
			t.ed.NoBreakpoints = dap.Lang(name) == ""
			if t.ed.Buf.NBytes <= plainOverBytes {
				t.ed.Lang = editor.LangFor(name)
			}
			t.ed.Relex()
			u.refreshDirOf(name)
			u.stateDirty = true
			u.status(tr("保存しました: ")+name, msgNormal)
		})
	}()
}

func (u *UI) closeTab(i int) {
	g := &u.gen
	if i < 0 || i >= len(g.tabs) {
		return
	}
	do := func() { u.closeTabNow(i) }
	if g.tabs[i].dirty() {
		u.askConfirm(trf("%s は保存されていません。変更を破棄して閉じますか？", g.tabs[i].name()), do)
		return
	}
	do()
}

// closeTabNow closes tab i without asking (unsaved changes are lost).
func (u *UI) closeTabNow(i int) {
	g := &u.gen
	{
		if i < 0 || i >= len(g.tabs) {
			return
		}
		if u.find.open && g.cur == i {
			u.closeFind()
		}
		if nb := g.tabs[i].nb; nb != nil {
			nb.close()
		}
		if h := g.tabs[i].hex; h != nil {
			h.close()
		}
		if d := g.tabs[i].data; d != nil {
			d.close()
		}
		if p := g.tabs[i].pdf; p != nil {
			p.close()
		}
		u.stopTabLint(g.tabs[i])
		u.typstRelease(g.tabs[i])
		u.detachLSP(g.tabs[i])
		g.tabs = append(g.tabs[:i], g.tabs[i+1:]...)
		if g.cur > i || g.cur >= len(g.tabs) {
			g.cur--
		}
		g.cur = max(g.cur, 0)
		if len(g.tabs) > 0 {
			u.selectTab(g.cur)
		}
		u.stateDirty = true
	}
}

// closeTabsUnder closes, without asking, the tabs of path and of anything in
// it (it is being deleted: a viewer holding the file open would stop that).
func (u *UI) closeTabsUnder(path string) {
	for i := len(u.gen.tabs) - 1; i >= 0; i-- {
		if p := u.gen.tabs[i].path; p != "" && inside(p, path) {
			u.closeTabNow(i)
		}
	}
}

// keepTreeFocus: a file was opened by a click in the tree; the keys stay
// with the tree (Delete, F2, arrows), as in VS Code. A double click gives
// them to the file.
func (u *UI) keepTreeFocus() {
	t := u.curTab()
	if t == nil {
		return
	}
	if t.ed != nil {
		t.ed.CancelFocus()
	}
	if t.pdf != nil {
		t.pdf.focus = false
	}
	if t.hex != nil {
		t.hex.focusNext = false
	}
	if t.data != nil {
		t.data.focus = false
	}
}

// ---------------------------------------------------------------- folder tree

func (u *UI) listDir(dir string) []fnode {
	g := &u.gen
	if c, ok := g.children[dir]; ok {
		return c
	}
	es, _ := os.ReadDir(dir)
	var out []fnode
	for _, e := range es {
		n := e.Name()
		if n == ".git" || n == "$RECYCLE.BIN" || n == "System Volume Information" {
			continue
		}
		out = append(out, fnode{path: filepath.Join(dir, n), name: n, dir: e.IsDir()})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].dir != out[j].dir {
			return out[i].dir
		}
		return strings.ToLower(out[i].name) < strings.ToLower(out[j].name)
	})
	g.children[dir] = out
	return out
}

func (u *UI) refreshDirOf(path string) { delete(u.gen.children, filepath.Dir(path)) }

// treeRows flattens the expanded part of the tree.
func (u *UI) treeRows() []fnode {
	g := &u.gen
	var rows []fnode
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		for _, n := range u.listDir(dir) {
			n.depth = depth
			rows = append(rows, n)
			if len(rows) > 20000 {
				return
			}
			if n.dir && g.expanded[n.path] {
				walk(n.path, depth+1)
			}
		}
	}
	switch {
	case g.root == "":
	case len(g.extra) == 0:
		walk(g.root, 0)
	default: // a workspace: each folder is a row of its own
		for _, r := range u.roots() {
			rows = append(rows, fnode{path: r, name: filepath.Base(r), dir: true, root: true})
			if g.expanded[r] {
				walk(r, 1)
			}
		}
	}
	return rows
}
