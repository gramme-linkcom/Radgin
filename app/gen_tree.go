package main

import (
	"fmt"
	"image"
	"image/color"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/widget"
	"radgin/editor"
	"radgin/theme"
)

// ---------------------------------------------------------------- tree menu
//
// A right click on the folder tree opens a menu for that row (or for the
// root folder, below the rows).

type treeMenu struct {
	open  bool
	at    image.Point // where it was opened, in the list area
	node  fnode       // the row; path "" means the root folder
	away  int
	click int // tag for right clicks on the list
	keys  int // focus tag of the tree (arrow keys, F2, Delete)
	drag  dragState

	// the name box drawn in the tree for a new file or folder, or a rename
	inline *inlineName

	bOpen, bNewFile, bNewDir, bRename, bDelete, bCopyPath, bReveal widget.Clickable
	bCut, bCopy, bPaste, bRelPath                                  widget.Clickable
	bRemoveRoot, bAddRoot                                          widget.Clickable

	// files and folders copied or cut in the tree, for pasting into another folder
	clipPaths []string
	clipCut   bool

	lastEmpty time.Time // the last press below the rows (a double click there makes a file)
}

// treeMenuInput registers the list area for right clicks; called after the
// rows are laid out, so left clicks still reach them.
func (u *UI) treeMenuInput(gtx layout.Context, size image.Point) {
	g := &u.gen
	m := &g.menu
	rowAt := func(y float32) (fnode, bool) {
		if i := g.listFirst + (int(y)+g.listOffset)/max(g.rowH, 1); i >= 0 && i < len(g.shownRows) {
			return g.shownRows[i], true
		}
		return fnode{}, false
	}
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &m.click, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
		if !ok {
			break
		}
		pe, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		// the rows were already drawn this frame: draw again so the change shows now
		gtx.Execute(op.InvalidateCmd{})
		switch pe.Kind {
		case pointer.Press:
			if pe.Buttons == pointer.ButtonPrimary {
				// any press in the tree gives it the keys back: Delete, F2 and the
				// arrows act on the row chosen last (it stays chosen)
				if m.inline == nil {
					gtx.Execute(key.FocusCmd{Tag: &m.keys})
				}
				n, ok := rowAt(pe.Position.Y)
				if !ok && g.root != "" && m.inline == nil { // below the rows: a double click makes a new file
					if time.Since(m.lastEmpty) < 450*time.Millisecond {
						m.lastEmpty = time.Time{}
						g.selSet = nil
						u.askNewEntry(g.root, false)
					} else {
						m.lastEmpty = time.Now()
					}
				}
				m.drag = dragState{from: n, on: ok && n.path != inlinePath, start: pe.Position}
				continue
			}
			if pe.Buttons != pointer.ButtonSecondary {
				continue
			}
			m.open, m.at = true, image.Pt(int(pe.Position.X), int(pe.Position.Y))
			m.node, _ = rowAt(pe.Position.Y)
			if m.node.path == inlinePath {
				m.node = fnode{}
			}
			if !g.selSet[m.node.path] {
				g.selSet = nil
			}
			g.sel = m.node.path
		case pointer.Drag:
			d := &m.drag
			if !d.on {
				continue
			}
			if v := pe.Position.Sub(d.start); !d.moving && v.X*v.X+v.Y*v.Y > float32(gtx.Dp(6)*gtx.Dp(6)) {
				d.moving = true
				// keep the release coming here even when it is over the editor
				gtx.Execute(pointer.GrabCmd{Tag: &m.click, ID: pe.PointerID})
			}
			d.pos = pe.Position
			if d.moving && !d.out && u.hwnd != 0 && cursorOutside(u.hwnd) {
				// left the window: hand the file to the system drag, as Explorer does
				d.out = true
				hwnd, path := u.hwnd, d.from.path
				go u.w.Run(func() { dragFilesOut(hwnd, []string{path}) })
				continue
			}
			if d.moving {
				d.over = u.dragDir(rowAt(pe.Position.Y))
				if pe.Position.X >= float32(size.X) {
					d.over = ""
				}
			}
		case pointer.Release, pointer.Cancel:
			d := m.drag
			m.drag = dragState{}
			if pe.Kind == pointer.Cancel || !d.moving || d.out {
				continue
			}
			if u.dropOnTerminal([]string{d.from.path}, int(pe.Position.X)+g.treeLeft, int(pe.Position.Y)+g.listTop) {
				continue
			}
			if pe.Position.X >= float32(size.X) {
				// dropped on the editor side: open it there
				if !d.from.dir {
					u.openPath(d.from.path)
				}
				continue
			}
			dir := u.dragDir(rowAt(pe.Position.Y))
			var paths []string
			for _, c := range u.chosen(d.from) {
				if dir != "" && !strings.EqualFold(filepath.Dir(c.path), dir) && !inside(dir, c.path) {
					paths = append(paths, c.path)
				}
			}
			if len(paths) == 0 {
				continue
			}
			copy := pe.Modifiers.Contain(key.ModCtrl)
			verb := tr("移動")
			if copy {
				verb = tr("コピー")
			}
			what := fmt.Sprintf(tr("「%s」"), filepath.Base(paths[0]))
			if len(paths) > 1 {
				what = fmt.Sprintf(tr("%d 個の項目"), len(paths))
			}
			u.askConfirm(fmt.Sprintf(tr("%sを「%s」に%sしますか？"), what, filepath.Base(dir), verb), func() {
				u.copyInto(paths, dir, !copy)
				u.gen.expanded[dir] = true
				u.gen.selSet = nil
			})
		}
	}
	if d := &m.drag; d.moving && !d.out {
		u.dragGhost(gtx, d)
	}
	u.treeKeys(gtx)
	st := clip.Rect{Max: size}.Push(gtx.Ops)
	pr := pointer.PassOp{}.Push(gtx.Ops)
	event.Op(gtx.Ops, &m.click)
	event.Op(gtx.Ops, &m.keys)
	pr.Pop()
	st.Pop()
}

