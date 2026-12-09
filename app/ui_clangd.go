package main

import (
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/op"

	"radgin/core"
	"radgin/cxx"
	"radgin/editor"
)

// ---------------------------------------------------------------- clangd glue
//
// With "use clangd" on, completions come from clangd (the built-in ones show
// first and are replaced when its answer arrives) and its errors and
// warnings are drawn in the editor while typing.

const (
	clangdSyncDelay = 400 * time.Millisecond
	// clangd is the big memory user, so it is shut down after this long
	// without edits and started again (about a second) on the next one.
	clangdIdle = 3 * time.Minute
)

type lsState struct {
	cd        *core.Clangd
	starting  bool
	syncVer   int // editor buffer version last sent
	seenVer   int
	changedAt time.Time
	lastUse   time.Time
	sleeping  bool // stopped for being idle; wakes on the next edit
	sleepVer  int
}

func (u *UI) applyClangdSetting() {
	if u.cfg.UseClangd {
		u.startClangd()
	} else {
		u.stopClangd()
	}
}

func (u *UI) startClangd() {
	if u.ls.cd != nil || u.ls.starting {
		return
	}
	u.ls.starting = true
	go func() {
		cd, err := u.eng.StartClangd()
		u.post(func() {
			u.ls.starting = false
			if err != nil {
				u.status(err.Error(), msgBad)
				return
			}
			if !u.cfg.UseClangd || u.ls.cd != nil {
				go cd.Close()
				return
			}
			u.ls.cd = cd
			u.ls.syncVer = -1
			u.ls.lastUse = time.Now()
			cd.OnDiagnostics = func(ds []core.Diagnostic) {
				u.post(func() {
					if u.ls.cd == cd && !u.dbg.active {
						u.ed.SetLiveDiagnostics(ds)
					}
				})
			}
			u.ed.Remote = func(text string, line, col int, done func([]editor.CompItem)) {
				ver := u.ed.Buf.Version
				go func() {
					items, err := cd.Complete(ver, text, line, col)
					if err != nil {
						return
					}
					conv := lspItems(items)
					u.post(func() { done(conv) })
				}()
			}
		})
	}()
}

func (u *UI) stopClangd() {
	u.ls.sleeping = false
	if u.ls.cd == nil {
		return
	}
	u.sleepClangd()
	u.ed.SetLiveDiagnostics(nil)
}

// sleepClangd stops clangd but keeps its last errors on screen.
func (u *UI) sleepClangd() {
	cd := u.ls.cd
	if cd == nil {
		return
	}
	u.ls.cd = nil
	u.ed.Remote = nil
	go cd.Close()
}

// syncClangd sends the code to clangd once typing pauses; it runs every frame.
func (u *UI) syncClangd(gtx layout.Context) {
	v := u.ed.Buf.Version
	if u.ls.sleeping && v != u.ls.sleepVer && u.cfg.UseClangd {
		u.ls.sleeping = false
		u.startClangd()
	}
	cd := u.ls.cd
	if cd == nil {
		return
	}
	if v == u.ls.syncVer {
		idleAt := u.ls.lastUse.Add(clangdIdle)
		if gtx.Now.After(idleAt) && !u.dbg.active {
			u.ls.sleeping, u.ls.sleepVer = true, v
			u.sleepClangd()
		} else {
			gtx.Execute(op.InvalidateCmd{At: idleAt.Add(time.Second)})
		}
		return
	}
	u.ls.lastUse = gtx.Now
	if v != u.ls.seenVer {
		u.ls.seenVer, u.ls.changedAt = v, gtx.Now
	}
	if due := u.ls.changedAt.Add(clangdSyncDelay); gtx.Now.Before(due) {
		gtx.Execute(op.InvalidateCmd{At: due})
		return
	}
	u.ls.syncVer = v
	text := u.ed.Text()
	go cd.Update(v, text)
}

// lspItems converts clangd's answer for the editor's list.
func lspItems(items []core.LSPItem) []editor.CompItem {
	out := make([]editor.CompItem, 0, len(items))
	for _, it := range items {
		ci := editor.CompItem{Label: it.Label, Detail: it.Detail, Body: it.Insert}
		switch it.Kind {
		case 2, 3, 4: // method, function, constructor
			ci.Kind = editor.CompMethod
			if it.Kind == 3 {
				ci.Kind = editor.CompFunc
			}
			if params, ok := strings.CutPrefix(it.Label, it.Insert); ok && strings.HasPrefix(params, "(") {
				ci.Body = cxx.CallSnippet(it.Insert, params)
			}
		case 5, 10: // field, property
			ci.Kind = editor.CompField
		case 6, 21: // variable, constant
			ci.Kind = editor.CompVar
		case 7, 8, 22, 25: // class, interface, struct, type parameter
			ci.Kind = editor.CompType
		case 14:
			ci.Kind = editor.CompKeyword
		default:
			ci.Kind = editor.CompWord
		}
		out = append(out, ci)
	}
	return out
}
