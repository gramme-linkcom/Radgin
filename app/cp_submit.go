package main

import (
	"fmt"
	"io"
	"os/exec"
	"strings"

	"gioui.org/io/clipboard"
	"gioui.org/layout"

	"radgin/core"
)

// submitURL is the AtCoder submit page with the task preselected.
func submitURL(taskURL string) string {
	c := contestOf(taskURL)
	if c == "" || !strings.Contains(taskURL, "atcoder.jp/") {
		return ""
	}
	return "https://atcoder.jp/contests/" + c + "/submit?taskScreenName=" + taskKey(taskURL)
}

func openURL(u string) {
	exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start()
}

// copyForSubmit puts the code on the clipboard and opens the submit page;
// submitting stays with the user.
func (u *UI) copyForSubmit(gtx layout.Context) {
	code := u.ed.Text()
	if u.cfg.ExpandACL && strings.Contains(code, "atcoder/") {
		if dir := u.aclDir(); dir == "" {
			u.status(tr("ACL の場所が分かりません（ビルドオプションに -I でフォルダーを指定してください）"), msgBad)
			return
		} else if out, _, err := expandACL(code, dir); err != nil {
			u.status(tr("ACL を展開できません: ")+err.Error(), msgBad)
			return
		} else {
			code = out
		}
	}
	gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(code))})
	if p := u.S.Problem; p != nil {
		if s := submitURL(p.URL); s != "" {
			openURL(s)
			u.status(tr("コードをコピーしました。提出ページを開きます（貼り付けて提出してください）"), msgGood)
			return
		}
	}
	u.status(tr("コードをコピーしました"), msgGood)
}

// usage formats a run's time and memory ("123 ms · 4.5 MB"); over reports
// whether the memory exceeds the problem's limit.
func (u *UI) usage(r *core.RunResult) (s string, over bool) {
	s = fmt.Sprintf("%d ms", r.TimeMs)
	if r.MemKB > 0 {
		mb := float64(r.MemKB) / 1024
		if mb < 10 {
			s += fmt.Sprintf(" · %.1f MB", mb)
		} else {
			s += fmt.Sprintf(" · %.0f MB", mb)
		}
		if p := u.S.Problem; p != nil && p.MemoryMB > 0 && mb > float64(p.MemoryMB) {
			over = true
		}
	}
	return s, over
}
