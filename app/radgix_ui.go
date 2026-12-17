package main

import (
	"image"
	"image/color"
	"strconv"
	"strings"

	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"

	"radgin/radgix"
	"radgin/theme"
)

// rgxWidgets are the widgets of one button, field or row of an extension's
// panel, kept between frames.
type rgxWidgets struct {
	click widget.Clickable
	ed    widget.Editor
	last  string
	bool  widget.Bool
	list  *widget.List // an extension's own tab
}

func (u *UI) rgxW(key string) *rgxWidgets {
	w := u.rgx.ui[key]
	if w == nil {
		w = &rgxWidgets{}
		w.ed.SingleLine, w.ed.Submit = true, true
		u.rgx.ui[key] = w
	}
	return w
}

// rgxEvt is a click or Enter in a panel, run after the frame is drawn.
type rgxEvt struct {
	ext       *radgix.Ext
	id, value string
}

// rgxStatusText is what extensions put in the status bar.
func (u *UI) rgxStatusText() string {
	if u.rgx == nil || len(u.rgx.status) == 0 {
		return ""
	}
	var parts []string
	for _, e := range u.rgx.host.Exts() {
		if s := u.rgx.status[e.Manifest.ID]; s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "   ")
}

// rgxPanel is the side view "拡張機能": the installed extensions, their
// details, and the panels the running ones draw.
func (u *UI) rgxPanel(gtx layout.Context) {
	r := u.rgx
	pad := gtx.Dp(12)
	var evs []rgxEvt
	r.refresh()

	if r.bInst.Clicked(gtx) {
		u.rgxPickPack()
	}
	if r.bNew.Clicked(gtx) {
		u.rgxNewExtension()
	}

	var items []layout.Widget
	items = append(items, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.button(gtx, &r.bInst, btnOpt{text: tr("インストール…"), h: 26})
			}),
			hspace(6),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.button(gtx, &r.bNew, btnOpt{text: tr("新規作成"), h: 26})
			}),
		)
	})
	if r.safe {
		items = append(items, u.rgxText(tr("セーフモード: 拡張機能は読み込まれていません（--radgix-safe）"), 12, theme.Amber))
	}
	if len(r.items) == 0 {
		items = append(items, u.rgxText(tr("インストールされた拡張機能はありません。.rep ファイルをウィンドウにドロップするか、「インストール…」から入れてください。"), 12, theme.Fg3))
	}
	for _, it := range r.items {
		it := it
		items = append(items, func(gtx layout.Context) layout.Dimensions { return u.rgxRow(gtx, it) })
		if e := r.host.Ext(it.Manifest.ID); e != nil && e.PanelTitle() != "" {
			e := e
			if tab, _ := e.PanelTab(); tab { // drawn in its own tab instead
				items = append(items, u.rgxText(trf("パネルは、左端のタブ「%s」に出ています", e.PanelTitle()), 12, theme.Fg3))
				items = append(items, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return hline(gtx, theme.Line) })
				})
				continue
			}
			items = append(items, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return u.rgxExtPanel(gtx, e, &evs) })
			})
		}
		items = append(items, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return hline(gtx, theme.Line) })
		})
	}
	gtx.Constraints.Min = gtx.Constraints.Max
	r.list.Layout(gtx, len(items), func(gtx layout.Context, i int) layout.Dimensions {
		return layout.Inset{Left: unit.Dp(float32(pad) / gtx.Metric.PxPerDp), Right: unit.Dp(float32(pad) / gtx.Metric.PxPerDp), Top: 10}.Layout(gtx, items[i])
	})
	for _, ev := range evs { // after drawing: a script may change what was drawn
		ev.ext.PanelEvent(ev.id, ev.value)
	}
}

func (r *rgxState) refresh() {
	if r.items == nil || r.dirty {
		r.items, r.dirty = r.store.List(), false
	}
}

func (u *UI) rgxText(s string, sz float32, c color.NRGBA) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, unit.Sp(sz), c, s)
	}
}

// rgxRow is one line of the list in the side bar: name, version, state.
// A click opens the extensions tab on it.
func (u *UI) rgxRow(gtx layout.Context, it radgix.Installed) layout.Dimensions {
	r := u.rgx
	id := it.Manifest.ID
	head := u.rgxW(id + "/head")
	if head.click.Clicked(gtx) {
		u.openRgxTab(id)
	}
	state, sc := u.rgxState(it)
	return head.click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		return layout.Stack{}.Layout(gtx,
			layout.Expanded(func(gtx layout.Context) layout.Dimensions {
				if head.click.Hovered() || r.sel == id {
					theme.Fill(gtx, image.Rectangle{Max: gtx.Constraints.Min}, theme.Bg3)
				}
				return layout.Dimensions{Size: gtx.Constraints.Min}
			}),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(6).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return theme.Label(gtx, u.f.Shaper, u.f.UIBold, 13, theme.Fg, it.Manifest.Name)
								}),
								hspace(6),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return theme.Label(gtx, u.f.Shaper, u.f.UI, 11.5, theme.Fg3, it.Manifest.Version)
								}),
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return layout.E.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return theme.Label(gtx, u.f.Shaper, u.f.UI, 11.5, sc, state)
									})
								}),
							)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if it.Manifest.Description == "" {
								return layout.Dimensions{}
							}
							return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, 11.5, theme.Fg2, it.Manifest.Description)
						}),
					)
				})
			}),
		)
	})
}