// treeMenuLayout handles the menu's choices and draws it when open.
func (u *UI) treeMenuLayout(gtx layout.Context, size image.Point) {
	g := &u.gen
	m := &g.menu
	n := m.node
	dir := g.root // where new files go
	if n.path != "" {
		dir = n.path
		if !n.dir {
			dir = filepath.Dir(n.path)
		}
	}
	act := func(c *widget.Clickable, f func()) {
		if c.Clicked(gtx) {
			m.open = false
			f()
			gtx.Execute(op.InvalidateCmd{})
		}
	}
	act(&m.bOpen, func() { u.openPath(n.path) })
	act(&m.bRemoveRoot, func() { u.removeRoot(n.path) })
	act(&m.bAddRoot, u.genAddFolder)
	act(&m.bNewFile, func() { u.askNewEntry(dir, false) })
	act(&m.bNewDir, func() { u.askNewEntry(dir, true) })
	act(&m.bRename, func() { u.askRename(n) })
	act(&m.bDelete, func() { u.askDelete(n) })
	act(&m.bCopyPath, func() { u.copyPathOf(gtx, n, false) })
	act(&m.bRelPath, func() { u.copyPathOf(gtx, n, true) })
	act(&m.bCut, func() { u.treeClip(n, true) })
	act(&m.bCopy, func() { u.treeClip(n, false) })
	act(&m.bPaste, func() { u.treePaste(dir) })
	act(&m.bReveal, func() {
		p := n.path
		if p == "" {
			p = g.root
		}
		revealInExplorer(p)
	})
	closeOnAway(gtx, &m.away, &m.open)
	if !m.open {
		return
	}
	var items []menuItem
	if n.path != "" && !n.dir {
		items = append(items, menuItem{c: &m.bOpen, text: tr("開く"), kbd: "Enter"})
	}
	items = append(items,
		menuItem{c: &m.bNewFile, text: tr("新しいファイル…"), sep: len(items) > 0},
		menuItem{c: &m.bNewDir, text: tr("新しいフォルダ…")},
		menuItem{c: &m.bReveal, text: tr("エクスプローラーで表示"), kbd: "Shift+Alt+R", sep: true},
	)
	if n.root {
		items = append(items, menuItem{c: &m.bRemoveRoot, text: tr("ワークスペースからフォルダーを削除"), sep: true})
	}
	items = append(items, menuItem{c: &m.bAddRoot, text: tr("ワークスペースにフォルダーを追加…"), sep: !n.root})
	if n.path != "" && !n.root {
		items = append(items,
			menuItem{c: &m.bCut, text: tr("切り取り"), kbd: "Ctrl+X", sep: true},
			menuItem{c: &m.bCopy, text: tr("コピー"), kbd: "Ctrl+C"},
		)
	}
	if len(m.clipPaths) > 0 {
		items = append(items, menuItem{c: &m.bPaste, text: tr("貼り付け"), kbd: "Ctrl+V", sep: n.path == ""})
	}
	items = append(items,
		menuItem{c: &m.bCopyPath, text: tr("パスのコピー"), kbd: "Shift+Alt+C", sep: true},
		menuItem{c: &m.bRelPath, text: tr("相対パスをコピー")},
	)
	if n.path != "" && !n.root {
		items = append(items,
			menuItem{c: &m.bRename, text: tr("名前の変更…"), kbd: "F2", sep: true},
			menuItem{c: &m.bDelete, text: tr("削除"), kbd: "Delete"},
		)
	}
	// keep it inside the panel
	w := gtx.Dp(260)
	h := gtx.Dp(8) + len(items)*gtx.Dp(30)
	for _, it := range items {
		if it.sep {
			h += gtx.Dp(9)
		}
	}
	x := min(m.at.X, max(0, size.X-w))
	y := m.at.Y
	if y+h > size.Y {
		y = max(0, y-h)
	}
	off := op.Offset(image.Pt(x, y-gtx.Dp(4))).Push(gtx.Ops)
	u.dropdown(gtx, layout.Dimensions{}, &m.away, w, items)
	off.Pop()
}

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

