package main

import (
	"image"

	"os"
	"path/filepath"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/gesture"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/widget"
	"radgin/editor"
	"radgin/theme"
)

// ---------------------------------------------------------------- layout

func (u *UI) genBody(gtx layout.Context) layout.Dimensions {
	u.gitMarks()
	g := &u.gen
	size := gtx.Constraints.Max
	// clamp only what is drawn: a small first frame must not shrink the saved width
	g.treeMin, g.treeMax = gtx.Dp(140), max(gtx.Dp(140), size.X/2)
	w := min(max(g.treeW, g.treeMin), g.treeMax)
	g.treeShown = w
	side := func(gtx layout.Context) layout.Dimensions {
		if g.sideHidden {
			return layout.Dimensions{}
		}
		gtx.Constraints = layout.Exact(image.Pt(w, size.Y))
		theme.Fill(gtx, image.Rectangle{Max: gtx.Constraints.Max}, theme.Bg2)
		return u.sidePanel(gtx)
	}
	splitter := func(gtx layout.Context) layout.Dimensions {
		if g.sideHidden {
			return layout.Dimensions{}
		}
		return u.treeSplitter(gtx)
	}
	if u.zen { // only the code
		if len(g.tabs) == 0 {
			return u.genWelcome(gtx)
		}
		return u.splitArea(gtx)
	}
	return layout.Flex{}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d := u.activityBar(gtx)
			g.treeLeft = d.Size.X // the body starts at the window's left edge
			return d
		}),
		layout.Rigid(side),
		layout.Rigid(splitter),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return u.withBottomPanel(gtx, func(gtx layout.Context) layout.Dimensions {
				if len(g.tabs) == 0 {
					return u.genWelcome(gtx)
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(u.tabStrip),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return hline(gtx, theme.Line) }),
					layout.Flexed(1, u.splitArea),
				)
			})
		}),
	)
}

func (u *UI) treeSplitter(gtx layout.Context) layout.Dimensions {
	g := &u.gen
	if w, ok := g.bar.Update(gtx, gesture.Horizontal, g.treeShown, false, g.treeMin, g.treeMax); ok {
		g.treeW = w
		u.stateDirty = true
	}
	return g.bar.Layout(gtx, gesture.Horizontal, gtx.Constraints.Max.Y, g.treeShown, false)
}

