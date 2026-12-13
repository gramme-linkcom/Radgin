package main

import (
	"image"
	"io"
	"strings"
	"time"

	"gioui.org/io/clipboard"
	"gioui.org/io/pointer"
	"gioui.org/op"

	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"

	"radgin/theme"
)

// ---------------------------------------------------------------- the bottom panel's ログ tab
//
// A press on an entry copies it; すべてコピー copies all.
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
	bCopy  widget.Clickable
	rows   []widget.Clickable // a press copies that entry
	unseen bool               // something was added while another tab was shown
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
	if lp.bCopy.Clicked(gtx) && len(lp.lines) > 0 {
		u.copyLog(gtx, 0, len(lp.lines))
	}
	if len(lp.lines) == 0 {
		theme.At(gtx, gtx.Dp(14), gtx.Dp(8), func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg3, tr("Jupyter カーネルの起動エラーなど、Radgin からのお知らせがここに出ます"))
		})
		return layout.Dimensions{Size: size}
	}
	for len(lp.rows) < len(lp.lines) {
		lp.rows = append(lp.rows, widget.Clickable{})
	}
	lp.rows = lp.rows[:len(lp.lines)]
	for i := range lp.rows {
		if lp.rows[i].Clicked(gtx) {
			a, b := lp.entry(i)
			u.copyLog(gtx, a, b)
		}
	}
	// the entry under the pointer is lit as a whole
	hoverA, hoverB := -1, -1
	for i := range lp.rows {
		if lp.rows[i].Hovered() {
			hoverA, hoverB = lp.entry(i)
			break
		}
	}
	lp.list.Axis = layout.Vertical
	lp.list.ScrollToEnd = true
	d := lp.list.Layout(gtx, len(lp.lines), func(gtx layout.Context, i int) layout.Dimensions {
		l := lp.lines[i]
		col := theme.Fg
		if l.bad {
			col = theme.RGB(0xe08a74)
		}
		head := l.head()
		top := 0
		if l.first && i > 0 {
			top = 4
		}
		return layout.Inset{Top: unit.Dp(top)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return lp.rows[i].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				m := op.Record(gtx.Ops)
				dd := layout.Inset{Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return theme.Label(gtx, u.f.Shaper, u.f.Mono, 12.5, theme.Fg4, head)
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return theme.WrapLabel(gtx, u.f.Shaper, u.f.Mono, 12.5, col, l.text)
						}),
					)
				})
				c := m.Stop()
				if i >= hoverA && i < hoverB {
					theme.Fill(gtx, image.Rectangle{Max: dd.Size}, theme.Bg3)
				}
				c.Add(gtx.Ops)
				pointer.CursorPointer.Add(gtx.Ops)
				return dd
			})
		})
	})
	return d
}

// head is the time and source column ("15:04:05 [Jupyter]  "), or spaces
// on an entry's later lines.
func (l logLine) head() string {
	if !l.first {
		return strings.Repeat(" ", 20)
	}
	h := l.at.Format("15:04:05") + " [" + l.src + "]"
	if n := 20 - len([]rune(h)); n > 0 {
		h += strings.Repeat(" ", n)
	}
	return h
}

// entry is the lines [a, b) of the entry that line i belongs to.
func (lp *appLogPanel) entry(i int) (int, int) {
	a, b := i, i+1
	for a > 0 && !lp.lines[a].first {
		a--
	}
	for b < len(lp.lines) && !lp.lines[b].first {
		b++
	}
	return a, b
}

// copyLog puts lines [a, b) on the clipboard, as shown.
func (u *UI) copyLog(gtx layout.Context, a, b int) {
	var sb strings.Builder
	for _, l := range u.logs.lines[a:b] {
		sb.WriteString(strings.TrimRight(l.head()+l.text, " ") + "\n")
	}
	gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(sb.String()))})
	if a == 0 && b == len(u.logs.lines) {
		u.status(tr("ログをすべてコピーしました"), msgGood)
	} else {
		u.status(tr("ログをコピーしました"), msgGood)
	}
}
