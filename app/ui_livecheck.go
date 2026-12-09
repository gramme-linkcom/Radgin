package main

import (
	"context"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
)

// ---------------------------------------------------------------- live errors
//
// Without clangd, errors and warnings come from "g++ -fsyntax-only" run a
// moment after typing stops: a short-lived process (under a second with the
// precompiled header), so nothing sits in memory between checks.

const liveCheckDelay = 700 * time.Millisecond

type liveCheck struct {
	seenVer   int
	changedAt time.Time
	doneVer   int // buffer version last checked (or being checked)
	cancel    context.CancelFunc
}

func (u *UI) liveCheckOn() bool {
	return !u.cfg.NoLiveCheck && !u.cfg.UseClangd && !u.dbg.active
}

// syncLiveCheck runs every frame.
func (u *UI) syncLiveCheck(gtx layout.Context) {
	lc := &u.lc
	if !u.liveCheckOn() {
		if lc.cancel != nil {
			lc.cancel()
			lc.cancel = nil
		}
		return
	}
	v := u.ed.Buf.Version
	if v == lc.doneVer {
		return
	}
	if v != lc.seenVer {
		lc.seenVer, lc.changedAt = v, gtx.Now
	}
	if due := lc.changedAt.Add(liveCheckDelay); gtx.Now.Before(due) {
		gtx.Execute(op.InvalidateCmd{At: due})
		return
	}
	lc.doneVer = v
	if lc.cancel != nil {
		lc.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	lc.cancel = cancel
	src := u.ed.Text()
	go func() {
		ds, err := u.eng.Check(ctx, src)
		if err != nil {
			return
		}
		u.post(func() {
			if ctx.Err() == nil && u.ed.Buf.Version == v && u.liveCheckOn() {
				u.ed.SetLiveDiagnostics(ds)
			}
		})
	}()
}