// treeActivate does what a click on a row does: a folder opens or closes,
// a file opens.
func (u *UI) treeActivate(n fnode) {
	g := &u.gen
	if !n.dir {
		u.openPath(n.path)
		return
	}
	g.expanded[n.path] = !g.expanded[n.path]
	if g.expanded[n.path] {
		delete(g.children, n.path) // read it again when opened
	}
	u.stateDirty = true
}

// treeKeys moves the selection with the keys, as VS Code's explorer does.
func (u *UI) treeKeys(gtx layout.Context) {
	g := &u.gen
	m := &g.menu
	for {
		ev, ok := gtx.Event(
			// without this the tree cannot hold the keys: Gio drops the focus
			// of a tag that has no FocusFilter at the end of the frame
			key.FocusFilter{Target: &m.keys},
			key.Filter{Focus: &m.keys, Name: key.NameUpArrow},
			key.Filter{Focus: &m.keys, Name: key.NameDownArrow},
			key.Filter{Focus: &m.keys, Name: key.NameLeftArrow},
			key.Filter{Focus: &m.keys, Name: key.NameRightArrow},
			key.Filter{Focus: &m.keys, Name: key.NameHome},
			key.Filter{Focus: &m.keys, Name: key.NameEnd},
			key.Filter{Focus: &m.keys, Name: key.NameReturn},
			key.Filter{Focus: &m.keys, Name: key.NameEnter},
			key.Filter{Focus: &m.keys, Name: key.NameSpace},
			key.Filter{Focus: &m.keys, Name: key.NameF2},
			key.Filter{Focus: &m.keys, Name: key.NameDeleteForward},
			key.Filter{Focus: &m.keys, Name: "C", Required: key.ModShift | key.ModAlt},
			key.Filter{Focus: &m.keys, Name: "R", Required: key.ModShift | key.ModAlt},
			key.Filter{Focus: &m.keys, Name: "C", Required: key.ModShortcut},
			key.Filter{Focus: &m.keys, Name: "X", Required: key.ModShortcut},
			key.Filter{Focus: &m.keys, Name: "V", Required: key.ModShortcut},
		)
		if !ok {
			break
		}
		ke, ok := ev.(key.Event)
		if !ok || ke.State != key.Press {
			continue
		}
		gtx.Execute(op.InvalidateCmd{}) // the rows were already drawn this frame
		rows := g.shownRows
		if len(rows) == 0 {
			continue
		}
		i := slices.IndexFunc(rows, func(n fnode) bool { return n.path == g.sel })
		sel := func(j int) {
			j = min(max(j, 0), len(rows)-1)
			g.sel = rows[j].path
			// keep it in view
			vis := max(1, g.listH/max(g.rowH, 1))
			if j < g.treeList.Position.First {
				g.treeList.Position.First, g.treeList.Position.Offset = j, 0
			} else if j >= g.treeList.Position.First+vis-1 {
				g.treeList.Position.First, g.treeList.Position.Offset = j-vis+2, 0
			}
		}
		if i < 0 {
			sel(0)
			continue
		}
		n := rows[i]
		switch ke.Name {
		case key.NameUpArrow:
			sel(i - 1)
		case key.NameDownArrow:
			sel(i + 1)
		case key.NameHome:
			sel(0)
		case key.NameEnd:
			sel(len(rows) - 1)
		case key.NameLeftArrow:
			if n.dir && g.expanded[n.path] {
				g.expanded[n.path] = false
				u.stateDirty = true
			} else if j := slices.IndexFunc(rows, func(r fnode) bool { return r.path == filepath.Dir(n.path) }); j >= 0 {
				sel(j)
			}
		case key.NameRightArrow:
			if n.dir && !g.expanded[n.path] {
				u.treeActivate(n)
			} else if n.dir && i+1 < len(rows) && rows[i+1].depth > n.depth {
				sel(i + 1)
			}
		case key.NameReturn, key.NameEnter, key.NameSpace:
			u.treeActivate(n)
		case key.NameF2:
			u.askRename(n)
		case key.NameDeleteForward:
			u.askDelete(n)
		case "C":
			if ke.Modifiers.Contain(key.ModAlt) {
				u.copyPathOf(gtx, n, false)
			} else {
				u.treeClip(n, false)
			}
		case "X":
			u.treeClip(n, true)
		case "V":
			dir := n.path
			if !n.dir {
				dir = filepath.Dir(n.path)
			}
			u.treePaste(dir)
		case "R":
			revealInExplorer(n.path)
		}
	}
}

