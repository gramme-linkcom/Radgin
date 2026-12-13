package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"gioui.org/x/explorer"

	"radgin/core"
)

// ---------------------------------------------------------------- actions

func (u *UI) askConfirm(msg string, yes func()) { u.confirm = &confirmDlg{msg: msg, yes: yes} }

func (u *UI) newFile() {
	if !u.canSwitch() {
		return
	}
	do := func() {
		u.saveCurrentWS()
		u.applyWS(&Workspace{})
		saveWS(untitledKey, &Workspace{})
		u.fetchEd.SetText("")
	}
	if u.S.Problem != nil {
		// the problem's code stays in its own slot; only the untitled slot is reset
		if w, ok := loadWS(untitledKey); ok && strings.TrimSpace(w.Code) != "" && w.Code != u.cfg.Template {
			u.askConfirm(tr("「無題」のコードを破棄して新規作成しますか？（問題ごとのコードは残ります）"), do)
			return
		}
		do()
		return
	}
	if u.S.Dirty {
		u.askConfirm(tr("保存されていない変更があります。破棄して新規作成しますか？"), do)
		return
	}
	do()
}

func (u *UI) openFile() {
	do := func() {
		go func() {
			rc, err := u.expl.ChooseFile(".cpp", ".cc", ".cxx", ".hpp", ".h")
			if err != nil {
				if err != explorer.ErrUserDecline {
					u.post(func() { u.status(err.Error(), msgBad) })
				}
				return
			}
			defer rc.Close()
			b, err := io.ReadAll(rc)
			name := ""
			if f, ok := rc.(*os.File); ok {
				name = f.Name()
			}
			u.post(func() {
				if err != nil {
					u.status(err.Error(), msgBad)
					return
				}
				u.ed.SetText(string(b))
				u.S.Path, u.S.Dirty = name, false
				u.stateDirty = true
				u.status(tr("開きました: ")+name, msgNormal)
				u.ed.Focus()
			})
		}()
	}
	if u.S.Dirty {
		u.askConfirm(tr("保存されていない変更があります。破棄して開きますか？"), do)
		return
	}
	do()
}

// writeCPFile writes the code to the file it came from; quiet (auto save)
// reports only errors.
func (u *UI) writeCPFile(quiet bool) {
	if err := os.WriteFile(u.S.Path, []byte(u.ed.Text()), 0o644); err != nil {
		u.status(err.Error(), msgBad)
		return
	}
	u.S.Dirty = false
	u.stateDirty = true
	if !quiet {
		u.status(tr("保存しました"), msgNormal)
	}
}

func (u *UI) saveFile() {
	if u.S.Path != "" {
		u.writeCPFile(false)
		return
	}
	code := u.ed.Text()
	go func() {
		wc, err := u.expl.CreateFile("main.cpp")
		if err != nil {
			if err != explorer.ErrUserDecline {
				u.post(func() { u.status(err.Error(), msgBad) })
			}
			return
		}
		_, err = io.WriteString(wc, code)
		wc.Close()
		name := ""
		if f, ok := wc.(*os.File); ok {
			name = f.Name()
		}
		u.post(func() {
			if err != nil {
				u.status(err.Error(), msgBad)
				return
			}
			u.S.Path, u.S.Dirty = name, false
			u.stateDirty = true
			u.status(tr("保存しました: ")+name, msgNormal)
		})
	}()
}

// applyCompile shows diagnostics; returns ok.
func (u *UI) applyCompile(c core.CompileResult) bool {
	u.ed.SetDiagnostics(c.Diagnostics)
	if c.Output != "" {
		u.setLog(c.Output)
	}
	if !c.OK {
		u.tab = tabLog
		u.status(tr("コンパイルエラー"), msgBad)
	}
	return c.OK
}

func (u *UI) setLog(s string) {
	u.logText = s
	u.logSel.SetText(s)
}

func (u *UI) syncTests() {
	for i, c := range u.cards {
		if i < len(u.S.Tests) {
			u.S.Tests[i] = core.TestCase{Input: c.in.Text(), Expected: c.exp.Text()}
		}
	}
}

func (u *UI) runTests(idx []int) {
	if u.busy || u.dbg.active {
		return
	}
	u.syncTests()
	if len(u.S.Tests) == 0 {
		u.tab = tabTests
		u.status(tr("テストケースがありません"), msgBad)
		return
	}
	if idx == nil {
		for i := range u.S.Tests {
			idx = append(idx, i)
		}
	}
	u.busy = true
	u.tab = tabTests
	u.status(tr("コンパイルとテストを実行中…"), msgNormal)
	cases := make([]core.TestCase, len(idx))
	for k, i := range idx {
		cases[k] = u.S.Tests[i]
		u.cards[i].running, u.cards[i].res, u.cards[i].ce = true, nil, false
	}
	code := u.ed.Text()
	go func() {
		res := u.eng.RunTests(code, cases)
		u.post(func() {
			u.busy = false
			ok := u.applyCompile(res.Compile)
			ac := 0
			for k, i := range idx {
				if i >= len(u.cards) {
					continue
				}
				c := u.cards[i]
				c.running = false
				if !ok {
					c.ce = true
					continue
				}
				r := res.Results[k]
				c.res = &r
				c.out.SetText(r.Stdout)
				c.errOut.SetText(r.Stderr)
				if r.Verdict == "AC" {
					ac++
				}
			}
			if !ok {
				return
			}
			if len(idx) == len(u.S.Tests) && len(idx) > 0 {
				u.acDone = ac == len(idx)
				u.stateDirty = true
				if u.S.Problem != nil && len(u.tasks) > 0 {
					u.refreshSaved()
				}
			}
			if ac == len(idx) {
				u.status(fmt.Sprintf("%d/%d AC", ac, len(idx)), msgGood)
			} else {
				u.status(fmt.Sprintf("%d/%d AC", ac, len(idx)), msgBad)
			}
		})
	}()
}

