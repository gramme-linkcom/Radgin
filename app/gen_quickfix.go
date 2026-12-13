package main

// quickFix (Ctrl+.) adds the import that the name at the caret is missing.
func (u *UI) quickFix() {
	ed := u.cur()
	if ed == nil {
		return
	}
	if desc, ok := ed.AddImportAtCaret(); ok {
		u.status(tr("追加しました: ")+desc, msgNormal)
		return
	}
	u.status(tr("追加できる import はありません（カーソルの位置の名前に足りないものがありません）"), msgNormal)
}
