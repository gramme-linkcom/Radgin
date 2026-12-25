package main

import (
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"gioui.org/layout"
	"gioui.org/op/paint"

	"radgin/editor"
	"radgin/theme"
)

// ---------------------------------------------------------------- where a drop in the tree goes
//
// While files are dragged over the tree (from the tree itself or from another
// program) the place they would go to is shown: a folder's row is lit, and
// the rows in it are tinted. For the opened folder itself, which has no row
// (or a workspace's folder), the files appear faintly among its files, where
// they would be.

type dropMark struct {
	dir   string  // the folder the files would go into; "" when there is none
	items []fnode // what would go there
	below bool    // the pointer is below the rows
}

// Rows that stand for no file have a path starting with a NUL: the name box
// (inlinePath) and the faint rows of a drop.
const dropPath = "\x00drop"

func (n fnode) unreal() bool { return strings.HasPrefix(n.path, "\x00") }

// at most this many faint rows; the last one then says how many more
const dropRowsMost = 5

// treeRowAt is the row at y in the list, as last drawn.
func (u *UI) treeRowAt(y int) (fnode, bool) {
	g := &u.gen
	if i := g.listFirst + (y+g.listOffset)/max(g.rowH, 1); y >= 0 && i >= 0 && i < len(g.shownRows) {
		return g.shownRows[i], true
	}
	return fnode{}, false
}

// movable is what of the dragged row (and the rows chosen with it) would go
// into dir: not what is there already, nor a folder into itself.
func (u *UI) movable(from fnode, dir string) []fnode {
	if dir == "" {
		return nil
	}
	var out []fnode
	for _, c := range u.chosen(from) {
		if !strings.EqualFold(filepath.Dir(c.path), dir) && !inside(dir, c.path) {
			out = append(out, c)
		}
	}
	return out
}

// onDragOver: files from another program are over the window at x, y; no
// paths when they left it. Runs on any goroutine.
func (u *UI) onDragOver(paths []string, x, y int) {
	u.post(func() { u.markDragOver(paths, x, y) })
}

func (u *UI) markDragOver(paths []string, x, y int) {
	m := &u.gen.menu
	m.drop = dropMark{}
	if len(paths) > 0 && u.mode == modeGen && !(len(paths) == 1 && strings.EqualFold(filepath.Ext(paths[0]), ".rep")) {
		if dir, ok := u.dropTarget(x, y); ok {
			if len(m.extPaths) == 0 || &m.extPaths[0] != &paths[0] { // another drag
				m.extPaths, m.extItems = paths, nil
				for i, p := range paths {
					n := fnode{path: p, name: filepath.Base(p)}
					if i < dropRowsMost { // only these are drawn
						fi, err := os.Stat(p)
						n.dir = err == nil && fi.IsDir()
					}
					m.extItems = append(m.extItems, n)
				}
			}
			_, onRow := u.treeRowAt(y - u.gen.listTop)
			m.drop = dropMark{dir: dir, items: m.extItems, below: !onRow}
		}
	}
	if len(paths) == 0 {
		m.extPaths, m.extItems = nil, nil
	}
}

// dropRows puts the faint rows into the tree's rows when the files would go
// into the opened folder (or a workspace's folder that is open).
//
// They go among the folder's own files, never above its folders: every row
// from there on means that same folder, so the rows moving down under the
// pointer cannot change where the drop goes (they would flicker).
func (u *UI) dropRows(rows []fnode) []fnode {
	g := &u.gen
	d := &g.menu.drop
	if d.dir != "" {
		g.menu.dropDir = d.dir
	}
	if d.dir == "" || len(d.items) == 0 {
		return rows
	}
	at, end, depth := 0, len(rows), 0
	if u.multiRoot() {
		i := slices.IndexFunc(rows, func(n fnode) bool { return n.root && strings.EqualFold(n.path, d.dir) })
		if i < 0 || d.below || !g.expanded[rows[i].path] {
			return rows
		}
		at, depth = i+1, 1
		for end = at; end < len(rows) && rows[end].depth >= depth; end++ {
		}
	} else if !strings.EqualFold(d.dir, g.root) {
		return rows
	}
	for at < end && (rows[at].depth > depth || rows[at].dir) {
		at++
	}
	first := at                    // the folder's first file
	items := slices.Clone(d.items) // folders first, as everywhere
	slices.SortStableFunc(items, func(a, b fnode) int {
		switch {
		case a.dir == b.dir:
			return 0
		case a.dir:
			return -1
		}
		return 1
	})
	if !items[0].dir {
		name := strings.ToLower(items[0].name)
		for at < end && strings.ToLower(rows[at].name) < name {
			at++
		}
	}
	var ghosts []fnode
	for i, n := range items {
		if i == dropRowsMost-1 && len(items) > dropRowsMost {
			ghosts = append(ghosts, fnode{path: dropPath + "+", name: fmt.Sprintf(tr("…ほか %d 個"), len(items)-i), depth: depth})
			break
		}
		ghosts = append(ghosts, fnode{path: dropPath + strconv.Itoa(i), name: n.name, dir: n.dir, depth: depth})
	}
	// in a long list: where it can be seen
	if vis := g.listH / max(g.rowH, 1); vis > 0 {
		top := g.listFirst
		if g.listFirst > 0 || g.listOffset > 0 {
			top += 1 + depth
		}
		at = max(first, min(max(at, top), max(g.listFirst+vis-len(ghosts), top)))
		at = min(at, end)
	}
	return slices.Insert(slices.Clone(rows), at, ghosts...)
}

func amberTint(a uint8) color.NRGBA {
	c := theme.Amber
	c.A = a
	return c
}

// dropWhole reports whether the drop goes into the only opened folder: the
// whole list stands for it.
func (u *UI) dropWhole() bool {
	d := u.gen.menu.drop.dir
	return d != "" && !u.multiRoot() && strings.EqualFold(d, u.gen.root)
}

// dropRowMark lights row n, sz large, when the files would go into it or
// into a folder it is in.
func (u *UI) dropRowMark(gtx layout.Context, n fnode, sz image.Point) {
	d := &u.gen.menu.drop
	r := image.Rectangle{Max: sz}
	switch {
	case d.dir == "":
	case n.unreal():
		theme.Fill(gtx, r, amberTint(0x24))
	case n.dir && strings.EqualFold(n.path, d.dir):
		theme.Fill(gtx, r, amberTint(0x48))
		theme.StrokeRound(gtx, r, 0, float32(gtx.Dp(1)), theme.Amber)
	case !u.dropWhole() && inside(n.path, d.dir):
		theme.Fill(gtx, r, amberTint(0x16))
	}
}

// dropGhostRow draws the content of a faint row.
func (u *UI) dropGhostRow(gtx layout.Context, n fnode, sz image.Point) {
	defer paint.PushOpacity(gtx.Ops, 0.55).Pop()
	x, nameX := treeX(gtx, n)
	if n.dir {
		drawChevron(gtx, x, sz.Y, false)
	} else if n.path != dropPath+"+" {
		u.drawFileIcon(gtx, x, sz.Y, n.name, editor.LangFor(n.name))
	}
	name := func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg, n.name)
	}
	d := theme.Measure(gtx, name)
	theme.At(gtx, nameX, (sz.Y-d.Size.Y)/2, name)
}
