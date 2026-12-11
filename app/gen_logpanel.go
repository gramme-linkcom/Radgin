package main

import (
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"

	"radgin/theme"
)

// ---------------------------------------------------------------- the bottom panel's ログ tab
//
// Radgin's own messages that are too long for the status bar: a Jupyter
// kernel that does not start (with its stderr), a Python that cannot be
// used, and so on. Kept in memory only, the newest maxLogLines lines.

const maxLogLines = 2000

type logLine struct {
	at    time.Time
	src   string // "Jupyter", "Python"...
	text  string
	bad   bool
	first bool // the first line of an entry (shows the time and source)
}

type appLogPanel struct {
	lines  []logLine
	list   layout.List
	bClear widget.Clickable
	unseen bool // something was added while another tab was shown
}

// appLog adds an entry; a message of several lines stays together.
func (u *UI) appLog(src, text string) { u.addLog(src, text, true) }

// appInfo adds an entry that is not an error.
func (u *UI) appInfo(src, text string) { u.addLog(src, text, false) }

func (u *UI) addLog(src, text string, bad bool) {
	lp := &u.logs
	now := time.Now()
	text = strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i, l := range strings.Split(text, "\n") {
		lp.lines = append(lp.lines, logLine{at: now, src: src, text: l, bad: bad, first: i == 0})
	}
	if n := len(lp.lines) - maxLogLines; n > 0 {
		lp.lines = append(lp.lines[:0:0], lp.lines[n:]...)
	}
	if !(u.term.open && u.bottomTab == bottomLog) {
		lp.unseen = true
	}
	if u.w != nil {
		u.w.Invalidate()
	}
}

// showLog opens the bottom panel on the ログ tab.
func (u *UI) showLog() {
	u.term.open = true
	u.bottomTab = bottomLog
	u.logs.unseen = false
}

func (u *UI) logBody(gtx layout.Context) layout.Dimensions {
	lp := &u.logs
	lp.unseen = false
	size := gtx.Constraints.Max
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	if lp.bClear.Clicked(gtx) {
		lp.lines = nil
	}
	if len(lp.lines) == 0 {
		theme.At(gtx, gtx.Dp(14), gtx.Dp(8), func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg3, "Jupyter カーネルの起動エラーなど、Radgin からのお知らせがここに出ます")
		})
		return layout.Dimensions{Size: size}
	}
	lp.list.Axis = layout.Vertical
	lp.list.ScrollToEnd = true
	d := lp.list.Layout(gtx, len(lp.lines), func(gtx layout.Context, i int) layout.Dimensions {
		l := lp.lines[i]
		col := theme.Fg
		if l.bad {
			col = theme.RGB(0xe08a74)
		}
		head := strings.Repeat(" ", 20)
		if l.first {
			head = l.at.Format("15:04:05") + " [" + l.src + "]"
			if n := 20 - len([]rune(head)); n > 0 {
				head += strings.Repeat(" ", n)
			}
		}
		top := 0
		if l.first && i > 0 {
			top = 4
		}
		return layout.Inset{Left: 12, Right: 12, Top: unit.Dp(top)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, u.f.Shaper, u.f.Mono, 12.5, theme.Fg4, head)
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return theme.WrapLabel(gtx, u.f.Shaper, u.f.Mono, 12.5, col, l.text)
				}),
			)
		})
	})
	return d
}
