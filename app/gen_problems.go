package main

import (
	"fmt"
	"image"
	"path/filepath"

	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/widget"

	"radgin/editor"
	"radgin/theme"
)

// ---------------------------------------------------------------- problems, last edit, forward navigation

// problemsPanel is the bottom panel's 問題 tab: what is wrong in the open
// files (only those: nothing is scanned in the background).
type problemsPanel struct {
	list layout.List
	rows []widget.Clickable
}

type problemRow struct {
	path string
	ed   *editor.CodeEditor
	p    editor.Problem
}

// codeEditors: the editors of the open code files (in the competitive mode,
// the one editor), with their paths.
func (u *UI) codeEditors() (eds []*editor.CodeEditor, paths []string) {
	if u.mode != modeGen {
		return []*editor.CodeEditor{u.ed}, []string{u.S.Path}
	}
	for _, t := range u.gen.tabs {
		if t.nb == nil && t.big == nil && t.ed != nil {
			eds, paths = append(eds, t.ed), append(paths, t.path)
		}
	}
	return
}

func (u *UI) allProblems() []problemRow {
	var rows []problemRow
	eds, paths := u.codeEditors()
	for i, e := range eds {
		for _, p := range e.Problems() {
			rows = append(rows, problemRow{paths[i], e, p})
		}
	}
	return rows
}

// problemCounts: errors and warnings of the shown file.
func (u *UI) problemCounts() (int, int) {
	if e := u.cur(); e != nil {
		return e.ProblemCounts()
	}
	return 0, 0
}

// showProblems opens the bottom panel on the 問題 tab.
func (u *UI) showProblems() {
	if u.mode != modeGen {
		u.nextProblem(1)
		return
	}
	u.term.open = true
	u.bottomTab = bottomProblems
}

// nextProblem goes to the next (dir 1) or previous (dir -1) problem of the
// shown file (Alt+F8 / Shift+Alt+F8).
func (u *UI) nextProblem(dir int) {
	e := u.cur()
	if e == nil {
		return
	}
	p, ok := e.NextProblem(dir)
	if !ok {
		u.status(tr("問題は見つかりませんでした"), msgGood)
		return
	}
	mark := tr("エラー")
	if p.Sev != "error" {
		mark = tr("警告")
	}
	u.status(fmt.Sprintf(tr("%s %d 行目: %s"), mark, p.Line, p.Msg), msgNormal)
}

// goToProblem opens the file of a listed problem at its place.
func (u *UI) goToProblem(r problemRow) {
	u.pushJump()
	if u.mode == modeGen && r.path != "" {
		u.openPath(r.path)
	}
	if e := u.cur(); e != nil {
		e.JumpTo(r.p.Line-1, r.p.Col-1)
		e.Focus()
	}
}

func (u *UI) problemsBody(gtx layout.Context) layout.Dimensions {
	pp := &u.probs
	size := gtx.Constraints.Max
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	rows := u.allProblems()
	if len(rows) == 0 {
		theme.At(gtx, gtx.Dp(14), gtx.Dp(8), func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg3, tr("開いているファイルに問題は見つかっていません"))
		})
		return layout.Dimensions{Size: size}
	}
	for len(pp.rows) < len(rows) {
		pp.rows = append(pp.rows, widget.Clickable{})
	}
	for i := range rows {
		if pp.rows[i].Clicked(gtx) {
			u.goToProblem(rows[i])
		}
	}
	pp.list.Axis = layout.Vertical
	return pp.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		r := rows[i]
		col, mark := theme.TLE, tr("警告")
		if r.p.Sev == "error" {
			col, mark = theme.WA, tr("エラー")
		}
		where := fmt.Sprintf("%s [%d, %d]", filepath.Base(r.path), r.p.Line, r.p.Col)
		if r.path == "" {
			where = fmt.Sprintf("[%d, %d]", r.p.Line, r.p.Col)
		}
		return pp.rows[i].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			m := op.Record(gtx.Ops)
			dd := layout.Inset{Left: 12, Right: 12, Top: 1, Bottom: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, col, mark+"  ")
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg, r.p.Msg)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return theme.Label(gtx, u.f.Shaper, u.f.Mono, 11.5, theme.Fg3, "  "+where)
					}),
				)
			})
			c := m.Stop()
			if pp.rows[i].Hovered() {
				theme.Fill(gtx, image.Rectangle{Max: dd.Size}, theme.Bg3)
			}
			c.Add(gtx.Ops)
			pointer.CursorPointer.Add(gtx.Ops)
			return dd
		})
	})
}

// ---------------------------------------------------------------- jump history, forward and last edit

// pushJump remembers where the caret is now (Alt+← comes back to it).
func (u *UI) pushJump() {
	u.fwd = nil
	if t := u.curTab(); t != nil && t.path != "" && t.nb == nil && t.big == nil {
		if len(u.jumps) >= 50 {
			u.jumps = append(u.jumps[:0], u.jumps[1:]...)
		}
		u.jumps = append(u.jumps, jumpMark{t.path, t.ed.Caret()})
	}
}

// here is the place of the caret now, for the forward history.
func (u *UI) here() (jumpMark, bool) {
	if t := u.curTab(); t != nil && t.path != "" && t.nb == nil && t.big == nil {
		return jumpMark{t.path, t.ed.Caret()}, true
	}
	return jumpMark{}, false
}

// goMark shows a remembered place.
func (u *UI) goMark(m jumpMark) {
	u.openPath(m.path)
	if t := u.curTab(); t != nil && t.nb == nil && t.big == nil && samePath(t.path, m.path) {
		t.ed.PlaceCaret(m.off)
	}
}

// jumpForward goes on to where Alt+← came back from (Alt+→).
func (u *UI) jumpForward() {
	n := len(u.fwd)
	if n == 0 {
		return
	}
	m := u.fwd[n-1]
	u.fwd = u.fwd[:n-1]
	if h, ok := u.here(); ok {
		u.jumps = append(u.jumps, h)
	}
	u.goMark(m)
}

// goLastEdit goes to where anything was last changed (Ctrl+K Ctrl+Q).
func (u *UI) goLastEdit() {
	eds, paths := u.codeEditors()
	best, bestStamp := -1, int64(0)
	for i, e := range eds {
		if _, s := e.LastEdit(); s > bestStamp {
			best, bestStamp = i, s
		}
	}
	if best < 0 {
		u.status(tr("まだ編集していません"), msgNormal)
		return
	}
	off, _ := eds[best].LastEdit()
	if u.mode == modeGen && paths[best] != "" {
		u.pushJump()
		u.goMark(jumpMark{paths[best], off})
	} else {
		eds[best].PlaceCaret(off)
	}
	if e := u.cur(); e != nil {
		e.Focus()
	}
}
