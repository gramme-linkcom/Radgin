package main

import (
	"context"
	"errors"
	"strconv"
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
	genLintDelay = 500 * time.Millisecond
	genLintMax   = 2 << 20 // larger files go unchecked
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
	if key := t.path + "\x00" + strconv.Itoa(u.lintGen); l.key != key {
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
	v := t.ed.Buf.Version
	if s.run.Stdin {
		if v == s.doneVer {
			return
		}
		if s.doneVer >= 0 { // a file's first check comes at once
			if v != s.seenVer {
				s.seenVer, s.changedAt = v, gtx.Now
			}
			if due := s.changedAt.Add(genLintDelay); gtx.Now.Before(due) {
				gtx.Execute(op.InvalidateCmd{At: due})
				return
			}
		}
	} else if t.dirty() || v == s.doneVer {
		return // it reads the file: checked once saved
	}
	s.doneVer = v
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
