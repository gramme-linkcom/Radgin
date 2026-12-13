package main

import (
	"fmt"
	"strings"
	"time"
)

// ---------------------------------------------------------------- "it finished" notifications
//
// A terminal command or a notebook cell that ran for a while tells the user
// when it ends, if Radgin is not in front: a Windows notification, and the
// taskbar button flashes.

const notifyAfter = 10 * time.Second

func (u *UI) notifyDone(what string, took time.Duration) {
	if u.cfg.NoNotify || appInFront.Load() || took < notifyAfter {
		return
	}
	body := fmt.Sprintf("%s（%s）", what, took.Round(time.Second))
	go sysNotify(tr("Radgin: 終わりました"), body)
	if u.hwnd != 0 {
		h := u.hwnd
		u.w.Run(func() { flashWindow(h) })
	}
}

// looksLikePrompt: the text before the caret ends as a shell prompt does
// ("PS C:\x> ", "user@host:~$ ", "C:\x>").
func looksLikePrompt(s string) bool {
	s = strings.TrimRight(s, " ")
	if len(s) < 2 {
		return false
	}
	switch s[len(s)-1] {
	case '>', '$', '#', '%':
		return true
	}
	return false
}