// rgxState is the word and colour for an extension's state.
func (u *UI) rgxState(it radgix.Installed) (string, color.NRGBA) {
	switch {
	case it.Err != "":
		return tr("エラー"), theme.WA
	case it.State.Enabled:
		if e := u.rgx.host.Ext(it.Manifest.ID); e != nil && e.Err != "" {
			return tr("停止中"), theme.WA
		}
		return tr("有効"), theme.AC
	}
	return tr("無効"), theme.Fg3
}

// rgxDelete asks, then removes an extension.
func (u *UI) rgxDelete(it radgix.Installed) {
	r, id := u.rgx, it.Manifest.ID
	u.askConfirm(trf("拡張機能「%s」を削除しますか？（フォルダーごと消えます）", it.Manifest.Name), func() {
		r.store.Remove(id)
		if r.sel == id {
			r.sel = ""
		}
		r.dirty = true
		u.rgxReload()
		u.status(trf("拡張機能「%s」を削除しました", it.Manifest.Name), msgNormal)
	})
}

// rgxToggle turns an extension on or off. Turning on asks first when the
// permissions it asks for were never accepted (a folder put there by hand).
func (u *UI) rgxToggle(it radgix.Installed) {
	r := u.rgx
	id := it.Manifest.ID
	apply := func(on bool, approve bool) {
		r.store.Update(id, func(s *radgix.State) {
			s.Enabled = on
			if approve {
				s.Approved = append([]string(nil), it.Manifest.Permissions...)
			}
		})
		r.dirty = true
		u.rgxReload()
	}
	if it.State.Enabled {
		apply(false, false)
		return
	}
	if len(it.Granted()) == len(it.Manifest.Permissions) {
		apply(true, false)
		return
	}
	var b strings.Builder
	b.WriteString(trf("拡張機能「%s」が求める権限を許可して、有効にしますか？\n\n", it.Manifest.Name))
	for _, p := range it.Manifest.Permissions {
		b.WriteString("・" + p + "　" + tr(radgix.Permissions[p]) + "\n")
	}
	b.WriteString("\n" + rgxDisclaimer)
	u.askConfirm(b.String(), func() { apply(true, true) })
	u.confirm.yesText = tr("許可して有効にする")
}

// rgxDetails shows what is known about one extension, lets the user take
// back a permission, and shows its log.
func (u *UI) rgxDetails(gtx layout.Context, it radgix.Installed) layout.Dimensions {
	r := u.rgx
	m := it.Manifest
	var rows []layout.FlexChild
	line := func(k, v string) {
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, 11.5, theme.Fg2, k+": "+v)
			})
		}))
	}
	line("id", m.ID)
	if m.Publisher != "" {
		line(tr("発行元"), m.Publisher)
	}
	line("API", strconv.Itoa(m.API))
	line(tr("場所"), it.Dir)
	if it.State.Sum != "" {
		line(tr("SHA-256（先頭）"), it.State.Sum[:min(16, len(it.State.Sum))]+"…")
	}
	if it.Err != "" {
		rows = append(rows, layout.Rigid(u.rgxText(tr("エラー: ")+it.Err, 12, theme.WA)))
	}
	rows = append(rows, vspace(6), layout.Rigid(u.rgxText(tr("権限（外すと、その API は使えなくなります）"), 11.5, theme.Fg3)), vspace(2))
	if len(m.Permissions) == 0 {
		rows = append(rows, layout.Rigid(u.rgxText(tr("なし"), 12, theme.Fg2)))
	}
	for _, p := range m.Permissions {
		p := p
		w := u.rgxW(m.ID + "/perm/" + p)
		granted := false
		for _, g := range it.Granted() {
			granted = granted || g == p
		}
		if w.bool.Update(gtx) {
			r.store.Update(m.ID, func(s *radgix.State) {
				var keep []string
				for _, a := range s.Approved {
					if a != p {
						keep = append(keep, a)
					}
				}
				if w.bool.Value {
					keep = append(keep, p)
				}
				s.Approved = keep
			})
			r.dirty = true
			u.rgxReload()
		} else {
			w.bool.Value = granted
		}
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.checkbox(gtx, &w.bool, p) }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: 26, Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, 11.5, theme.Fg2, tr(radgix.Permissions[p]))
					})
				}),
			)
		}))
	}
	if e := r.host.Ext(m.ID); e != nil {
		if e.Err != "" {
			rows = append(rows, layout.Rigid(u.rgxText(tr("停止: ")+e.Err, 12, theme.WA)))
		}
		logs := e.Log()
		if len(logs) > 8 {
			logs = logs[len(logs)-8:]
		}
		if len(logs) > 0 {
			rows = append(rows, vspace(4), layout.Rigid(u.rgxText(tr("ログ"), 11.5, theme.Fg3)))
		}
		for _, l := range logs {
			l := l
			rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return theme.WrapLabel(gtx, u.f.Shaper, u.f.Mono, 10.5, theme.Fg3, l)
			}))
		}
	}
	return layout.Inset{Top: 4, Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
	})
}

