package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"

	"gioui.org/layout"

	"radgin/editor"
)

// ---------------------------------------------------------------- workspace symbols (Ctrl+T) and the task list
//
// "#" in the palette lists the functions and classes of every code file in
// the open folders. Nothing is kept between uses: the files are read when
// the list is first asked for (in the background), and what was read is
// dropped when the palette closes.

type wsSym struct {
	name, kind, path, rel string
	line                  int // 0-based
}

const (
	maxWsFiles = 6000
	maxWsSyms  = 40000
)

// scanSymbols reads the code files under roots and lists their definitions.
func scanSymbols(roots []string, stop func() bool) []wsSym {
	var out []wsSym
	files := 0
	for ri, root := range roots {
		filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || stop() {
				return filepath.SkipAll
			}
			if d.IsDir() {
				if path != root && skipDir(d.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			lang := editor.LangFor(path)
			if lang == nil || lang == editor.LangPlain || lang.Name == "Markdown" {
				return nil
			}
			if info, err := d.Info(); err != nil || info.Size() > 1<<20 {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil || bytes.IndexByte(data[:min(len(data), 4000)], 0) >= 0 {
				return nil
			}
			files++
			rel, _ := filepath.Rel(root, path)
			if ri > 0 {
				rel = path
			}
			for _, s := range editor.Outline(lang, string(data)) {
				out = append(out, wsSym{s.Name, s.Kind, path, rel, s.Line})
			}
			if files >= maxWsFiles || len(out) >= maxWsSyms {
				return filepath.SkipAll
			}
			return nil
		})
	}
	return out
}

// listWorkspaceSymbols gathers the symbols once per open folders (in the
// background).
func (u *UI) listWorkspaceSymbols() {
	p := &u.pal
	roots := u.roots()
	key := u.rootsKey()
	if len(roots) == 0 || p.wsBusy || p.wsOf == key {
		return
	}
	p.wsBusy = true
	go func() {
		syms := scanSymbols(roots, func() bool { return false })
		u.post(func() {
			p.wsBusy = false
			if !p.open { // closed meanwhile: do not keep it
				return
			}
			p.ws, p.wsOf, p.lastQ = syms, key, "\x00"
		})
	}()
}

// workspaceSymbolItems: the palette's "#" list.
func (u *UI) workspaceSymbolItems() []palItem {
	p := &u.pal
	u.listWorkspaceSymbols()
	if u.gen.root == "" {
		return []palItem{{label: tr("フォルダーを開くと、中の関数・クラスを探せます")}}
	}
	if p.wsBusy && p.ws == nil {
		return []palItem{{label: tr("シンボルを集めています…")}}
	}
	out := make([]palItem, 0, len(p.ws))
	for _, s := range p.ws {
		s := s
		out = append(out, palItem{label: s.name, detail: tr(s.kind) + "  " + s.rel + ":" + strconv.Itoa(s.line+1), run: func(layout.Context) {
			u.pushJump()
			u.openPath(s.path)
			if t := u.curTab(); t != nil && t.nb == nil && t.big == nil && samePath(t.path, s.path) {
				t.ed.JumpTo(s.line, 0)
			}
		}})
	}
	return out
}

// releaseWorkspaceSymbols drops the list when the palette is shut.
func (u *UI) releaseWorkspaceSymbols() {
	if p := &u.pal; p.ws != nil || p.wsOf != "" {
		p.ws, p.wsOf = nil, ""
	}
}

// taskRe finds the notes programmers leave for later.
const taskRe = `\b(TODO|FIXME|HACK|XXX|BUG)\b`

// openTaskList searches the folder for TODO, FIXME and the like, in the
// search panel.
func (u *UI) openTaskList() {
	if u.gen.root == "" {
		u.status(tr("フォルダーを開くと、TODO・FIXME をまとめて探せます"), msgNormal)
		return
	}
	s := &u.srch
	u.showSide(sideSearch)
	s.ed.SetText(taskRe)
	s.reOn.Value, s.wordOn.Value, s.caseOn.Value = true, false, true
	u.startSearch(taskRe, true)
}
