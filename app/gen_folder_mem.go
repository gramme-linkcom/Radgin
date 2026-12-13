package main

import (
	"gioui.org/layout"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ---------------------------------------------------------------- tabs per folder
//
// Opening another folder closes the tabs of the one that was open and
// brings back the files that were open the last time the new folder was
// worked in. What is kept is only the list of files and which one was
// shown: text that was never saved stays where it is (its tab is not closed).

// FolderMem is what was open in a folder.
type FolderMem struct {
	Files []string `json:"files,omitempty"`
	Cur   string   `json:"cur,omitempty"`
	At    int64    `json:"at"` // when it was last worked in (Unix seconds)
}

const (
	maxFolderMem   = 40 // folders remembered; the least recent go first
	maxFolderFiles = 20 // files brought back at once
)

func folderKey(dir string) string { return strings.ToLower(filepath.Clean(dir)) }

// rememberFolder keeps the files open in the current folder.
func (u *UI) rememberFolder() {
	g := &u.gen
	if g.root == "" || u.S == nil {
		return
	}
	m := &FolderMem{At: time.Now().Unix()}
	for i, t := range g.tabs {
		if t.path == "" || t.diff != nil || !inside(t.path, g.root) {
			continue
		}
		if len(m.Files) < maxFolderFiles {
			m.Files = append(m.Files, t.path)
		}
		if i == g.cur {
			m.Cur = t.path
		}
	}
	if u.S.Folders == nil {
		u.S.Folders = map[string]*FolderMem{}
	}
	u.S.Folders[folderKey(g.root)] = m
	if len(u.S.Folders) > maxFolderMem {
		keys := make([]string, 0, len(u.S.Folders))
		for k := range u.S.Folders {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return u.S.Folders[keys[i]].At > u.S.Folders[keys[j]].At })
		for _, k := range keys[maxFolderMem:] {
			delete(u.S.Folders, k)
		}
	}
}

// setRoot opens dir as the tree's folder: the tabs of the old folder are
// closed and the ones of dir come back.
func (u *UI) setRoot(dir string) {
	g := &u.gen
	dir = filepath.Clean(dir)
	if strings.EqualFold(g.root, dir) {
		u.setRootOnly(dir)
		return
	}
	u.rememberFolder()
	kept := u.closeCleanTabs()
	u.setRootOnly(dir)
	n := u.reopenFolder(dir)
	msg := "フォルダを開きました: " + dir
	if n > 0 {
		msg += "（前回のタブ " + strconv.Itoa(n) + " 個を開きました）"
	}
	if kept > 0 {
		msg += "。保存していない " + strconv.Itoa(kept) + " 個のタブは残しました"
	}
	u.status(msg, msgNormal)
}

// closeCleanTabs closes every tab that has nothing unsaved and tells how
// many were left.
func (u *UI) closeCleanTabs() (kept int) {
	g := &u.gen
	for i := len(g.tabs) - 1; i >= 0; i-- {
		if g.tabs[i].dirty() {
			kept++
			continue
		}
		u.closeTab(i)
	}
	return kept
}

// reopenFolder opens the files that were open in dir last time, the one
// that was shown last, and tells how many it opened.
func (u *UI) reopenFolder(dir string) int {
	m := u.S.Folders[folderKey(dir)]
	if m == nil {
		return 0
	}
	n := 0
	for _, f := range m.Files {
		if fi, err := os.Stat(f); err == nil && !fi.IsDir() {
			u.openPath(f)
			n++
		}
	}
	if m.Cur != "" {
		if _, err := os.Stat(m.Cur); err == nil {
			u.openPath(m.Cur)
		}
	}
	return n
}

// setRootOnly is the change of folder alone, with the tabs left as they are.
func (u *UI) setRootOnly(dir string) {
	g := &u.gen
	g.root = filepath.Clean(dir)
	g.extra = nil // opening a folder replaces the workspace
	g.children = map[string][]fnode{}
	g.expanded = map[string]bool{}
	g.treeList.Position = layout.Position{}
	u.stateDirty = true
	u.status("フォルダを開きました: "+g.root, msgNormal)
}
