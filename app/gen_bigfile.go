package main

import (
	"fmt"
	"os"
	"path/filepath"
	"radgin/editor"
	"slices"
	"time"
)

// ---------------------------------------------------------------- huge files in tabs
// The buffer side (mapped copy, pieces) is in editor_bigfile.go.

// openBig opens a huge file in a new tab, in the background.
func (u *UI) openBig(path string) {
	u.status(trf("大きいファイルを準備しています…（%s）", filepath.Base(path)), msgNormal)
	go func() {
		b, bs, crlf, bom, err := editor.PrepareBig(path, nil)
		u.post(func() {
			if err != nil {
				u.status(err.Error(), msgBad)
				return
			}
			t := u.bigTab(path, b, bs)
			t.crlf, t.bom = crlf, bom
			t.saved = t.ed.Buf.Version
			u.addTab(t)
			u.status(tr("開きました: ")+path, msgNormal)
		})
	}()
}

func (u *UI) bigTab(path string, b *editor.Buffer, bs *editor.BigState) *genTab {
	t := u.newTab(path)
	t.ed.Lang = editor.LangPlain
	t.ed.SetBuffer(b)
	t.big = bs
	return t
}

// restoreBig brings back a huge tab from state.json, unsaved edits included.
func (u *UI) restoreBig(ts GenTabSave, at int) {
	go func() {
		b, bs, crlf, bom, err := editor.PrepareBig(ts.Path, &editor.BigReuse{Copy: ts.Big, Backup: ts.Backup, Size: ts.BigSize, Mod: ts.BigMod, CRLF: ts.CRLF, BOM: ts.BOM})
		var add []byte
		if err == nil && ts.Backup != "" {
			if add, err = os.ReadFile(filepath.Join(backupDir(), filepath.Base(ts.Backup))); err == nil {
				err = b.RestorePieces(add, ts.Pieces)
			}
		}
		u.post(func() {
			g := &u.gen
			g.restoring = slices.DeleteFunc(g.restoring, func(r GenTabSave) bool { return r.Path == ts.Path })
			if err != nil {
				u.status(trf("%s を開けません: %v", filepath.Base(ts.Path), err), msgBad)
				return
			}
			t := u.bigTab(ts.Path, b, bs)
			t.crlf, t.bom = crlf, bom
			t.saved = t.ed.Buf.Version
			if ts.Backup != "" {
				t.saved = -1
				t.backup = filepath.Base(ts.Backup)
				bs.MarkRestored(b, len(add))
				t.backupVer = t.ed.Buf.Version
			}
			t.ed.PlaceCaret(ts.Caret)
			g.tabs = append(g.tabs, t)
			if at == g.cur || len(g.tabs) == 1 {
				g.cur = len(g.tabs) - 1
				u.selectTab(g.cur)
			}
		})
	}()
}

// saveBigBackup writes a huge tab's unsaved edits: the added text (only the
// new part) and the piece list.
func (t *genTab) saveBigBackup() bool {
	if t.backup == "" {
		t.backup = fmt.Sprintf("big-%d.add", time.Now().UnixNano())
		t.big.ForgetBackup()
	}
	os.MkdirAll(backupDir(), 0o755)
	return t.big.SaveBackup(&t.ed.Buf, filepath.Join(backupDir(), t.backup))
}