// rgxExtPanel draws the panel an extension asked for.
func (u *UI) rgxExtPanel(gtx layout.Context, e *radgix.Ext, evs *[]rgxEvt) layout.Dimensions {
	node, perr := e.PanelNode()
	rec := op.Record(gtx.Ops)
	d := layout.UniformInset(10).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return u.rgxExtPanelBody(gtx, e, node, perr, evs)
	})
	call := rec.Stop()
	r := image.Rectangle{Max: d.Size}
	theme.FillRound(gtx, r, gtx.Dp(6), theme.Bg2)
	theme.StrokeRound(gtx, r, gtx.Dp(6), 1, theme.Line2)
	call.Add(gtx.Ops)
	return d
}

func (u *UI) rgxExtPanelBody(gtx layout.Context, e *radgix.Ext, node *radgix.Node, perr string, evs *[]rgxEvt) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UIBold, 12, theme.Amber, "▸ "+e.PanelTitle())
		}),
		vspace(4),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			switch {
			case perr != "":
				return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, 12, theme.WA, perr)
			case node == nil:
				return layout.Dimensions{}
			}
			return u.rgxNode(gtx, e, *node, e.Manifest.ID+"/n", evs)
		}),
	)
}

// rgxNode draws one component of a panel with Radgin's own widgets.
func (u *UI) rgxNode(gtx layout.Context, e *radgix.Ext, n radgix.Node, path string, evs *[]rgxEvt) layout.Dimensions {
	kids := func(axis layout.Axis) layout.Dimensions {
		var ch []layout.FlexChild
		for i, c := range n.Children {
			c, p := c, path+"/"+strconv.Itoa(i)
			ch = append(ch, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: 4, Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return u.rgxNode(gtx, e, c, p, evs)
				})
			}))
		}
		return layout.Flex{Axis: axis}.Layout(gtx, ch...)
	}
	switch n.Type {
	case "heading":
		return theme.WrapLabel(gtx, u.f.Shaper, u.f.UIBold, 13, theme.Fg, n.Text)
	case "text":
		c := theme.Fg
		if n.Dim {
			c = theme.Fg3
		}
		return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, 12.5, c, n.Text)
	case "separator":
		return hline(gtx, theme.Line)
	case "row":
		return kids(layout.Horizontal)
	case "column":
		return kids(layout.Vertical)
	case "button":
		w := u.rgxW(path)
		if w.click.Clicked(gtx) {
			*evs = append(*evs, rgxEvt{e, n.ID, ""})
		}
		return u.button(gtx, &w.click, btnOpt{text: n.Text, h: 26, textSz: 12})
	case "input":
		w := u.rgxW(path)
		if w.last != n.Value {
			w.last = n.Value
			w.ed.SetText(n.Value)
		}
		if _, sub := editorChanged(gtx, &w.ed); sub {
			*evs = append(*evs, rgxEvt{e, n.ID, w.ed.Text()})
		}
		return u.field(gtx, &w.ed, fieldOpt{size: 12, hint: n.Placeholder})
	case "list":
		var ch []layout.FlexChild
		for i, s := range n.Items {
			i, s := i, s
			w := u.rgxW(path + "/" + strconv.Itoa(i))
			if w.click.Clicked(gtx) {
				*evs = append(*evs, rgxEvt{e, n.ID, strconv.Itoa(i)})
			}
			ch = append(ch, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return w.click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					pointer.CursorPointer.Add(gtx.Ops)
					return layout.Stack{}.Layout(gtx,
						layout.Expanded(func(gtx layout.Context) layout.Dimensions {
							if w.click.Hovered() {
								theme.Fill(gtx, image.Rectangle{Max: gtx.Constraints.Min}, theme.Bg3)
							}
							return layout.Dimensions{Size: gtx.Constraints.Min}
						}),
						layout.Stacked(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Top: 3, Bottom: 3}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg, s)
							})
						}),
					)
				})
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, ch...)
	case "table":
		rows := make([]layout.FlexChild, 0, len(n.Rows)+1)
		row := func(cells []string) layout.FlexChild {
			return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				var cs []layout.FlexChild
				for _, c := range cells {
					c := c
					cs = append(cs, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg, c)
					}))
				}
				return layout.Flex{}.Layout(gtx, cs...)
			})
		}
		if len(n.Header) > 0 {
			var cs []layout.FlexChild
			for _, h := range n.Header {
				h := h
				cs = append(cs, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return theme.WrapLabel(gtx, u.f.Shaper, u.f.UIBold, 12, theme.Fg2, h)
				}))
			}
			rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{}.Layout(gtx, cs...)
			}))
		}
		for _, r := range n.Rows {
			rows = append(rows, row(r))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
	}
	return layout.Dimensions{}
}

