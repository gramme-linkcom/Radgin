package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"gioui.org/layout"

	"radgin/core"
)

// ---------------------------------------------------------------- workspaces
//
// Several folders can be open at once: the explorer shows each as a folder of
// its own, and the search and Ctrl+P look in all of them. The first one is
// the main folder (the terminal, git, tasks and the outline use it). The
// folders are kept in a .code-workspace file (VS Code's format) when saved.

// roots lists the open folders, the main one first.
func (u *UI) roots() []string {
	g := &u.gen
	if g.root == "" {
		return nil
	}
	return append([]string{g.root}, g.extra...)
}

// rootsKey names the set of open folders.
func (u *UI) rootsKey() string { return strings.Join(u.roots(), "\x00") }

// multiRoot tells whether the explorer shows the folders as a workspace.
func (u *UI) multiRoot() bool { return len(u.gen.extra) > 0 }

// addRoot adds dir to the workspace (it is the folder if none is open).
func (u *UI) addRoot(dir string) {
	g := &u.gen
	dir = filepath.Clean(dir)
	if g.root == "" {
		u.setRoot(dir)
		return
	}
	for _, r := range u.roots() {
		if strings.EqualFold(r, dir) {
			u.status(tr("このフォルダーはすでにワークスペースにあります"), msgNormal)
			return
		}
		if inside(dir, r) || inside(r, dir) {
			u.status(tr("ワークスペースの別のフォルダーの中（または外）にあるので追加できません"), msgNormal)
			return
		}
	}
	if len(g.extra) == 0 {
		g.expanded[g.root] = true // the main folder is a row now: show it open
	}
	g.extra = append(g.extra, dir)
	g.expanded[dir] = true
	u.afterRootsChange()
	u.status(tr("ワークスペースに追加しました: ")+dir, msgNormal)
}

// removeRoot takes dir out of the workspace (the files stay where they are).
func (u *UI) removeRoot(dir string) {
	g := &u.gen
	rs := u.roots()
	if len(rs) <= 1 {
		u.status(tr("最後のフォルダーは、メニューの「フォルダを閉じる」で閉じます"), msgNormal)
		return
	}
	var keep []string
	for _, r := range rs {
		if !strings.EqualFold(r, dir) {
			keep = append(keep, r)
		}
	}
	if len(keep) == len(rs) {
		return
	}
	g.root, g.extra = keep[0], keep[1:]
	delete(g.expanded, dir)
	u.afterRootsChange()
	u.status(tr("ワークスペースから外しました: ")+dir, msgNormal)
}

func (u *UI) afterRootsChange() {
	g := &u.gen
	g.children = map[string][]fnode{}
	g.treeList.Position = layout.Position{}
	u.pal.filesOf = "" // Ctrl+P lists the files again
	u.stateDirty = true
}

// genAddFolder asks for a folder to add.
func (u *UI) genAddFolder() {
	hwnd := u.hwnd
	go func() {
		dir, err := pickFolder(hwnd, tr("ワークスペースに追加するフォルダー"))
		u.post(func() {
			if err != nil {
				if err != errCancelled {
					u.status(err.Error(), msgBad)
				}
				return
			}
			u.addRoot(dir)
		})
	}()
}

const workspaceExt = ".code-workspace"

// openWorkspaceFile opens the folders a .code-workspace file lists.
func (u *UI) openWorkspaceFile(path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		u.status(err.Error(), msgBad)
		return
	}
	dirs, err := parseWorkspace(b, filepath.Dir(path))
	if err != nil {
		u.status(err.Error(), msgBad)
		return
	}
	if len(dirs) == 0 {
		u.status(tr("このワークスペースには開けるフォルダーがありません"), msgBad)
		return
	}
	u.setRoot(dirs[0])
	for _, d := range dirs[1:] {
		u.addRoot(d)
	}
	u.status(tr("ワークスペースを開きました: ")+filepath.Base(path), msgNormal)
}

// parseWorkspace lists the folders of a .code-workspace file that exist;
// relative paths are taken from base.
func parseWorkspace(data []byte, base string) ([]string, error) {
	var f struct {
		Folders []struct {
			Path string `json:"path"`
		} `json:"folders"`
	}
	if err := json.Unmarshal(core.StripJSONC(data), &f); err != nil {
		return nil, errors.New(tr("ワークスペースのファイルを読めません: ") + err.Error())
	}
	var out []string
	for _, e := range f.Folders {
		p := e.Path
		if p == "" {
			continue
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(base, filepath.FromSlash(p))
		}
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			out = append(out, filepath.Clean(p))
		}
	}
	return out, nil
}

// workspaceJSON is the text of a .code-workspace file for folders, with
// paths relative to base when they are below or next to it.
func workspaceJSON(folders []string, base string) string {
	type ent struct {
		Path string `json:"path"`
	}
	var es []ent
	for _, d := range folders {
		p := d
		if r, err := filepath.Rel(base, d); err == nil {
			p = r
		}
		es = append(es, ent{filepath.ToSlash(p)})
	}
	b, _ := json.MarshalIndent(map[string]any{"folders": es}, "", "  ")
	return string(b) + "\n"
}

// saveWorkspace writes the open folders to a .code-workspace file in the
// main folder (asks for its name).
func (u *UI) saveWorkspace() {
	rs := u.roots()
	if len(rs) == 0 {
		u.status(tr("先にフォルダーを開いてください"), msgNormal)
		return
	}
	u.askText(tr("ワークスペースのファイル名"), filepath.Base(rs[0]), func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || strings.ContainsAny(name, `\/:*?"<>|`) {
			u.status(tr("ファイル名に使えない文字が入っています"), msgBad)
			return
		}
		if !strings.HasSuffix(strings.ToLower(name), workspaceExt) {
			name += workspaceExt
		}
		p := filepath.Join(rs[0], name)
		if err := os.WriteFile(p, []byte(workspaceJSON(rs, rs[0])), 0o644); err != nil {
			u.status(err.Error(), msgBad)
			return
		}
		u.refreshDirOf(p)
		u.status(tr("ワークスペースを保存しました: ")+p, msgNormal)
	})
}

// underRoots tells whether path is in one of the open folders.
func (u *UI) underRoots(path string) bool {
	for _, r := range u.roots() {
		if inside(path, r) {
			return true
		}
	}
	return false
}

// hitName is how a search hit's file is shown: with its folder's name in
// front when several folders are open.
func (u *UI) hitName(h hit) string {
	if u.srch.multi {
		return filepath.Join(filepath.Base(h.root), h.rel)
	}
	return h.rel
}

// shortPath writes a path of the workspace as folder\sub, from the name of
// the workspace folder it is in.
func (u *UI) shortPath(p string) string {
	for _, r := range u.roots() {
		if inside(p, r) {
			rel, _ := filepath.Rel(filepath.Dir(r), p)
			return rel
		}
	}
	return p
}

// watchTree keeps a watch on the open folders: a file or folder made,
// removed or renamed outside Radgin (a terminal's mkdir, another program)
// shows in the explorer without the refresh button.
func (u *UI) watchTree() {
	g := &u.gen
	key := u.rootsKey()
	if key == g.watchKey {
		return
	}
	if g.watchStop != nil {
		g.watchStop()
		g.watchStop = nil
	}
	g.watchKey = key
	if key == "" {
		return
	}
	g.watchStop = watchDirs(u.roots(), func() {
		u.post(func() {
			if u.rootsKey() == key { // not a folder closed meanwhile
				g.children = map[string][]fnode{}
			}
		})
	})
}
