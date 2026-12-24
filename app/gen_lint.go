package main

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/op"

	"radgin/core"
)

// ---------------------------------------------------------------- external checkers
//
// The installed checkers for the current tab's file (core.LintPlans) run for
// a moment: those reading the text a little after typing stops, those
// reading the file once it is saved. Their marks stay with the tab.

const (
	genLintDelay     = 500 * time.Millisecond  // after typing stops, for the checkers that read the text
	genLintFileDelay = 1200 * time.Millisecond // for those that read the saved file (javac, go build ...): they start slowly
	genLintMax       = 2 << 20                 // larger files go unchecked
)

// tabLint is a tab's checkers.
type tabLint struct {
	key  string // the file and settings they were chosen for
	runs []*lintState
}

type lintState struct {
	run       *core.LintRun
	doneVer   int // the buffer version last checked (or being checked); -1 none
	seenVer   int
	doneSave  int // u.lintSaves when it was last checked, for those that read the files
	seenSave  int
	changedAt time.Time
	cancel    context.CancelFunc
	failed    bool // its failure was reported
}

// syncGenLint runs every frame.
func (u *UI) syncGenLint(gtx layout.Context) {
	t := u.curTab()
	if t == nil || t.nb != nil || t.big != nil {
		return
	}
	if u.cfg.NoLiveCheck || t.path == "" || t.ed.Buf.NBytes > genLintMax {
		u.stopTabLint(t)
		return
	}
	l := &t.lint
	key := t.path + "\x00" + strconv.Itoa(u.lintGen)
	switch strings.ToLower(filepath.Ext(t.path)) {
	case ".py", ".pyw", ".pyi":
		key += "\x00" + u.eng.PythonChoice() // chosen again when the Python scan finds one
	}
	if l.key != key {
		u.stopTabLint(t)
		l.key = key
		for _, r := range u.eng.LintPlans(t.path) {
			l.runs = append(l.runs, &lintState{run: r, doneVer: -1, seenVer: -1})
		}
	}
	for _, s := range l.runs {
		u.stepLint(gtx, t, s)
	}
}

func (u *UI) stepLint(gtx layout.Context, t *genTab, s *lintState) {
	v, saves := t.ed.Buf.Version, 0
	if !s.run.Stdin {
		saves = u.lintSaves[strings.ToLower(filepath.Ext(t.path))]
	}
	if v == s.doneVer && saves == s.doneSave || !s.run.Stdin && t.dirty() {
		return // checked already; or it reads the file, which is checked once saved
	}
	if s.doneVer >= 0 { // a file's first check comes at once
		// wait for typing to pause: the autosave saves a file several times
		// while it is typed, and a compiler started for each would never finish
		delay := genLintDelay
		if !s.run.Stdin {
			delay = genLintFileDelay
		}
		if v != s.seenVer || saves != s.seenSave {
			s.seenVer, s.seenSave, s.changedAt = v, saves, gtx.Now
		}
		if due := s.changedAt.Add(delay); gtx.Now.Before(due) {
			gtx.Execute(op.InvalidateCmd{At: due})
			return
		}
	}
	s.doneVer, s.doneSave = v, saves
	if s.cancel != nil {
		s.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	run, src, key := s.run, t.ed.Text(), t.lint.key
	go func() {
		ds, err := run.Run(ctx, src)
		u.post(func() {
			if ctx.Err() == nil && t.lint.key == key {
				u.lintDone(t, s, v, ds, err)
			}
		})
	}()
}

// noteLintSave: a file was saved, so the others of its kind are checked
// again when they are next shown.
func (u *UI) noteLintSave(path string) {
	if u.lintSaves == nil {
		u.lintSaves = map[string]int{}
	}
	u.lintSaves[strings.ToLower(filepath.Ext(path))]++
}

func (u *UI) lintDone(t *genTab, s *lintState, v int, ds []core.Diagnostic, err error) {
	var le *core.LintError
	switch {
	case errors.Is(err, core.ErrLintMissing):
		u.stopTabLint(t) // choose again: the next checker of its group
		return
	case errors.As(err, &le):
		if !s.failed {
			s.failed = true
			u.status(le.Error(), msgBad)
		}
		return
	case err != nil:
		return
	}
	s.failed = false
	if t.ed.Buf.Version != v {
		return // the text changed meanwhile; the next check has it
	}
	t.ed.SetToolDiagnostics(s.run.Key(), s.run.Name, ds)
	if s.run.Names {
		t.ed.SetNamesChecked(true)
	}
}

// stopTabLint ends a tab's checks and removes their marks.
func (u *UI) stopTabLint(t *genTab) {
	l := &t.lint
	if l.key == "" && len(l.runs) == 0 {
		return
	}
	for _, s := range l.runs {
		if s.cancel != nil {
			s.cancel()
		}
	}
	t.ed.ClearToolDiagnostics()
	t.ed.SetNamesChecked(false)
	*l = tabLint{}
}