// ---------------------------------------------------------------- dragging and naming in the tree

type dragState struct {
	from   fnode
	on     bool      // pressed on a row
	moving bool      // moved far enough to be a drag
	out    bool      // handed to the system drag (left the window)
	pos    f32.Point // where the pointer is now
	start  f32.Point
	over   string // the folder it would go into
}

// dragDir is the folder a row stands for when something is dropped on it.
func (u *UI) dragDir(n fnode, ok bool) string {
	switch {
	case !ok || n.path == inlinePath:
		return u.gen.root
	case n.dir:
		return n.path
	}
	return filepath.Dir(n.path)
}

// inlinePath marks the row of a new file or folder's name box.
const inlinePath = "\x00new"

type inlineName struct {
	dir     string
	folder  bool
	rename  string // the path being renamed ("" for a new entry)
	ed      widget.Editor
	focused bool
	done    func(string)
}

func (u *UI) startInline(in *inlineName, initial string, done func(string)) {
	in.ed.SingleLine, in.ed.Submit = true, true
	in.ed.SetText(initial)
	// select the name without its extension, as VS Code does
	end := len([]rune(strings.TrimSuffix(initial, filepath.Ext(initial))))
	if end == 0 {
		end = len([]rune(initial))
	}
	in.ed.SetCaret(end, 0)
	in.done = func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || name == initial {
			return
		}
		if strings.ContainsAny(name, `\/:*?"<>|`) {
			u.status(tr("その名前は使えません"), msgBad)
			return
		}
		done(name)
	}
	if in.dir != u.gen.root || u.multiRoot() {
		u.gen.expanded[in.dir] = true
	}
	u.gen.menu.inline = in
}

