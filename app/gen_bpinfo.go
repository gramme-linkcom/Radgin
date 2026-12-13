package main

import (
	"strings"

	"gioui.org/layout"

	"radgin/core"
	"radgin/editor"
)

// ---------------------------------------------------------------- breakpoint conditions, function breakpoints
//
// A breakpoint can carry a condition, a hit count or a log message (the
// editor keeps them with the line; the debuggers do the rest), and the
// debugger can stop at functions by name and when an exception is thrown.

func specOf(b editor.BPInfo) core.BPSpec {
	return core.BPSpec{Cond: strings.TrimSpace(b.Cond), Log: strings.TrimSpace(b.Log), Hit: strings.TrimSpace(b.Hit)}
}

func specsOf(m map[int]editor.BPInfo) map[int]core.BPSpec {
	if len(m) == 0 {
		return nil
	}
	out := make(map[int]core.BPSpec, len(m))
	for l, b := range m {
		out[l] = specOf(b)
	}
	return out
}

// cpBreakpointSpecs: what the competitive mode's breakpoints carry.
func (u *UI) cpBreakpointSpecs() map[int]core.BPSpec { return specsOf(u.ed.BreakpointInfos()) }

// allBreakpointSpecs: what the breakpoints of the open code files carry.
func (u *UI) allBreakpointSpecs() map[string]map[int]core.BPSpec {
	m := map[string]map[int]core.BPSpec{}
	for _, t := range u.gen.tabs {
		if t.path != "" && t.nb == nil {
			if s := specsOf(t.ed.BreakpointInfos()); len(s) > 0 {
				m[t.path] = s
			}
		}
	}
	return m
}

// syncBreakpoints sends a file's breakpoints (with their extras) to the
// running general-mode debug session.
func (u *UI) syncBreakpoints(path string, ed *editor.CodeEditor) {
	if s := u.gdbg.s; s != nil && path != "" {
		s.SetBPInfo(path, specsOf(ed.BreakpointInfos()))
		s.SetBreakpoints(path, ed.Breakpoints())
	}
}

// editBreakpoint asks for one extra of the breakpoint on the caret's line:
// kind is "cond", "hit" or "log". An empty answer takes it off.
func (u *UI) editBreakpoint(kind string) {
	ed := u.cur()
	if ed == nil || u.mode == modeGen && (u.curTab() == nil || u.curTab().nb != nil) {
		u.status(tr("コードのファイルを開いてください"), msgNormal)
		return
	}
	line := ed.CaretLine() + 1
	cur, _ := ed.BreakpointInfoAt(line)
	hint, initial := "", ""
	switch kind {
	case "cond":
		hint, initial = tr("条件（例: i == 100）— この式が真のときだけ止まる。空にすると外します"), cur.Cond
	case "hit":
		hint, initial = tr("ヒット回数（例: 5 は 5 回目から止まる、>5 は 6 回目から）。空にすると外します"), cur.Hit
	default:
		hint, initial = tr("ログポイント（例: i = {i}）— 止まらずにメッセージを出す。空にすると外します"), cur.Log
	}
	u.askText(hint, initial, func(v string) {
		v = strings.TrimSpace(v)
		switch kind {
		case "cond":
			cur.Cond = v
		case "hit":
			if v != "" {
				if _, ok := (core.BPSpec{Hit: v}).HitSkip(); !ok {
					u.status(tr("ヒット回数は 5・>=5・>5 のように数字で書いてください"), msgBad)
					return
				}
			}
			cur.Hit = v
		default:
			cur.Log = v
		}
		if cur.Log != "" && (cur.Cond != "" || cur.Hit != "") && kind == "log" {
			// a logpoint with a condition prints only when the condition holds
			u.status(tr("ログポイントと条件・ヒット回数を一緒に使うと、その条件のときだけ表示します"), msgNormal)
		}
		ed.SetBreakpointInfo(line, cur)
		u.stateDirty = true
		if cur.Plain() {
			u.status(tr("ブレークポイントの条件を外しました"), msgNormal)
		} else {
			u.status(strings.TrimSpace(strings.Join(bpWords(cur), " ・ ")), msgNormal)
		}
	})
}

// bpWords describes what a breakpoint carries, for the status bar.
func bpWords(b editor.BPInfo) []string {
	var w []string
	if b.Cond != "" {
		w = append(w, tr("条件: ")+b.Cond)
	}
	if b.Hit != "" {
		w = append(w, tr("ヒット回数: ")+b.Hit)
	}
	if b.Log != "" {
		w = append(w, tr("ログ: ")+b.Log)
	}
	return w
}

// pickFuncBreakpoints lists the function breakpoints (choose one to remove
// it) and offers to add one.
func (u *UI) pickFuncBreakpoints() {
	items := []palItem{{label: tr("＋ 関数ブレークポイントを追加…"), run: func(layout.Context) {
		u.askText(tr("関数名（例: main, Solver::solve）"), "", func(v string) { u.addFuncBreakpoint(v) })
	}}}
	for _, n := range u.S.FuncBPs {
		n := n
		items = append(items, palItem{label: n, detail: tr("選ぶと削除"), run: func(layout.Context) { u.removeFuncBreakpoint(n) }})
	}
	u.pickFrom(tr("関数ブレークポイント"), items)
}

func (u *UI) addFuncBreakpoint(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	for _, n := range u.S.FuncBPs {
		if n == name {
			return
		}
	}
	u.S.FuncBPs = append(u.S.FuncBPs, name)
	u.afterFuncBreakpoints(trf("関数 %s にブレークポイントを置きました", name))
}

func (u *UI) removeFuncBreakpoint(name string) {
	var keep []string
	for _, n := range u.S.FuncBPs {
		if n != name {
			keep = append(keep, n)
		}
	}
	u.S.FuncBPs = keep
	u.afterFuncBreakpoints(trf("関数 %s のブレークポイントを外しました", name))
}

func (u *UI) afterFuncBreakpoints(msg string) {
	u.stateDirty = true
	if s := u.gdbg.s; s != nil {
		s.SetFunctionBreakpoints(u.S.FuncBPs)
	}
	u.status(msg, msgNormal)
}

// toggleStopOnException turns "stop when an exception is thrown" on or off.
func (u *UI) toggleStopOnException() {
	u.S.StopOnException = !u.S.StopOnException
	u.stateDirty = true
	if s := u.gdbg.s; s != nil {
		s.SetExceptionBreakpoints(u.S.StopOnException)
	}
	if u.S.StopOnException {
		u.status(tr("例外が投げられたときに止まります（C++ の throw・Python の例外）"), msgNormal)
	} else {
		u.status(tr("例外では止まらないようにしました"), msgNormal)
	}
}
