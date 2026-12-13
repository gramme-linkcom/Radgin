package main

import (
	"fmt"

	"gioui.org/layout"

	"radgin/i18n"
)

// tr translates a message (the source text is Japanese); see package i18n.
func tr(s string) string { return i18n.T(s) }

// trf is tr with fmt.Sprintf's arguments: trf("%d 件", n).
func trf(format string, a ...any) string { return fmt.Sprintf(i18n.T(format), a...) }

// applyLanguage switches the screen to a language setting ("" = the
// system's). A translation file's problems are shown once, in the status line.
func (u *UI) applyLanguage(setting string) {
	warns, err := i18n.Set(i18n.Resolve(setting))
	switch {
	case err != nil:
		u.status(trf("翻訳ファイルを読めません: %v", err), msgBad)
	case len(warns) > 0:
		u.status(trf("翻訳ファイルの %d 件を使えませんでした（書式が原文と違います）: %s", len(warns), warns[0]), msgBad)
	}
}

// languageButton is the control of the language setting: the current
// choice, and a list to change it.
func (u *UI) languageButton() layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		name := tr("システムの言語")
		for _, l := range i18n.List() {
			if l.Code == u.sLang {
				name = l.Name
			}
		}
		if u.sLang != "" && name == tr("システムの言語") {
			name = u.sLang
		}
		if u.bLang.Clicked(gtx) {
			items := []palItem{{label: tr("システムの言語"), run: func(layout.Context) { u.sLang = "" }}}
			for _, l := range i18n.List() {
				l := l
				items = append(items, palItem{label: l.Name, detail: l.Code, run: func(layout.Context) { u.sLang = l.Code }})
			}
			u.pickFrom(tr("画面の言語"), items)
		}
		return u.button(gtx, &u.bLang, btnOpt{text: name + "  ▾", minW: 160})
	}
}
