package main

import "strings"

// findRefs (Shift+F12) lists where the name at the caret is used: a whole-word
// search of the folder's files, shown in the search panel. The text is not
// parsed, so a same-named thing in another scope shows up too.
func (u *UI) findRefs() {
	ed := u.cur()
	if ed == nil {
		return
	}
	w := strings.TrimSpace(ed.WordAtCaret())
	if w == "" {
		u.status(tr("カーソルの位置に名前がありません"), msgNormal)
		return
	}
	if u.gen.root == "" {
		u.status(tr("参照を探すにはフォルダーを開いてください"), msgNormal)
		return
	}
	s := &u.srch
	s.caseOn.Value, s.reOn.Value = true, false
	s.wordOn.Value = len([]rune(w)) > 0 && isWordText(w)
	s.ed.SetText(w)
	u.showSide(sideSearch)
	u.startSearch(w, true)
}

// isWordText: the text is made only of name characters (so \b fits it).
func isWordText(s string) bool {
	for _, r := range s {
		if !(r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return false
		}
	}
	return s != ""
}
