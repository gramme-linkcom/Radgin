package main

import (
	"image"
	"strings"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"

	"radgin/theme"
)

// ---------------------------------------------------------------- Git: staging and committing
//
// Each changed file has a +/− button (stage / unstage). The message box and
// コミット commit what is staged; when nothing is, everything is staged first
// (as VS Code's smart commit does). Ctrl+Enter in the box commits too.

type gitCommitUI struct {
	msg     widget.Editor
	bCommit widget.Clickable
	bPush   widget.Clickable
	stage   []widget.Clickable
	running bool
}

// gitRun runs git in the folder in the background, then reads the status again.
func (u *UI) gitRun(okMsg string, args ...[]string) {
	gc := &u.git.commit
	if gc.running {
		return
	}
	gc.running = true
	root := u.gen.root
	go func() {
		var err error
		var out []byte
		for _, a := range args {
			if out, err = gitCmd(root, a...); err != nil {
				break
			}
		}
		u.post(func() {
			gc.running = false
			if err != nil {
				msg := strings.TrimSpace(string(out))
				if msg == "" {
					msg = err.Error()
				}
				u.status("git: "+firstLine(msg), msgBad)
			} else if okMsg != "" {
				u.status(okMsg, msgGood)
			}
			u.gitStatus()
		})
	}()
}

func firstLine(s string) string {
	l, _, _ := strings.Cut(s, "\n")
	return l
}

func (u *UI) gitCommit() {
	gc := &u.git.commit
	msg := strings.TrimSpace(gc.msg.Text())
	if msg == "" {
		u.status(tr("コミットのメッセージを書いてください"), msgNormal)
		return
	}
	staged := false
	for _, f := range u.git.files {
		staged = staged || f.staged
	}
	var steps [][]string
	if !staged {
		steps = append(steps, []string{"add", "-A"})
	}
	steps = append(steps, []string{"commit", "-m", msg})
	gc.msg.SetText("")
	u.gitRun(tr("コミットしました: ")+firstLine(msg), steps...)
}

// gitCommitBox draws the message box and buttons; it returns its height.
func (u *UI) gitCommitBox(gtx layout.Context, y int) int {
	gc := &u.git.commit
	size := gtx.Constraints.Max
	pad := gtx.Dp(10)
	for {
		ev, ok := gtx.Event(key.Filter{Focus: &gc.msg, Name: key.NameReturn, Required: key.ModShortcut})
		if !ok {
			break
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			u.gitCommit()
		}
	}
	editorChanged(gtx, &gc.msg)
	if gc.bCommit.Clicked(gtx) {
		u.gitCommit()
	}
	if gc.bPush.Clicked(gtx) {
		u.gitRun(tr("プッシュしました"), []string{"push"})
	}
	theme.At(gtx, pad, y, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Max.X = size.X - 2*pad
		return u.field(gtx, &gc.msg, fieldOpt{size: 12.5, hint: tr("メッセージ（Ctrl+Enter でコミット）")})
	})
	y += gtx.Dp(32)
	label := tr("✓ コミット")
	if gc.running {
		label = tr("実行中…")
	}
	bw := size.X - 2*pad - gtx.Dp(76)
	theme.At(gtx, pad, y, func(gtx layout.Context) layout.Dimensions {
		return u.button(gtx, &gc.bCommit, btnOpt{text: label, textSz: 12, minW: unit.Dp(float32(bw) / gtx.Metric.PxPerDp), kind: bkSolid})
	})
	theme.At(gtx, size.X-pad-gtx.Dp(70), y, func(gtx layout.Context) layout.Dimensions {
		return u.button(gtx, &gc.bPush, btnOpt{text: tr("↑ プッシュ"), textSz: 11.5, minW: 70})
	})
	return gtx.Dp(32) + gtx.Dp(32)
}

// stageBtn is the +/− at the right of a changed file's row.
func (u *UI) stageBtn(gtx layout.Context, i int, f gitFile, x, rowH int) {
	gc := &u.git.commit
	for len(gc.stage) <= i {
		gc.stage = append(gc.stage, widget.Clickable{})
	}
	b := &gc.stage[i]
	if b.Clicked(gtx) {
		if f.staged {
			u.gitRun("", []string{"restore", "--staged", "--", f.rel})
		} else {
			u.gitRun("", []string{"add", "--", f.rel})
		}
	}
	sym, col := "+", theme.Fg3
	if f.staged {
		sym, col = "−", theme.RGB(0x73c991)
	}
	theme.At(gtx, x, (rowH-gtx.Dp(20))/2, func(gtx layout.Context) layout.Dimensions {
		return b.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			r := image.Rect(0, 0, gtx.Dp(20), gtx.Dp(20))
			if b.Hovered() {
				theme.FillRound(gtx, r, gtx.Dp(3), theme.Bg3)
			}
			theme.At(gtx, gtx.Dp(6), gtx.Dp(1), func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.Mono, 13, col, sym)
			})
			pointer.CursorPointer.Add(gtx.Ops)
			return layout.Dimensions{Size: r.Max}
		})
	})
}
