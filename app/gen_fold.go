package main

// foldCmd folds (or opens) the block at the caret of the active file.
func (u *UI) foldCmd(fold bool) {
	ed := u.cur()
	if ed == nil {
		return
	}
	ok := false
	if fold {
		ok = ed.FoldAtCaret()
	} else {
		ok = ed.UnfoldAtCaret()
	}
	if !ok {
		if fold {
			u.status(tr("ここには折りたたみできるブロックがありません"), msgNormal)
		} else {
			u.status(tr("この行は折りたたまれていません"), msgNormal)
		}
	}
}

// foldAll folds every block of the active file, or opens them all.
func (u *UI) foldAll(fold bool) {
	ed := u.cur()
	if ed == nil {
		return
	}
	if fold {
		ed.FoldAll()
	} else {
		ed.UnfoldAll()
	}
}
