package main

import (
	"fmt"
	"image"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"radgin/theme"
)

// ---------------------------------------------------------------- time left in the running contest

type contestTimes struct {
	start, end time.Time // zero until fetched (or when unknown)
}

// currentContest is the AtCoder contest of the loaded problem.
func (u *UI) currentContest() string {
	if p := u.S.Problem; p != nil && strings.Contains(p.URL, "atcoder.jp/") {
		return contestOf(p.URL)
	}
	return ""
}

// contestTimer shows "abc488 残り 1:23:45" in the toolbar while the loaded
// problem's contest is running. Each contest's times are fetched once.
func (u *UI) contestTimer(gtx layout.Context) layout.Dimensions {
	c := u.currentContest()
	if c == "" || u.wait != nil {
		return layout.Dimensions{}
	}
	if u.ctimes == nil {
		u.ctimes = map[string]*contestTimes{}
	}
	t, ok := u.ctimes[c]
	if !ok {
		t = &contestTimes{}
		u.ctimes[c] = t
		go func() {
			s, e, err := u.eng.ContestTimes(c)
			if err == nil {
				u.post(func() { t.start, t.end = s, e })
			}
		}()
		return layout.Dimensions{}
	}
	now := time.Now()
	if t.end.IsZero() || now.Before(t.start) || !now.Before(t.end) {
		return layout.Dimensions{}
	}
	left := t.end.Sub(now)
	col := theme.Amber
	if left < 10*time.Minute {
		col = theme.WA
	}
	s := fmt.Sprintf(tr("%s 残り %s"), c, clock(left))
	if left >= 24*time.Hour {
		s = fmt.Sprintf(tr("%s 残り %d日 %s"), c, int(left.Hours())/24, clock(left%(24*time.Hour)))
	}
	gtx.Execute(op.InvalidateCmd{At: now.Truncate(time.Second).Add(time.Second)})
	h := gtx.Dp(28)
	d := centerY(gtx, h, func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, u.f.Shaper, u.f.Mono, 12, col, s)
	})
	return layout.Dimensions{Size: image.Pt(d.Size.X+gtx.Dp(12), h)}
}
