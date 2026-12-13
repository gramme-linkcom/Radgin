package main

import (
	"os"
	"strconv"

	"gioui.org/layout"

	"radgin/core"
	"radgin/dap"
)

// ---------------------------------------------------------------- attach to a process (Ctrl+Alt+P)
//
// Pick the language of the program (C/C++ with gdb, Go with Delve), then the
// running process from a list that the palette's box narrows down. The
// breakpoints of that language's open files are set, the program goes on, and
// Shift+F5 lets go of it without ending it.

func (u *UI) attachProcess() {
	d := &u.gdbg
	if d.active || d.starting {
		u.status(tr("デバッグ中です。先に停止してください（Shift+F5）"), msgBad)
		return
	}
	first := "cpp"
	if t := u.curTab(); t != nil && t.nb == nil && dap.Lang(t.path) == "go" {
		first = "go"
	}
	var items []palItem
	for pass := 0; pass < 2; pass++ {
		for _, k := range dap.AttachKinds {
			k := k
			if (k.Lang == first) == (pass == 0) {
				items = append(items, palItem{label: k.Label, detail: tr("実行中のプロセスに接続します"),
					run: func(layout.Context) { u.pickProcess(k.Lang, k.Label) }})
			}
		}
	}
	u.pickFrom(tr("アタッチするプログラムの種類"), items)
}

// pickProcess lists the running processes (found in the background).
func (u *UI) pickProcess(lang, label string) {
	u.status(tr("プロセスの一覧を取得しています…"), msgNormal)
	go func() {
		ps, err := dap.Processes()
		u.post(func() {
			if err != nil {
				u.status(tr("プロセスの一覧を取得できません: ")+err.Error(), msgBad)
				return
			}
			me := os.Getpid()
			var items []palItem
			for _, p := range ps {
				if p.PID == me {
					continue
				}
				p := p
				items = append(items, palItem{label: p.Name + "  ·  PID " + strconv.Itoa(p.PID),
					run: func(layout.Context) { u.attachTo(lang, p) }})
			}
			u.status("", msgNormal)
			u.pickFrom(label+tr(": アタッチするプロセス（名前や PID で絞り込めます）"), items)
		})
	}()
}

// attachTo joins the process p with the debugger of lang.
func (u *UI) attachTo(lang string, p dap.Proc) {
	d := &u.gdbg
	if d.active || d.starting {
		return
	}
	opt := dap.Options{Funcs: u.S.FuncBPs, Exceptions: u.S.StopOnException,
		BP: map[string]map[int]core.BPSpec{}}
	bps := map[string][]int{}
	for f, lines := range u.allBreakpoints() {
		if dap.Lang(f) == lang {
			bps[f] = lines
		}
	}
	for f, m := range u.allBreakpointSpecs() {
		if dap.Lang(f) == lang {
			opt.BP[f] = m
		}
	}
	u.resetDebugView()
	u.dbgLog("console", trf("▶ %s（PID %d）にアタッチします\n", p.Name, p.PID))
	if len(bps) == 0 {
		u.dbgLog("console", tr("  ブレークポイントがありません。ソースの行番号の左をクリックして付けてください（停止は Shift+F5 でアタッチを解除します）\n"))
	}
	u.beginSession(func(setup func(*dap.Session)) (*dap.Session, error) {
		return dap.StartAttach(p.PID, lang, bps, opt, setup)
	})
}
