package main

import (
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"radgin/editor"
	"slices"
	"strings"

	"gioui.org/io/clipboard"
	"gioui.org/io/key"
	"gioui.org/layout"
)

// What the explorer does to files (new, rename, delete to the trash, copy,
// cut, paste, copy the path) and which rows an action works on: the chosen
// ones (Ctrl+click, Shift+click) or the one under the pointer.

// askNewEntry asks for a name and makes an empty file or folder in dir.
func (u *UI) askNewEntry(dir string, folder bool) {
	u.startInline(&inlineName{dir: dir, folder: folder}, "", func(name string) {
		p := filepath.Join(dir, name)
		if _, err := os.Lstat(p); err == nil {
			u.status(trf("%s はもうあります", name), msgBad)
			return
		}
		var err error
		if folder {
			err = os.MkdirAll(p, 0o755)
		} else {
			os.MkdirAll(filepath.Dir(p), 0o755)
			var f *os.File
			if f, err = os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644); err == nil {
				f.Close()
			}
		}
		if err != nil {
			u.status(tr("作れませんでした: ")+err.Error(), msgBad)
			return
		}
		u.gen.expanded[dir] = true
		u.gen.children = map[string][]fnode{}
		u.stateDirty = true
		if !folder {
			u.openPath(p)
		}
	})
}

func (u *UI) askRename(n fnode) {
	u.startInline(&inlineName{dir: filepath.Dir(n.path), rename: n.path, folder: n.dir}, n.name, func(name string) {
		to := filepath.Join(filepath.Dir(n.path), name)
		if strings.EqualFold(to, n.path) && to == n.path {
			return
		}
		if _, err := os.Lstat(to); err == nil && !strings.EqualFold(to, n.path) {
			u.status(trf("%s はもうあります", name), msgBad)
			return
		}
		if err := os.Rename(n.path, to); err != nil {
			u.status(tr("名前を変えられませんでした: ")+err.Error(), msgBad)
			return
		}
		if u.gen.expanded[n.path] {
			u.gen.expanded[to] = true
		}
		u.pathMoved(n.path, to)
		u.gen.children = map[string][]fnode{}
	})
}

// askDelete moves the row (or all the chosen rows, when it is one of them)
// to the recycle bin, after asking. Their tabs are closed first: a file open
// in a viewer could not be moved, and an editor would keep showing it.
func (u *UI) askDelete(n fnode) {
	ns := u.chosen(n)
	if len(ns) == 0 || ns[0].path == "" || ns[0].root {
		return
	}
	msg := fmt.Sprintf(tr("「%s」をごみ箱に移しますか？"), n.name)
	if n.dir {
		msg = fmt.Sprintf(tr("フォルダ「%s」を中身ごとごみ箱に移しますか？"), n.name)
	}
	if len(ns) > 1 {
		msg = fmt.Sprintf(tr("%d 個の項目をごみ箱に移しますか？"), len(ns))
	}
	unsaved := 0
	for _, t := range u.gen.tabs {
		for _, x := range ns {
			if t.path != "" && inside(t.path, x.path) && t.dirty() {
				unsaved++
			}
		}
	}
	if unsaved > 0 {
		msg += tr("（開いているタブの保存していない変更は失われます）")
	}
	c := &confirmDlg{msg: msg, yesText: tr("削除")}
	c.yes = func() {
		done := 0
		var bad error
		for _, x := range ns {
			if x.root {
				continue
			}
			u.closeTabsUnder(x.path)
			if err := moveToTrash(x.path); err != nil {
				bad = err
				continue
			}
			done++
		}
		u.gen.children = map[string][]fnode{}
		u.gen.selSet = nil
		switch {
		case bad != nil:
			u.status(tr("削除できませんでした: ")+bad.Error(), msgBad)
		case done == 1:
			u.status(tr("ごみ箱に移しました: ")+ns[0].name, msgNormal)
		default:
			u.status(fmt.Sprintf(tr("%d 個の項目をごみ箱に移しました"), done), msgNormal)
		}
	}
	u.confirm = c
}

// chosen is what an action on row n works on: every chosen row (in the
// tree's order) when n is one of them, else n alone.
func (u *UI) chosen(n fnode) []fnode {
	g := &u.gen
	if len(g.selSet) < 2 || !g.selSet[n.path] {
		return []fnode{n}
	}
	var out []fnode
	for _, r := range g.shownRows {
		if g.selSet[r.path] && r.path != inlinePath {
			out = append(out, r)
		}
	}
	return out
}

