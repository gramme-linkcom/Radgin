package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ---------------------------------------------------------------- drag and drop
//
// Files dropped from Explorer: onto the folder tree they are copied or moved
// into the folder under the pointer (asked each time); anywhere else files
// open in tabs and a folder opens as the tree's folder. In the competitive-
// programming mode one file opens as the code.

// onDrop runs on any goroutine.
func (u *UI) onDrop(paths []string, x, y int) {
	u.post(func() { u.handleDrop(paths, x, y) })
}

func (u *UI) handleDrop(paths []string, x, y int) {
	if u.rgxDrop(paths) { // an extension pack: the install prompt (or "disabled")
		return
	}
	if u.mode == modeCP {
		if len(paths) == 1 {
			if fi, err := os.Stat(paths[0]); err == nil && !fi.IsDir() {
				u.openCPPath(paths[0])
				return
			}
		}
		u.setMode(modeGen)
		u.dropOpen(paths)
		return
	}
	if u.dropOnTerminal(paths, x, y) {
		return
	}
	if dir, ok := u.dropTarget(x, y); ok {
		u.askDropCopy(paths, dir)
		return
	}
	u.dropOpen(paths)
}

// dropOpen opens files in tabs; a folder becomes the tree's folder.
func (u *UI) dropOpen(paths []string) {
	for _, p := range paths {
		fi, err := os.Stat(p)
		switch {
		case err != nil:
			u.status(err.Error(), msgBad)
		case fi.IsDir():
			u.setRoot(p)
		default:
			u.openPath(p)
		}
	}
}

// dropTarget is the folder of the tree row at window point (x, y), or the
// tree's root below the rows. ok is false outside the tree.
func (u *UI) dropTarget(x, y int) (string, bool) {
	g := &u.gen
	x -= g.treeLeft
	if g.root == "" || g.sideHidden || g.sideView != sideExplorer || x < 0 || x >= g.treeShown || y < g.listTop || g.rowH <= 0 {
		return "", false
	}
	i := g.listFirst + (y-g.listTop+g.listOffset)/g.rowH
	if i < 0 || i >= len(g.shownRows) {
		return g.root, true
	}
	n := g.shownRows[i]
	if n.dir {
		return n.path, true
	}
	return filepath.Dir(n.path), true
}

func (u *UI) askDropCopy(paths []string, dir string) {
	what := filepath.Base(paths[0])
	if len(paths) > 1 {
		what = fmt.Sprintf(tr("%s ほか %d 個"), what, len(paths)-1)
	}
	msg := fmt.Sprintf(tr("「%s」を「%s」に入れます。"), what, filepath.Base(dir))
	c := &confirmDlg{msg: msg, yesText: tr("コピー"), altText: tr("移動")}
	c.yes = func() { u.copyInto(paths, dir, false) }
	c.alt = func() { u.copyInto(paths, dir, true) }
	u.confirm = c
}

// copyInto copies (or moves) paths into dir, in the background. A name that
// is taken gets " (2)" and so on.
func (u *UI) copyInto(paths []string, dir string, move bool) {
	verb := tr("コピー")
	if move {
		verb = tr("移動")
	}
	u.status(trf("%sしています…", verb), msgNormal)
	go func() {
		done, failed := 0, error(nil)
		var moved [][2]string
		for _, src := range paths {
			src = filepath.Clean(src)
			if move && strings.EqualFold(filepath.Dir(src), filepath.Clean(dir)) {
				continue // already there
			}
			if inside(dir, src) {
				failed = fmt.Errorf(tr("「%s」を自分の中には入れられません"), filepath.Base(src))
				continue
			}
			dst := freeName(filepath.Join(dir, filepath.Base(src)))
			var err error
			if move {
				if err = os.Rename(src, dst); err != nil {
					// another drive: copy, then remove the original
					if err = copyPath(src, dst); err == nil {
						err = os.RemoveAll(src)
					}
				}
				if err == nil {
					moved = append(moved, [2]string{src, dst})
				}
			} else {
				err = copyPath(src, dst)
			}
			if err != nil {
				failed = err
				continue
			}
			done++
		}
		u.post(func() {
			for _, m := range moved {
				u.pathMoved(m[0], m[1])
			}
			u.gen.children = map[string][]fnode{} // read the tree again
			u.gen.expanded[dir] = true
			switch {
			case failed != nil:
				u.status(fmt.Sprintf(tr("%d 個を%sしました。失敗: %v"), done, verb, failed), msgBad)
			default:
				u.status(fmt.Sprintf(tr("%d 個を%sしました"), done, verb), msgNormal)
			}
		})
	}()
}

// pathMoved points open tabs at a moved file (or at files in a moved folder).
func (u *UI) pathMoved(from, to string) {
	for _, t := range u.gen.tabs {
		switch {
		case t.path == "":
		case strings.EqualFold(t.path, from):
			t.path = to
		case inside(t.path, from):
			t.path = filepath.Join(to, t.path[len(from):])
		}
	}
	u.stateDirty = true
}

// inside reports whether p is dir itself or lies within it.
func inside(p, dir string) bool {
	p, dir = strings.ToLower(filepath.Clean(p)), strings.ToLower(filepath.Clean(dir))
	return p == dir || strings.HasPrefix(p, dir+string(filepath.Separator))
}

func freeName(p string) string {
	if _, err := os.Lstat(p); errors.Is(err, os.ErrNotExist) {
		return p
	}
	ext := filepath.Ext(p)
	base := strings.TrimSuffix(p, ext)
	for i := 2; ; i++ {
		q := fmt.Sprintf("%s (%d)%s", base, i, ext)
		if _, err := os.Lstat(q); errors.Is(err, os.ErrNotExist) {
			return q
		}
	}
}

// copyPath copies a file or a whole folder.
func copyPath(src, dst string) error {
	fi, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		if err := os.MkdirAll(dst, 0o755); err != nil {
			return err
		}
		ents, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, e := range ents {
			if err := copyPath(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
				return err
			}
		}
		return nil
	}
	if !fi.Mode().IsRegular() {
		return nil // links and devices are skipped
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fi.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chtimes(dst, fi.ModTime(), fi.ModTime())
}

// openCPPath opens a file as the competitive-programming mode's code.
func (u *UI) openCPPath(p string) {
	do := func() {
		b, err := os.ReadFile(p)
		if err != nil {
			u.status(err.Error(), msgBad)
			return
		}
		u.ed.SetText(string(b))
		u.S.Path, u.S.Dirty = p, false
		u.stateDirty = true
		u.status(tr("開きました: ")+p, msgNormal)
		u.ed.Focus()
	}
	if u.S.Dirty {
		u.askConfirm(tr("保存されていない変更があります。破棄して開きますか？"), do)
		return
	}
	do()
}