func (u *UI) runCustom() {
	if u.busy || u.dbg.active {
		return
	}
	u.busy = true
	u.tab = tabRun
	u.runRes = nil
	u.status(tr("コンパイルして実行中…"), msgNormal)
	code, in := u.ed.Text(), u.runIn.Text()
	go func() {
		res := u.eng.Run(code, in)
		u.post(func() {
			u.busy = false
			if !u.applyCompile(res.Compile) {
				return
			}
			r := res.Result
			u.runRes = &r
			u.runOut.SetText(r.Stdout)
			u.runErr.SetText(r.Stderr)
			s, _ := u.usage(&r)
			u.status(tr("実行完了 ")+s, msgNormal)
		})
	}()
}

func (u *UI) build() {
	if u.busy {
		return
	}
	u.busy = true
	u.status(tr("ビルド中…"), msgNormal)
	code := u.ed.Text()
	go func() {
		c := u.eng.Compile(code)
		u.post(func() {
			u.busy = false
			if u.applyCompile(c) {
				u.status(strings.SplitN(c.Output, "\n", 2)[0], msgNormal)
				if len(c.Diagnostics) > 0 {
					u.tab = tabLog
				}
			}
		})
	}()
}

func (u *UI) fetch() {
	q := strings.TrimSpace(u.fetchEd.Text())
	if q == "" || u.busy {
		return
	}
	u.wait, u.waitTries = nil, 0
	c, ok := core.ContestID(q)
	if !ok {
		u.fetchProblem(q)
		return
	}
	u.listOrProblem(c, q)
}

// openContestList shows the problem list of contest c.
func (u *UI) openContestList(c string) { u.listOrProblem(c, "") }

// listOrProblem fetches contest c's problem list; when that fails and q is
// set, q is fetched as a problem instead.
func (u *UI) listOrProblem(c, q string) {
	if c == "" || u.busy {
		return
	}
	if c == u.taskContest && len(u.tasks) > 0 {
		u.pickOpen = !u.pickOpen
		u.refreshSaved()
		return
	}
	u.busy = true
	u.status(trf("%s の問題一覧を取得中…", c), msgNormal)
	go func() {
		tasks, err := u.eng.FetchTasks(c)
		u.post(func() {
			u.busy = false
			if err != nil {
				target := q
				if target == "" {
					target = c
				}
				if u.waitIfNotStarted(err, target) {
					return
				}
				if q == "" {
					u.status(err.Error(), msgBad)
					return
				}
				u.fetchProblem(q) // maybe it was a problem after all (abc0011)
				return
			}
			u.waitTries = 0
			u.tasks, u.taskContest, u.pickOpen = tasks, c, true
			u.refreshSaved()
			u.status(fmt.Sprintf(tr("%s — %d 問。問題を選んでください"), c, len(tasks)), msgNormal)
		})
	}()
}

// pickTask loads one problem of the listed contest.
func (u *UI) pickTask(t core.TaskRef) {
	u.pickOpen = false
	u.fetchEd.SetText(taskKey(t.URL))
	if u.openSavedTask(t.URL) {
		return
	}
	u.fetchProblem(t.URL)
}

func (u *UI) fetchProblem(q string) {
	if u.busy || !u.canSwitch() {
		return
	}
	u.busy = true
	u.status(tr("問題を取得中…"), msgNormal)
	go func() {
		r, err := u.eng.FetchSamples(q)
		u.post(func() {
			u.busy = false
			if err != nil {
				if !u.waitIfNotStarted(err, q) {
					u.status(err.Error(), msgBad)
				}
				return
			}
			u.waitTries = 0
			if !u.canSwitch() {
				return
			}
			same := u.S.Problem != nil && taskKey(u.S.Problem.URL) == taskKey(r.URL)
			saved := hasWS(taskKey(r.URL))
			u.switchProblem(&Problem{Title: r.Title, URL: r.URL, TimeLimitMs: r.TimeLimitMs, MemoryMB: r.MemoryMB, Statement: r.Statement}, r.Tests)
			u.fetchEd.SetText(taskKey(r.URL))
			u.tab = tabProblem
			msg := fmt.Sprintf(tr("%s — サンプル %d 件"), r.Title, len(r.Tests))
			if saved && !same {
				msg += tr("（保存していたコードを開きました）")
			}
			u.status(msg, msgNormal)
		})
	}()
}
