package main

import (
	"fmt"
	"image"
	"strings"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
	"radgin/theme"
)

// ---------------------------------------------------------------- find bar (Ctrl+F / Ctrl+H)

type findBar struct {
	open, repl, matchCase bool
	focus                 bool // focus the query field on the next frame
	origin                int  // where typing in the query searches from
	query, with           widget.Editor
	bPrev, bNext, bCase   widget.Clickable
	bRepl, bAll, bShowRep widget.Clickable
	bClose                widget.Clickable
}

func (u *UI) openFind(replace bool) {
	fb := &u.find
	if !fb.open {
		fb.query.SingleLine, fb.query.Submit = true, true
		fb.with.SingleLine, fb.with.Submit = true, true
	}
	fb.open = true
	if replace {
		fb.repl = true
	}
	if s := u.cur().SelectedText(); s != "" && !strings.Contains(s, "\n") {
		fb.query.SetText(s)
	}
	fb.query.SetCaret(fb.query.Len(), 0)
	fb.focus = true
	a, _ := u.cur().Selection()
	fb.origin = a
	u.cur().SetSearch(fb.query.Text(), fb.matchCase)
}

func (u *UI) closeFind() {
	u.find.open = false
	u.cur().SetSearch("", false)
	u.cur().Focus()
}

func (u *UI) findStep(back bool) {
	if !u.find.open {
		u.openFind(false)
		return
	}
	u.cur().SetSearch(u.find.query.Text(), u.find.matchCase)
	u.cur().FindNext(back)
	u.find.origin, _ = u.cur().Selection()
}

func (u *UI) editorArea(gtx layout.Context) layout.Dimensions {
	return u.centered(gtx, u.editorAreaInner)
}

func (u *UI) editorAreaInner(gtx layout.Context) layout.Dimensions {
	if ed := u.cur(); ed != nil {
		u.applyLook(ed)
		ed.Minimap = !u.cfg.NoMinimap
		ed.NoAutoImport = u.cfg.NoAutoImport
		ed.NoSticky = u.cfg.NoSticky
		ed.Wrap = u.cfg.WordWrap
		ed.LiveMD = !u.cfg.NoLiveMarkdown
	}
	if t := u.curTab(); t != nil && t.hex != nil {
		return u.hexView(gtx, t)
	}
	if t := u.curTab(); t != nil && t.data != nil {
		return u.dataView(gtx, t)
	}
	if t := u.curTab(); t != nil && t.pdf != nil {
		return u.pdfView(gtx, t)
	}
	if t := u.curTab(); t != nil && t.diff != nil {
		if t.rgxTab {
			return u.rgxTabView(gtx)
		}
		return u.diffTabView(gtx, t)
	}
	if t := u.curTab(); t != nil && t.nb != nil {
		if !u.find.open {
			return u.notebookView(gtx, t)
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(u.findBar),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return hline(gtx, theme.Line) }),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return u.notebookView(gtx, t) }),
		)
	}
	if !u.find.open {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(u.breadcrumbs),
			layout.Flexed(1, u.cur().Layout),
		)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(u.breadcrumbs),
		layout.Rigid(u.findBar),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return hline(gtx, theme.Line) }),
		layout.Flexed(1, u.cur().Layout),
	)
}

