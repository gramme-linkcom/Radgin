package main

import (
	"image"
	"image/color"
	"strconv"
	"strings"

	"gioui.org/io/pointer"
	"gioui.org/layout"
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
				return u.button(gtx, &r.bInst, btnOpt{text: "インストール…", h: 26})
			}),
			hspace(6),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.button(gtx, &r.bNew, btnOpt{text: "新規作成", h: 26})
			}),
		)
	})
	if r.safe {
		items = append(items, u.rgxText("セーフモード: 拡張機能は読み込まれていません（--radgix-safe）", 12, theme.Amber))
	}
	if len(r.items) == 0 {
		items = append(items, u.rgxText("インストールされた拡張機能はありません。.rep ファイルをウィンドウにドロップするか、「インストール…」から入れてください。", 12, theme.Fg3))
	}
	for _, it := range r.items {
		it := it
		items = append(items, func(gtx layout.Context) layout.Dimensions { return u.rgxRow(gtx, it) })
		if r.sel == it.Manifest.ID {
			items = append(items, func(gtx layout.Context) layout.Dimensions { return u.rgxDetails(gtx, it) })
		}
		if e := r.host.Ext(it.Manifest.ID); e != nil && e.PanelTitle() != "" {
			e := e
			items = append(items, func(gtx layout.Context) layout.Dimensions { return u.rgxExtPanel(gtx, e, &evs) })
		}
	}
	gtx.Constraints.Min = gtx.Constraints.Max
	r.list.Layout(gtx, len(items), func(gtx layout.Context, i int) layout.Dimensions {
		return layout.Inset{Left: unit.Dp(float32(pad) / gtx.Metric.PxPerDp), Right: unit.Dp(float32(pad) / gtx.Metric.PxPerDp), Top: 8}.Layout(gtx, items[i])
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

// rgxRow is one installed extension: name, state and the buttons.
func (u *UI) rgxRow(gtx layout.Context, it radgix.Installed) layout.Dimensions {
	r := u.rgx
	id := it.Manifest.ID
	head, toggle, del := u.rgxW(id+"/head"), u.rgxW(id+"/toggle"), u.rgxW(id+"/del")
	if head.click.Clicked(gtx) {
		if r.sel == id {
			r.sel = ""
		} else {
			r.sel = id
		}
	}
	if toggle.click.Clicked(gtx) {
		u.rgxToggle(it)
	}
	if del.click.Clicked(gtx) {
		u.askConfirm("拡張機能「"+it.Manifest.Name+"」を削除しますか？（フォルダーごと消えます）", func() {
			r.store.Remove(id)
			if r.sel == id {
				r.sel = ""
			}
			r.dirty = true
			u.rgxReload()
			u.status("拡張機能「"+it.Manifest.Name+"」を削除しました", msgNormal)
		})
	}
	state, sc := "無効", theme.Fg3
	switch {
	case it.Err != "":
		state, sc = "エラー", theme.WA
	case it.State.Enabled:
		state, sc = "有効", theme.AC
		if e := r.host.Ext(id); e != nil && e.Err != "" {
			state, sc = "停止中", theme.WA
		}
	}
	toggleText := "有効にする"
	if it.State.Enabled {
		toggleText = "無効にする"
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return head.click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(gtx.Ops)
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
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if it.Manifest.Description == "" {
				return layout.Dimensions{}
			}
			return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, 11.5, theme.Fg3, it.Manifest.Description)
		}),
		vspace(4),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return u.button(gtx, &toggle.click, btnOpt{text: toggleText, h: 24, textSz: 11.5, off: it.Err != ""})
				}),
				hspace(6),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return u.button(gtx, &del.click, btnOpt{text: "削除", h: 24, textSz: 11.5})
				}),
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return hline(gtx, theme.Line) }),
	)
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
	b.WriteString("拡張機能「" + it.Manifest.Name + "」が求める権限を許可して、有効にしますか？\n\n")
	for _, p := range it.Manifest.Permissions {
		b.WriteString("・" + p + "　" + radgix.Permissions[p] + "\n")
	}
	b.WriteString("\n" + rgxDisclaimer)
	u.askConfirm(b.String(), func() { apply(true, true) })
	u.confirm.yesText = "許可して有効にする"
}

// rgxDetails shows what is known about one extension, lets the user take
// back a permission, and shows its log.
func (u *UI) rgxDetails(gtx layout.Context, it radgix.Installed) layout.Dimensions {
	r := u.rgx
	m := it.Manifest
	var rows []layout.FlexChild
	line := func(k, v string) {
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, 11.5, theme.Fg2, k+": "+v)
		}))
	}
	line("id", m.ID)
	if m.Publisher != "" {
		line("発行元", m.Publisher)
	}
	line("API", strconv.Itoa(m.API))
	line("場所", it.Dir)
	if it.State.Sum != "" {
		line("SHA-256", it.State.Sum)
	}
	if it.Err != "" {
		rows = append(rows, layout.Rigid(u.rgxText("エラー: "+it.Err, 12, theme.WA)))
	}
	rows = append(rows, vspace(4), layout.Rigid(u.rgxText("権限（外すと、その API は使えなくなります）", 11.5, theme.Fg3)))
	if len(m.Permissions) == 0 {
		rows = append(rows, layout.Rigid(u.rgxText("なし", 12, theme.Fg2)))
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
			return u.checkbox(gtx, &w.bool, p+"　"+radgix.Permissions[p])
		}))
	}
	if e := r.host.Ext(m.ID); e != nil {
		if e.Err != "" {
			rows = append(rows, layout.Rigid(u.rgxText("停止: "+e.Err, 12, theme.WA)))
		}
		logs := e.Log()
		if len(logs) > 8 {
			logs = logs[len(logs)-8:]
		}
		if len(logs) > 0 {
			rows = append(rows, vspace(4), layout.Rigid(u.rgxText("ログ", 11.5, theme.Fg3)))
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
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return hline(gtx, theme.Line) }),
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