func (u *UI) treePanel(gtx layout.Context) layout.Dimensions {
	g := &u.gen
	if g.bRefresh.Clicked(gtx) {
		g.children = map[string][]fnode{}
	}
	u.watchTree()
	// new entries go where the selection is, as in VS Code
	selDir := func() string {
		if g.sel == "" {
			return g.root
		}
		if fi, err := os.Stat(g.sel); err == nil && fi.IsDir() {
			return g.sel
		}
		return filepath.Dir(g.sel)
	}
	if g.bHNewFile.Clicked(gtx) {
		u.askNewEntry(selDir(), false)
	}
	if g.bHNewDir.Clicked(gtx) {
		u.askNewEntry(selDir(), true)
	}
	if g.bCollapse.Clicked(gtx) {
		g.expanded = map[string]bool{}
		u.stateDirty = true
	}
	title := tr("フォルダなし")
	if u.multiRoot() {
		title = tr("ワークスペース")
	} else if g.root != "" {
		title = strings.ToUpper(filepath.Base(g.root))
		if title == "" || title == "." || title == string(filepath.Separator) {
			title = g.root
		}
	}
	header := func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: 12, Right: 4, Top: 6, Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, u.f.Shaper, u.f.UIBold, 11, theme.Fg3, title)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if g.root == "" {
						return layout.Dimensions{}
					}
					ib := func(c *widget.Clickable, ic theme.Icon) layout.FlexChild {
						return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return u.button(gtx, c, btnOpt{kind: bkIcon, icon: ic, h: 22, minW: 22, iconPx: 15, color: theme.Fg3})
						})
					}
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						ib(&g.bHNewFile, theme.IconNewFile), ib(&g.bHNewDir, theme.IconNewFolder),
						ib(&g.bRefresh, theme.IconRefresh), ib(&g.bCollapse, theme.IconCollapse))
				}),
			)
		})
	}
	if g.root == "" {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(header),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: 12, Right: 12, Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg3, tr("フォルダを開くと、ここにファイルの一覧が出ます。"))
						}),
						vspace(10),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return u.button(gtx, &g.bTFolder, btnOpt{kind: bkSolid, text: tr("フォルダを開く")})
						}),
					)
				})
			}),
		)
	}
	rows := u.dropRows(u.inlineRows(u.treeRows()))
	cur := ""
	if t := u.curTab(); t != nil {
		cur = t.path
	}
	rowH := gtx.Dp(24)
	g.rowH, g.shownRows = rowH, rows
	g.listFirst, g.listOffset = g.treeList.Position.First, g.treeList.Position.Offset
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d := header(gtx)
			g.listTop = u.bodyTop + d.Size.Y
			return d
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			size := gtx.Constraints.Max
			g.listH = size.Y
			defer u.treeMenuLayout(gtx, size)
			defer u.treeMenuInput(gtx, size)
			hovAny := false
			defer func() {
				if !hovAny {
					g.hovPath = ""
				}
			}()
			defer u.stickyRows(gtx, rows, rowH, size.X)
			if u.dropWhole() { // the opened folder itself: the whole list
				theme.Fill(gtx, image.Rectangle{Max: size}, amberTint(0x08))
				defer theme.StrokeRound(gtx, image.Rectangle{Max: size}.Inset(gtx.Dp(1)), 0, float32(gtx.Dp(1)), amberTint(0x90))
			}
			return g.treeList.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
				n := rows[i]
				b := g.rowBtns[n.path]
				if b == nil {
					b = new(widget.Clickable)
					g.rowBtns[n.path] = b
				}
				for {
					c, ok := b.Update(gtx)
					if !ok {
						break
					}
					if n.unreal() {
						continue
					}
					// this row and the ones above were drawn before the click was seen
					gtx.Execute(op.InvalidateCmd{})
					gtx.Execute(key.FocusCmd{Tag: &g.menu.keys})
					if u.treePick(n, c.Modifiers) {
						continue
					}
					g.selSet, g.sel = nil, n.path
					u.treeActivate(n)
					if !n.dir && c.NumClicks < 2 {
						u.keepTreeFocus()
					}
				}
				w := gtx.Constraints.Max.X
				sz := image.Pt(w, rowH)
				gtx.Constraints = layout.Exact(sz)
				return b.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					switch {
					case g.selSet[n.path] && n.path != g.sel:
						theme.Fill(gtx, image.Rectangle{Max: sz}, theme.RGB(0x3a3830))
					case n.path == g.sel && gtx.Focused(&g.menu.keys):
						theme.Fill(gtx, image.Rectangle{Max: sz}, theme.RGB(0x3a3830))
						theme.StrokeRound(gtx, image.Rectangle{Max: sz}, 0, 1, theme.Amber)
					case n.path == g.sel && n.dir: // chosen last; the keys are elsewhere now
						theme.Fill(gtx, image.Rectangle{Max: sz}, theme.RGB(0x2f2e2a))
					case !n.dir && strings.EqualFold(n.path, cur):
						theme.Fill(gtx, image.Rectangle{Max: sz}, theme.RGB(0x34322c))
					case b.Hovered():
						theme.Fill(gtx, image.Rectangle{Max: sz}, theme.RGB(0x2a2a2e))
					}
					if b.Hovered() && !n.unreal() {
						hovAny = true
						u.pathTip(gtx, n.path, rowH)
					}
					u.dropRowMark(gtx, n, sz)
					x, nameX := treeX(gtx, n)
					for d := 0; d < n.depth; d++ { // indent guides
						gx := gtx.Dp(15) + d*gtx.Dp(12)
						theme.Fill(gtx, image.Rect(gx, 0, gx+1, rowH), theme.RGB(0x33333a))
					}
					if strings.HasPrefix(n.path, dropPath) {
						u.dropGhostRow(gtx, n, sz)
						return layout.Dimensions{Size: sz}
					}
					if n.dir {
						drawChevron(gtx, x, rowH, g.expanded[n.path])
					} else {
						u.drawFileIcon(gtx, x, rowH, n.name, editor.LangFor(n.name))
					}
					if in := g.menu.inline; in != nil && (n.path == inlinePath || n.path == in.rename) {
						u.inlineField(gtx, nameX-gtx.Dp(2), sz)
						return layout.Dimensions{Size: sz}
					}
					col := theme.Fg2
					if n.dir {
						col = theme.Fg
					}
					d := theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions {
						return theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, col, n.name)
					})
					theme.At(gtx, nameX, (rowH-d.Size.Y)/2, func(gtx layout.Context) layout.Dimensions {
						return theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, col, n.name)
					})
					return layout.Dimensions{Size: sz}
				})
			})
		}),
	)
}

