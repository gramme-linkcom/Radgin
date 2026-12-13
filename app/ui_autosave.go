package main

import (
	"time"

	"gioui.org/layout"
	"gioui.org/op"
)

// Auto save (ファイル > 自動保存, or the settings), as VS Code's "afterDelay":
// a file that has a name is written 0.1 s after its last change (as good as at once, yet a burst of typing is one write). Untitled
// tabs keep asking for a name, and huge files are left to Ctrl+S (writing
// them takes a while).

const autoSaveDelay = 100 * time.Millisecond

// autoSaveMark follows one file's version while it waits to be saved.
type autoSaveMark struct {
	ver  int       // the version last seen
	at   time.Time // when it was first seen
	done int       // the version written (or tried): not again until it changes
}

// due: the text has not changed for the delay since ver appeared. Until then
// a frame is asked for at the time it will be.
func (m *autoSaveMark) due(gtx layout.Context, ver int) bool {
	if ver != m.ver {
		m.ver, m.at = ver, gtx.Now
	}
	if m.done == ver && !m.at.IsZero() {
		return false
	}
	if at := m.at.Add(autoSaveDelay); gtx.Now.Before(at) {
		gtx.Execute(op.InvalidateCmd{At: at})
		return false
	}
	m.done = ver // a failed write is reported once, not every second
	return true
}

func (u *UI) toggleAutoSave() {
	u.cfg.AutoSave = !u.cfg.AutoSave
	if err := u.eng.SaveSettings(u.cfg); err != nil {
		u.status(err.Error(), msgBad)
	}
	if u.cfg.AutoSave {
		u.status(tr("自動保存: オン（変更するとすぐ保存）"), msgNormal)
	} else {
		u.status(tr("自動保存: オフ"), msgNormal)
	}
}

// autoSave writes the files whose changes have settled.
func (u *UI) autoSave(gtx layout.Context) {
	if !u.cfg.AutoSave {
		return
	}
	if u.mode == modeCP {
		if u.S.Path != "" && u.S.Dirty && u.cpAuto.due(gtx, u.ed.Buf.Version) {
			u.writeCPFile(true)
		}
		return
	}
	for _, t := range u.gen.tabs {
		if t.path == "" || !t.dirty() || t.big != nil || t.hex != nil || t.data != nil || t.pdf != nil {
			continue
		}
		ver := t.ed.Buf.Version
		if t.nb != nil {
			ver = t.nb.ver
		} else if t.ed.Buf.NBytes > 8<<20 {
			continue
		}
		if t.auto.due(gtx, ver) {
			u.saveTab(t, true)
		}
	}
}