func (u *UI) findBar(gtx layout.Context) layout.Dimensions {
	fb := &u.find
	if ch, sub := editorChanged(gtx, &fb.query); ch {
		u.cur().SetSearch(fb.query.Text(), fb.matchCase)
		u.cur().FindFrom(fb.origin, false)
	} else if sub {
		u.findStep(false)
	}
	if _, sub := editorChanged(gtx, &fb.with); sub {
		u.cur().ReplaceCurrent(fb.with.Text())
	}
	if fb.bNext.Clicked(gtx) {
		u.findStep(false)
	}
	if fb.bPrev.Clicked(gtx) {
		u.findStep(true)
	}
	if fb.bCase.Clicked(gtx) {
		fb.matchCase = !fb.matchCase
		u.cur().SetSearch(fb.query.Text(), fb.matchCase)
		u.cur().FindFrom(fb.origin, false)
	}
	if fb.bShowRep.Clicked(gtx) {
		fb.repl = !fb.repl
	}
	if fb.bRepl.Clicked(gtx) {
		u.cur().SetSearch(fb.query.Text(), fb.matchCase)
		u.cur().ReplaceCurrent(fb.with.Text())
	}
	if fb.bAll.Clicked(gtx) {
		u.cur().SetSearch(fb.query.Text(), fb.matchCase)
		if n := u.cur().ReplaceAll(fb.with.Text()); n > 0 {
			u.status(fmt.Sprintf(tr("%d 件置換しました"), n), msgNormal)
		}
	}
	if fb.bClose.Clicked(gtx) {
		u.closeFind()
		return layout.Dimensions{}
	}
	// Tab / Shift+Tab move between the two fields instead of the buttons
	for {
		ev, ok := gtx.Event(
			key.Filter{Focus: &fb.query, Name: key.NameTab},
			key.Filter{Focus: &fb.with, Name: key.NameTab, Optional: key.ModShift},
		)
		if !ok {
			break
		}
		if k, ok := ev.(key.Event); ok && k.State == key.Press {
			if gtx.Focused(&fb.query) {
				fb.repl = true
				gtx.Execute(key.FocusCmd{Tag: &fb.with})
			} else {
				gtx.Execute(key.FocusCmd{Tag: &fb.query})
			}
		}
	}
	if fb.focus {
		gtx.Execute(key.FocusCmd{Tag: &fb.query})
		fb.focus = false
	}

	cur, total := u.cur().SearchCount()
	count, countC := "", theme.Fg3
	switch {
	case fb.query.Len() == 0:
	case total == 0:
		count, countC = tr("見つかりません"), theme.WA
	case cur == 0:
		count = fmt.Sprintf(tr("%d 件"), total)
	default:
		count = fmt.Sprintf("%d / %d", cur, total)
	}

	fieldW := min(gtx.Dp(320), gtx.Constraints.Max.X/2)
	b := func(c *widget.Clickable, o btnOpt) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.button(gtx, c, o) })
	}
	fieldBox := func(ed *widget.Editor, hint string) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X, gtx.Constraints.Max.X = fieldW, fieldW
			return u.field(gtx, ed, fieldOpt{hint: hint, mono: true, size: 12.5, padY: 4})
		})
	}
	row := func(ch ...layout.FlexChild) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 5, Bottom: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx, ch...)
			})
		})
	}
	caseC := theme.Fg3
	if fb.matchCase {
		caseC = theme.Amber
	}
	rows := []layout.FlexChild{row(
		fieldBox(&fb.query, tr("検索")),
		hspace(4),
		b(&fb.bCase, btnOpt{text: "Aa", color: caseC, h: 26}),
		b(&fb.bPrev, btnOpt{kind: bkIcon, icon: theme.IconUp, h: 26, iconPx: 14, off: total == 0}),
		b(&fb.bNext, btnOpt{kind: bkIcon, icon: theme.IconDown, h: 26, iconPx: 14, off: total == 0}),
		hspace(6),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Dp(70)
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 11.5, countC, count)
		}),
		layout.Flexed(1, layout.Spacer{}.Layout),
		b(&fb.bShowRep, btnOpt{text: tr("置換"), subtle: !fb.repl, h: 26}),
		b(&fb.bClose, btnOpt{kind: bkIcon, icon: theme.IconX, h: 26, iconPx: 14, color: theme.Fg3}),
	)}
	if fb.repl {
		rows = append(rows, row(
			fieldBox(&fb.with, tr("置換後")),
			hspace(4),
			b(&fb.bRepl, btnOpt{text: tr("置換"), h: 26, off: total == 0}),
			b(&fb.bAll, btnOpt{text: tr("すべて置換"), h: 26, off: total == 0}),
		))
	}
	m := op.Record(gtx.Ops)
	d := layout.Inset{Left: 10, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
	})
	call := m.Stop()
	theme.Fill(gtx, image.Rectangle{Max: d.Size}, theme.Bg2)
	call.Add(gtx.Ops)
	return d
}