// treeX is where a tree row's chevron (folders) or icon (files) and its name
// go. As in VS Code, a file's icon sits in the chevron's column (centered
// on it) and its name starts where the folders' names do.
func treeX(gtx layout.Context, n fnode) (x, nameX int) {
	x = gtx.Dp(10) + n.depth*gtx.Dp(12)
	nameX = x + gtx.Dp(20)
	if !n.dir {
		x -= gtx.Dp(3) // the icon's box is 17dp wide, the chevron's column 11dp
	}
	return x, nameX
}

// drawChevron draws ▸ / ▾ for a folder row.
func drawChevron(gtx layout.Context, x, rowH int, open bool) {
	s := float32(gtx.Dp(4))
	cx, cy := float32(x)+float32(gtx.Dp(5)), float32(rowH)/2
	theme.StrokePath(gtx, theme.Fg3, float32(gtx.Dp(1))*1.3, func(p *clip.Path) {
		if open {
			p.MoveTo(f32.Pt(cx-s, cy-s/2))
			p.LineTo(f32.Pt(cx, cy+s/2))
			p.LineTo(f32.Pt(cx+s, cy-s/2))
		} else {
			p.MoveTo(f32.Pt(cx-s/2, cy-s))
			p.LineTo(f32.Pt(cx+s/2, cy))
			p.LineTo(f32.Pt(cx-s/2, cy+s))
		}
	})
}

func (u *UI) genWelcome(gtx layout.Context) layout.Dimensions {
	g := &u.gen
	size := gtx.Constraints.Max
	theme.Fill(gtx, image.Rectangle{Max: size}, theme.Bg0)
	keys := [][2]string{
		{tr("新しいファイル"), "Ctrl+N"},
		{tr("ファイルを開く"), "Ctrl+O"},
		{tr("フォルダを開く"), "Ctrl+Shift+O"},
		{tr("保存 / 名前を付けて保存"), "Ctrl+S / Ctrl+Shift+S"},
		{tr("タブを閉じる / 切り替え"), "Ctrl+W / Ctrl+Tab"},
		{tr("検索 / 置換"), "Ctrl+F / Ctrl+H"},
		{tr("競プロモードに戻る"), tr("左上のロゴ")},
	}
	// the names form a column as wide as the longest, plus a gap
	colW := 0
	for _, k := range keys {
		colW = max(colW, theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg3, k[0])
		}).Size.X)
	}
	colW += gtx.Dp(28)
	content := func(gtx layout.Context) layout.Dimensions {
		ch := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return logoSized(gtx, gtx.Dp(52)) }),
					hspace(14),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return theme.Label(gtx, u.f.Shaper, u.f.UIBold, 22, theme.Fg, "Radgin")
							}),
							vspace(4),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg3, tr("汎用モード  ·  v")+appVersion)
							}),
						)
					}),
				)
			}),
			vspace(28),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return u.button(gtx, &g.bWNew, btnOpt{kind: bkKey, text: tr("新しいファイル"), h: 32})
					}),
					hspace(8),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return u.button(gtx, &g.bWOpen, btnOpt{kind: bkKey, text: tr("ファイルを開く"), h: 32})
					}),
					hspace(8),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return u.button(gtx, &g.bWFolder, btnOpt{kind: bkSolid, text: tr("フォルダを開く"), h: 32})
					}),
				)
			}),
			vspace(32),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.UIBold, 11, theme.Fg4, tr("ショートカット"))
			}),
			vspace(6),
		}
		for _, k := range keys {
			k := k
			ch = append(ch, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: 4, Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							d := theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg3, k[0])
							d.Size.X = colW
							return d
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return theme.Label(gtx, u.f.Shaper, u.f.Mono, 12, theme.Fg2, k[1])
						}),
					)
				})
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, ch...)
	}
	// lay out once (the buttons must see their clicks), then centre it
	m := op.Record(gtx.Ops)
	gtx.Constraints.Min = image.Point{}
	d := content(gtx)
	call := m.Stop()
	st := op.Offset(image.Pt(max(gtx.Dp(24), (size.X-d.Size.X)/2), max(gtx.Dp(24), (size.Y-d.Size.Y)/2-gtx.Dp(30)))).Push(gtx.Ops)
	call.Add(gtx.Ops)
	st.Pop()
	return layout.Dimensions{Size: size}
}

