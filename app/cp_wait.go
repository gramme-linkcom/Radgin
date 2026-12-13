package main

import (
	"errors"
	"fmt"
	"image"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/op"

	"radgin/core"
	"radgin/theme"
)

// ---------------------------------------------------------------- waiting for a contest to start

type contestWait struct {
	query   string // what to fetch at the start (contest id or problem)
	contest string
	start   time.Time
}

const (
	waitDelay    = 2 * time.Second // AtCoder needs a moment to open the pages
	waitRetry    = 3 * time.Second
	waitMaxTries = 10
)

// waitIfNotStarted schedules query for the contest's start when err says the
// contest has not begun; it reports whether it did.
func (u *UI) waitIfNotStarted(err error, query string) bool {
	var ns *core.NotStartedError
	if !errors.As(err, &ns) {
		// right after the start the pages may still 404: keep retrying a bit
		if u.waitTries > 0 && u.waitTries < waitMaxTries {
			u.waitTries++
			u.wait = &contestWait{query: query, start: time.Now().Add(waitRetry - waitDelay)}
			u.status(fmt.Sprintf(tr("まだ問題が見えません。再試行します（%d/%d）"), u.waitTries, waitMaxTries), msgNormal)
			return true
		}
		u.waitTries = 0
		return false
	}
	u.wait = &contestWait{query: query, contest: ns.Contest, start: ns.Start}
	u.status(fmt.Sprintf(tr("%s の開始（%s）を待っています。始まったら自動で取得します（Esc でやめる）"),
		ns.Contest, ns.Start.Local().Format("1/2 15:04")), msgNormal)
	return true
}

// tickWait fires the pending fetch once the contest has started and keeps a
// one-second redraw going for the countdown.
func (u *UI) tickWait(gtx layout.Context) {
	w := u.wait
	if w == nil {
		return
	}
	at := w.start.Add(waitDelay)
	now := time.Now()
	if now.Before(at) {
		next := now.Truncate(time.Second).Add(time.Second)
		if at.Before(next) {
			next = at
		}
		gtx.Execute(op.InvalidateCmd{At: next})
		return
	}
	if u.busy {
		gtx.Execute(op.InvalidateCmd{At: now.Add(200 * time.Millisecond)})
		return
	}
	u.wait = nil
	if u.waitTries == 0 {
		u.waitTries = 1
	}
	u.fetchEd.SetText(w.query)
	u.fetch()
	// fetch() clears the wait state; keep counting retries
	if u.waitTries == 0 {
		u.waitTries = 1
	}
}

// waitLabel shows the countdown in the toolbar.
func (u *UI) waitLabel(gtx layout.Context) layout.Dimensions {
	w := u.wait
	if w == nil {
		return layout.Dimensions{}
	}
	left := time.Until(w.start)
	var s string
	switch {
	case w.contest == "":
		s = tr("再試行待ち…")
	case left <= 0:
		s = trf("%s 開始！取得中…", w.contest)
	case left >= 24*time.Hour:
		s = fmt.Sprintf(tr("%s 開始まで %d日 %s"), w.contest, int(left.Hours())/24, clock(left%(24*time.Hour)))
	default:
		s = fmt.Sprintf(tr("%s 開始まで %s"), w.contest, clock(left))
	}
	h := gtx.Dp(28)
	d := centerY(gtx, h, func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, u.f.Shaper, u.f.Mono, 12, theme.Amber, s)
	})
	return layout.Dimensions{Size: image.Pt(d.Size.X+gtx.Dp(12), h)}
}

func clock(d time.Duration) string {
	t := int(d.Round(time.Second) / time.Second)
	if t >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", t/3600, t/60%60, t%60)
	}
	return fmt.Sprintf("%d:%02d", t/60, t%60)
}

// ---------------------------------------------------------------- AtCoder session (settings)

// cleanSession accepts the bare cookie value or "REVEL_SESSION=…".
func cleanSession(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "REVEL_SESSION=")
	return strings.Trim(s, `"; `)
}

// checkLogin asks AtCoder who the session in the settings field belongs to.
func (u *UI) checkLogin() {
	sess := cleanSession(u.sEd["session"].Text())
	if sess == "" {
		u.sWho = tr("未設定です（開催中でも公開されている問題は取得できます）")
		return
	}
	u.sWho = tr("確認中…")
	go func() {
		e := core.New()
		s := u.eng.GetSettings()
		s.AtCoderSession = sess
		e.UseSettings(s)
		name, err := e.WhoAmI()
		u.post(func() {
			switch {
			case err != nil:
				u.sWho = tr("確認できません: ") + err.Error()
			case name == "":
				u.sWho = tr("ログインしていません（セッションが古いか、値が違います）")
			default:
				u.sWho = trf("✓ %s としてログイン中", name)
			}
		})
	}()
}

func (u *UI) sessionRow(gtx layout.Context) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return u.field(gtx, u.sEd["session"], fieldOpt{mono: true, size: 12, hint: tr("REVEL_SESSION の値（空なら未ログイン）")})
				}),
				hspace(8),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return u.button(gtx, &u.bSWho, btnOpt{kind: bkKey, text: tr("確認"), textSz: 12})
				}),
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			c := theme.Fg3
			txt := tr("開催中のコンテストを取得するためのものです。ブラウザで AtCoder にログインし、開発者ツール（F12）→ Application → Cookies → atcoder.jp の REVEL_SESSION の値を貼り付けます。パスワードと同じくらい大事な値なので、人に見せないでください。")
			if u.sWho != "" {
				txt = u.sWho
				if strings.HasPrefix(u.sWho, "✓") {
					c = theme.AC
				} else if u.sWho != tr("確認中…") {
					c = theme.WA
				}
			}
			return layout.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, 11, c, txt)
			})
		}),
	)
}