// treePick handles Ctrl+click (add or take away a row) and Shift+click (the
// rows from the selected one to this one). It reports whether the click was
// one of those.
func (u *UI) treePick(n fnode, mods key.Modifiers) bool {
	g := &u.gen
	switch {
	case mods.Contain(key.ModShortcut):
		if g.selSet == nil {
			g.selSet = map[string]bool{}
		}
		if len(g.selSet) == 0 && g.sel != "" {
			g.selSet[g.sel] = true
		}
		if g.selSet[n.path] {
			delete(g.selSet, n.path)
		} else {
			g.selSet[n.path] = true
		}
		g.sel = n.path
		return true
	case mods.Contain(key.ModShift) && g.sel != "":
		a := slices.IndexFunc(g.shownRows, func(r fnode) bool { return r.path == g.sel })
		b := slices.IndexFunc(g.shownRows, func(r fnode) bool { return r.path == n.path })
		if a < 0 || b < 0 {
			return false
		}
		g.selSet = map[string]bool{}
		for i := min(a, b); i <= max(a, b); i++ {
			g.selSet[g.shownRows[i].path] = true
		}
		return true // the anchor (sel) stays, as in VS Code
	}
	return false
}

// copyPathOf puts a row's full path, or its path from the opened folder, on
// the clipboard.
func (u *UI) copyPathOf(gtx layout.Context, n fnode, rel bool) {
	p := n.path
	if p == "" {
		p = u.gen.root
	}
	if rel {
		if r, err := filepath.Rel(u.gen.root, p); err == nil {
			p = r
		}
	}
	gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(p))})
	u.status(tr("パスをコピーしました: ")+p, msgNormal)
}

// treeClip remembers a file or folder to paste into another folder.
func (u *UI) treeClip(n fnode, cut bool) {
	if n.path == "" || n.path == inlinePath {
		return
	}
	m := &u.gen.menu
	m.clipPaths, m.clipCut = nil, cut
	for _, x := range u.chosen(n) {
		m.clipPaths = append(m.clipPaths, x.path)
	}
	verb := tr("コピー")
	if cut {
		verb = tr("切り取り")
	}
	name := n.name
	if len(m.clipPaths) > 1 {
		name = fmt.Sprintf(tr("%d 個の項目"), len(m.clipPaths))
	}
	u.status(trf("%sしました: %s（貼り付けたいフォルダで Ctrl+V）", verb, name), msgNormal)
}

// treePaste copies (or moves, after a cut) the remembered entry into dir.
func (u *UI) treePaste(dir string) {
	m := &u.gen.menu
	if len(m.clipPaths) == 0 || dir == "" {
		return
	}
	for _, p := range m.clipPaths {
		if inside(dir, p) && m.clipCut {
			u.status(tr("フォルダを自分の中には移動できません"), msgBad)
			return
		}
	}
	u.copyInto(m.clipPaths, dir, m.clipCut)
	u.gen.expanded[dir] = true
	if m.clipCut {
		m.clipPaths = nil // moved files are not there to paste again
	}
}

// dropPathsInEditor types the paths of the dragged rows into the code
// editor under window point p (Shift+drop from the tree): relative to the
// edited file's folder when they share a drive, with forward slashes
// (#include "…", Typst's image("…")), several separated by spaces.
func (u *UI) dropPathsInEditor(rows []fnode, p image.Point) {
	var target *editor.CodeEditor
	var targetPath string
	for _, ed := range u.shownEditors() {
		if ed.AtWindow(p) {
			target = ed
		}
	}
	if target == nil {
		target = u.cur()
	}
	if target == nil {
		u.status(tr("パスを入れるエディターがありません"), msgBad)
		return
	}
	for _, t := range u.gen.tabs {
		if t.ed == target {
			targetPath = t.path
		}
	}
	var parts []string
	for _, r := range rows {
		parts = append(parts, pathFrom(targetPath, r.path))
	}
	if len(parts) == 0 {
		return
	}
	target.InsertAtWindow(p, strings.Join(parts, " "))
	if t := u.curTab(); t == nil || t.ed != target {
		for i, t := range u.gen.tabs {
			if t.ed == target {
				u.selectTab(i)
			}
		}
	}
	u.status(tr("パスを入力しました"), msgNormal)
}

// pathFrom is path as written in the file at from: relative to its folder
// (forward slashes), or absolute when there is no file or no relative way.
func pathFrom(from, path string) string {
	if from != "" {
		if rel, err := filepath.Rel(filepath.Dir(from), path); err == nil {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(path)
}