// genKey handles the window-wide shortcuts of the general mode.
func (u *UI) genKey(k key.Event) {
	if u.genDebugKey(k) {
		return
	}
	g := &u.gen
	shift := k.Modifiers.Contain(key.ModShift)
	switch k.Name {
	case "S":
		u.genSave(shift)
	case "O":
		if shift {
			u.genOpenFolder()
		} else {
			u.genOpenFile()
		}
	case "N":
		u.genNew()
	case "W":
		u.closeTab(g.cur)
	case "\\":
		u.toggleSplit()
	case "V":
		if shift {
			if isTypstTab(u.curTab()) {
				u.toggleTypstPreview()
			} else {
				u.toggleMDPreview()
			}
		}
	case key.NameTab:
		if n := len(g.tabs); n > 1 {
			d := 1
			if shift {
				d = n - 1
			}
			u.selectTab((g.cur + d) % n)
		}
	case "F":
		if u.curTab() != nil {
			u.openFind(false)
		}
	case "H":
		if u.curTab() != nil {
			u.openFind(true)
		}
	case key.NameF3:
		if u.curTab() != nil {
			u.findStep(shift)
		}
	case key.NameEscape:
		// the tree's name box (the window's Escape filter gets the key first)
		if u.gen.menu.inline != nil {
			u.gen.menu.inline = nil
			return
		}
		if u.find.open {
			u.closeFind()
		}
		u.tb.logoOpen, u.tb.menuOpen = false, false
	}
}

// stickyRows keeps the folders that contain the top visible row pinned at
// the top of the tree while scrolling, as VS Code does; clicking one jumps
// back to it.
func (u *UI) stickyRows(gtx layout.Context, rows []fnode, rowH, w int) {
	g := &u.gen
	f := g.treeList.Position.First
	if f <= 0 || f >= len(rows) || (f == 0 && g.treeList.Position.Offset == 0) {
		return
	}
	var anc []int // outermost first
	d := rows[f].depth
	if rows[f].dir && g.expanded[rows[f].path] && g.treeList.Position.Offset > 0 {
		anc = append(anc, f)
	}
	for i := f - 1; i >= 0 && d > 0; i-- {
		if rows[i].depth < d {
			anc = append(anc, i)
			d = rows[i].depth
		}
	}
	for l, r := 0, len(anc)-1; l < r; l, r = l+1, r-1 {
		anc[l], anc[r] = anc[r], anc[l]
	}
	if len(anc) > len(g.stickyBtns) {
		anc = anc[len(anc)-len(g.stickyBtns):]
	}
	for k, i := range anc {
		n := rows[i]
		b := &g.stickyBtns[k]
		if b.Clicked(gtx) {
			g.treeList.Position.First, g.treeList.Position.Offset = i, 0
			gtx.Execute(op.InvalidateCmd{})
		}
		sz := image.Pt(w, rowH)
		t := op.Offset(image.Pt(0, k*rowH)).Push(gtx.Ops)
		gtx := gtx
		gtx.Constraints = layout.Exact(sz)
		b.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			bg := theme.Bg2
			if b.Hovered() {
				bg = theme.RGB(0x2a2a2e)
			}
			theme.Fill(gtx, image.Rectangle{Max: sz}, bg)
			if k == len(anc)-1 {
				theme.Fill(gtx, image.Rect(0, rowH-1, w, rowH), theme.RGB(0x0e0e10))
			}
			pointer.CursorPointer.Add(gtx.Ops)
			x, nameX := treeX(gtx, n)
			drawChevron(gtx, x, rowH, true)
			d := theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg, n.name)
			})
			theme.At(gtx, nameX, (rowH-d.Size.Y)/2, func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg, n.name)
			})
			return layout.Dimensions{Size: sz}
		})
		t.Pop()
	}
}

// pathTip shows a row's full path under it once the pointer has rested on
// it for a moment.
func (u *UI) pathTip(gtx layout.Context, path string, rowH int) {
	g := &u.gen
	if g.hovPath != path {
		g.hovPath, g.hovSince = path, gtx.Now
	}
	wait := 700 * time.Millisecond
	if gtx.Now.Sub(g.hovSince) < wait || g.menu.open || g.menu.drag.moving {
		gtx.Execute(op.InvalidateCmd{At: g.hovSince.Add(wait)})
		return
	}
	m := op.Record(gtx.Ops)
	gtx.Constraints.Min = image.Point{}
	gtx.Constraints.Max.X = gtx.Dp(600)
	d := theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg, path)
	})
	pad := gtx.Dp(6)
	box := image.Rect(gtx.Dp(16), rowH+gtx.Dp(2), gtx.Dp(16)+d.Size.X+2*pad, rowH+gtx.Dp(2)+d.Size.Y+2*pad)
	theme.Fill(gtx, box, theme.RGB(0x252528))
	theme.StrokeRound(gtx, box, 0, 1, theme.RGB(0x45454c))
	theme.At(gtx, box.Min.X+pad, box.Min.Y+pad, func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg, path)
	})
	op.Defer(gtx.Ops, m.Stop())
}
