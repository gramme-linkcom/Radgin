package main

import (
	"gioui.org/layout"
	"gioui.org/widget"
	"image"

	"radgin/radgix"
	"radgin/theme"
)

// ---------------------------------------------------------------- Radgix: the extensions tab
//
// Like VS Code: the side bar lists the extensions, and the details (what it
// is, switch on/off, remove, permissions, log) open in a tab of their own.
// The tab is a diff tab underneath (t.diff is an empty one), so everything
// that must skip "not an editor" tabs (saving, formatting, keeping tabs
// between runs) already does; t.rgxTab picks what is drawn.

type rgxTabUI struct {
	list widget.List
	bIn  widget.Clickable
	bNew widget.Clickable
	bExp widget.Clickable
}

// openRgxTab shows the extensions tab (selecting id, when given).
func (u *UI) openRgxTab(id string) {
	if u.rgx == nil {
		return
	}
	if id != "" {
		u.rgx.sel = id
	}
	for i, t := range u.gen.tabs {
		if t.rgxTab {
			u.gen.cur = i
			u.stateDirty = true
			return
		}
	}
	t := u.newTab("")
	t.diff = newDiffTab("", "", "", "")
	t.diffTitle = tr("拡張機能")
	t.rgxTab = true
	u.addTab(t)
}

func (u *UI) rgxTabView(gtx layout.Context) layout.Dimensions {
	r := u.rgx
	if r.tab == nil {
		r.tab = &rgxTabUI{}
		r.tab.list.Axis = layout.Vertical
	}
	tb := r.tab
	size := gtx.Constraints.Max
	r.refresh()
	theme.Fill(gtx, image.Rectangle{Max: size}, theme.Bg1)
	if tb.bIn.Clicked(gtx) {
		u.rgxPickPack()
	}
	if tb.bNew.Clicked(gtx) {
		u.rgxNewExtension()
	}
	if tb.bExp.Clicked(gtx) {
		u.rgxExport()
	}
	var it *radgix.Installed
	for i := range r.items {
		if r.items[i].Manifest.ID == r.sel {
			it = &r.items[i]
		}
	}
	body := func(gtx layout.Context, _ int) layout.Dimensions {
		return layout.Inset{Left: 28, Right: 28, Top: 22, Bottom: 22}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if it == nil {
				return u.rgxTabHome(gtx, tb)
			}
			return u.rgxTabDetail(gtx, *it)
		})
	}
	gtx.Constraints.Min = size
	tb.list.Layout(gtx, 1, body)
	return layout.Dimensions{Size: size}
}

// rgxTabHome is the tab with no extension chosen.
func (u *UI) rgxTabHome(gtx layout.Context, tb *rgxTabUI) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UIBold, 18, theme.Fg, tr("拡張機能（Radgix）"))
		}),
		vspace(10),
		layout.Rigid(u.rgxText(tr("左の一覧から拡張機能を選ぶと、ここに詳細が出ます。.rep ファイルをウィンドウにドロップしても入れられます。"), 13, theme.Fg2)),
		vspace(16),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return u.button(gtx, &tb.bIn, btnOpt{kind: bkSolid, text: tr("インストール…"), minW: 100})
				}),
				hspace(8),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return u.button(gtx, &tb.bNew, btnOpt{text: tr("新しい拡張を作る")})
				}),
				hspace(8),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return u.button(gtx, &tb.bExp, btnOpt{text: tr(".rep に書き出す")})
				}),
			)
		}),
		vspace(20),
		layout.Rigid(u.rgxText(tr(rgxDisclaimer), 12, theme.Fg3)),
	)
}

// rgxTabDetail is one extension: title, switches, then the details.
func (u *UI) rgxTabDetail(gtx layout.Context, it radgix.Installed) layout.Dimensions {
	m := it.Manifest
	id := m.ID
	toggle, del := u.rgxW(id+"/toggle"), u.rgxW(id+"/del")
	if toggle.click.Clicked(gtx) {
		u.rgxToggle(it)
	}
	if del.click.Clicked(gtx) {
		u.rgxDelete(it)
	}
	state, sc := u.rgxState(it)
	toggleText := tr("有効にする")
	if it.State.Enabled {
		toggleText = tr("無効にする")
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, u.f.Shaper, u.f.UIBold, 20, theme.Fg, m.Name)
				}),
				hspace(10),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, u.f.Shaper, u.f.UI, 13, theme.Fg3, m.Version)
				}),
				hspace(10),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, u.f.Shaper, u.f.UIBold, 13, sc, state)
				}),
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if m.Publisher == "" {
				return layout.Dimensions{}
			}
			return layout.Inset{Top: 2}.Layout(gtx, u.rgxText(m.Publisher, 12.5, theme.Fg3))
		}),
		vspace(10),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if m.Description == "" {
				return layout.Dimensions{}
			}
			return u.rgxText(m.Description, 13.5, theme.Fg)(gtx)
		}),
		vspace(14),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return u.button(gtx, &toggle.click, btnOpt{kind: bkSolid, text: toggleText, minW: 96, off: it.Err != ""})
				}),
				hspace(8),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return u.button(gtx, &del.click, btnOpt{text: tr("削除")})
				}),
			)
		}),
		vspace(8),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return hline(gtx, theme.Line) }),
		vspace(8),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.rgxDetails(gtx, it) }),
	)
}