// ---------------------------------------------------------------- an extension's own tab

// rgxTabItems are the activity bar tabs of the extensions whose panel asked
// for one (ui.panel({tab: true})).
func (u *UI) rgxTabItems() []activityItem {
	r := u.rgx
	if r == nil || r.host == nil || r.safe {
		return nil
	}
	var out []activityItem
	for _, e := range r.host.Exts() {
		tab, icon := e.PanelTab()
		if !tab || e.PanelTitle() == "" {
			continue
		}
		out = append(out, activityItem{c: &u.rgxW(e.Manifest.ID + "/tab").click, icon: u.rgxIcon(icon, e.PanelTitle()),
			label: e.PanelTitle(), view: sideExtTab, ext: e.Manifest.ID})
	}
	return out
}

// rgxTabExt is the extension whose tab is shown, if it still has one.
func (u *UI) rgxTabExt() *radgix.Ext {
	if u.rgx == nil || u.rgx.host == nil {
		return nil
	}
	if e := u.rgx.host.Ext(u.gen.sideExtID); e != nil {
		if tab, _ := e.PanelTab(); tab {
			return e
		}
	}
	return nil
}

// rgxIcons are the icons an extension may name for its tab.
var rgxIcons = map[string]theme.Icon{"cloud": theme.IconCloud, "play": theme.IconPlay, "bug": theme.IconBug,
	"search": theme.IconSearch, "files": theme.IconFiles, "git": theme.IconGit, "outline": theme.IconOutline,
	"gear": theme.IconGear, "terminal": theme.IconTerminal}

// rgxIcon is the named icon, or the title's first letter in a box.
func (u *UI) rgxIcon(name, title string) theme.Icon {
	if ic, ok := rgxIcons[name]; ok {
		return ic
	}
	letter := strings.ToUpper(string([]rune(title + "?")[0]))
	return func(gtx layout.Context, s float32, c color.NRGBA) {
		box := image.Rect(int(1.5*s), int(1.5*s), int(14.5*s), int(14.5*s))
		theme.StrokeRound(gtx, box, int(3*s), 1.2*s, c)
		lw := func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UIBold, unit.Sp(9*s/gtx.Metric.PxPerSp), c, letter)
		}
		d := theme.Measure(gtx, lw)
		theme.At(gtx, box.Min.X+(box.Dx()-d.Size.X)/2, box.Min.Y+(box.Dy()-d.Size.Y)/2, lw)
	}
}

// rgxTabPanel fills the side panel with the extension's panel.
func (u *UI) rgxTabPanel(gtx layout.Context, e *radgix.Ext) {
	var evs []rgxEvt
	node, perr := e.PanelNode()
	pad := gtx.Dp(12)
	gtx.Constraints.Min = gtx.Constraints.Max
	w := u.rgxW(e.Manifest.ID + "/tablist")
	if w.list == nil {
		w.list = &widget.List{List: layout.List{Axis: layout.Vertical}}
	}
	w.list.Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
		return layout.Inset{Left: unit.Dp(float32(pad) / gtx.Metric.PxPerDp), Right: unit.Dp(float32(pad) / gtx.Metric.PxPerDp), Top: 10, Bottom: 10}.Layout(gtx,
			func(gtx layout.Context) layout.Dimensions {
				switch {
				case perr != "":
					return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, 12, theme.WA, perr)
				case node == nil:
					return layout.Dimensions{}
				}
				return u.rgxNode(gtx, e, *node, e.Manifest.ID+"/n", &evs)
			})
	})
	for _, ev := range evs {
		ev.ext.PanelEvent(ev.id, ev.value)
	}
}