// inlineRows puts the name box's row into the tree rows.
func (u *UI) inlineRows(rows []fnode) []fnode {
	in := u.gen.menu.inline
	if in == nil || in.rename != "" {
		return rows
	}
	at, depth := 0, 0
	// in a workspace every folder, the first too, is a row: the box goes under it
	if in.dir != u.gen.root || u.multiRoot() {
		i := slices.IndexFunc(rows, func(n fnode) bool { return n.path == in.dir })
		if i < 0 {
			return rows
		}
		at, depth = i+1, rows[i].depth+1
	}
	// new folders go above the folders, new files above the files
	for at < len(rows) && rows[at].depth >= depth && (rows[at].depth > depth || rows[at].dir && !in.folder) {
		at++
	}
	return slices.Insert(rows, at, fnode{path: inlinePath, name: "", dir: in.folder, depth: depth})
}

// inlineField draws the name box at x in a row and ends it on Enter
// (keep), Escape or a click elsewhere (keep, as VS Code does).
func (u *UI) inlineField(gtx layout.Context, x int, sz image.Point) {
	m := &u.gen.menu
	in := m.inline
	end := func(keep bool) {
		m.inline = nil
		gtx.Execute(key.FocusCmd{Tag: &m.keys})
		if keep {
			in.done(in.ed.Text())
		}
	}
	if _, sub := editorChanged(gtx, &in.ed); sub {
		end(true)
		return
	}
	for {
		ev, ok := gtx.Event(key.Filter{Focus: &in.ed, Name: key.NameEscape})
		if !ok {
			break
		}
		if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
			end(false)
			return
		}
	}
	if !in.focused {
		in.focused = true
		gtx.Execute(key.FocusCmd{Tag: &in.ed})
	} else if !gtx.Focused(&in.ed) {
		end(true)
		return
	}
	theme.At(gtx, x, 0, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints = layout.Exact(image.Pt(max(sz.X-x-gtx.Dp(4), gtx.Dp(40)), sz.Y))
		r := image.Rectangle{Max: gtx.Constraints.Max}
		theme.Fill(gtx, r, theme.Bg0)
		theme.StrokeRound(gtx, r, 0, 1, theme.Amber)
		return layout.Inset{Left: 4, Top: 3}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return u.field(gtx, &in.ed, fieldOpt{flat: true, size: 12.5, padX: 0.1, padY: 0.1})
		})
	})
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

// dragGhost draws the dragged entry under the pointer, with a hint of what
// the drop will do.
func (u *UI) dragGhost(gtx layout.Context, d *dragState) {
	m := op.Record(gtx.Ops)
	// the rows under the pointer would keep the hand cursor: cover the whole
	// window with an arrow while dragging (events still pass through)
	big := clip.Rect(image.Rect(-1<<14, -1<<14, 1<<14, 1<<14)).Push(gtx.Ops)
	pass := pointer.PassOp{}.Push(gtx.Ops)
	pointer.CursorDefault.Add(gtx.Ops)
	pass.Pop()
	big.Pop()
	hint := ""
	switch {
	case d.over != "":
		hint = "  → " + filepath.Base(d.over)
	case int(d.pos.X) >= gtx.Constraints.Max.X && !d.from.dir:
		hint = tr("  → エディターで開く")
	}
	txt := d.from.name + hint
	tw := func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg, txt)
	}
	gtx.Constraints.Min = image.Point{}
	gtx.Constraints.Max.X = gtx.Dp(500)
	td := theme.Measure(gtx, tw)
	h := max(td.Size.Y, gtx.Dp(16)) + gtx.Dp(8)
	w := td.Size.X + gtx.Dp(34)
	x, y := int(d.pos.X)+gtx.Dp(12), int(d.pos.Y)+gtx.Dp(10)
	t := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
	r := image.Rect(0, 0, w, h)
	theme.FillRound(gtx, r, gtx.Dp(4), color.NRGBA{R: 0x2e, G: 0x2d, B: 0x29, A: 0xe8})
	theme.StrokeRound(gtx, r, gtx.Dp(4), 1, theme.Amber)
	if d.from.dir {
		drawChevron(gtx, gtx.Dp(6), h, false)
	} else {
		u.drawFileIcon(gtx, gtx.Dp(6), h, d.from.name, editor.LangFor(d.from.name))
	}
	theme.At(gtx, gtx.Dp(26), (h-td.Size.Y)/2, tw)
	t.Pop()
	op.Defer(gtx.Ops, m.Stop())
}
