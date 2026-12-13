package main

import (
	"errors"

	"radgin/core"
)

var langExt = map[string]string{
	"C++": ".cpp", "C": ".c", "Python": ".py", "Java": ".java", "Go": ".go",
	"Rust": ".rs", "C#": ".cs", "JavaScript": ".js", "TypeScript": ".ts",
}

// formatTab formats the tab's text with the language's formatter (in the
// background) and calls done on the UI thread when that is over, whether it
// worked or not. quiet leaves out the messages for a file that has no formatter.
func (u *UI) formatTab(t *genTab, quiet bool, done func()) {
	finish := func() {
		if done != nil {
			done()
		}
	}
	if t == nil || t.ed == nil || t.nb != nil || t.hex != nil || t.data != nil || t.pdf != nil || t.big != nil || t.diff != nil {
		finish()
		return
	}
	name := t.path
	if name == "" {
		name = "untitled" + langExt[t.ed.Language().Name] // not saved yet: go by the language
	}
	ed := t.ed
	text, ver := ed.Text(), ed.Buf.Version
	go func() {
		out, err := core.Format(name, text)
		u.post(func() {
			switch {
			case errors.Is(err, core.ErrNoFormatter):
				if !quiet {
					if h := core.FormatHint(name); h != "" {
						u.status(trf("整形するには %s をインストールしてください", h), msgNormal)
					} else {
						u.status(tr("この種類のファイルは整形できません"), msgNormal)
					}
				}
			case err != nil:
				u.status(tr("整形できませんでした: ")+err.Error(), msgBad)
			case ed.Buf.Version != ver:
				u.status(tr("整形している間に編集されたので、反映しませんでした"), msgNormal)
			case ed.ReplaceText(out):
				if !quiet {
					u.status(tr("整形しました"), msgNormal)
				}
			case !quiet:
				u.status(tr("すでに整形されています"), msgNormal)
			}
			finish()
		})
	}()
}

// formatCmd is the command: format the active file.
func (u *UI) formatCmd() {
	t := u.curTab()
	if t == nil || t.ed == nil {
		return
	}
	u.formatTab(t, false, nil)
}
