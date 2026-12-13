package main

import (
	"image"
	"image/color"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/widget"

	"radgin/core"
	"radgin/theme"
)

// ---------------------------------------------------------------- Git: changed lines in the gutter, changed files in a view

type headText struct {
	text string
	ok   bool
	at   time.Time
}

type gitFile struct {
	st, rel string
	staged  bool // in the index (the first status letter)
}

type gitUI struct {
	files   []gitFile
	branch  string
	err     string
	at      time.Time // when files was read
	busy    bool
	list    layout.List
	rows    []widget.Clickable
	bReload widget.Clickable
	marksOf map[*genTab]int64 // the buffer version each tab's marks are for
	marking bool
	head    map[string]headText // the committed text of files, by path
	graph   gitGraph            // gen_gitgraph.go
	commit  gitCommitUI         // gen_gitcommit.go
}

func gitCmd(dir string, args ...string) ([]byte, error) {
	c := exec.Command("git", append([]string{"-c", "core.quotepath=off"}, args...)...)
	c.Dir = dir
	core.HideWindow(c)
	return c.Output()
}

// gitMarks refreshes the current tab's marks after saves and edits (at
// most one git run at a time); the diff is of the text in the editor
// against the last commit.
func (u *UI) gitMarks() {
	gi := &u.git
	t := u.textTab()
	if t == nil || t.path == "" || gi.marking || u.gen.root == "" {
		return
	}
	if gi.marksOf == nil {
		gi.marksOf = map[*genTab]int64{}
	}
	ver := int64(t.ed.Buf.Version)
	if v, ok := gi.marksOf[t]; ok && v == ver {
		return
	}
	gi.marksOf[t] = ver
	gi.marking = true
	if gi.head == nil {
		gi.head = map[string]headText{}
	}
	path := t.path
	dir, name, text := filepath.Dir(path), filepath.Base(path), t.ed.Buf.String()
	h, cached := gi.head[path]
	cached = cached && time.Since(h.at) < 15*time.Second
	ed := t.ed
	go func() {
		if !cached {
			h = headText{at: time.Now()}
			if old, err := gitCmd(dir, "show", "HEAD:./"+filepath.ToSlash(name)); err == nil {
				h.text, h.ok = string(old), true
			} else if _, err := gitCmd(dir, "rev-parse", "--git-dir"); err == nil {
				h.ok = true // in a repository, but not committed: all of it is new
			}
		}
		var marks map[int]byte
		if h.ok {
			marks = diffMarks(h.text, text)
		}
		u.post(func() {
			gi.head[path] = h
			gi.marking = false
			ed.GitMarks = marks
		})
	}()
}

// diffMarks compares two texts by lines (a plain LCS on the changed middle
// part, enough for source files).
func diffMarks(old, cur string) map[int]byte {
	if old == "" {
		m := map[int]byte{}
		for i := 0; i <= strings.Count(cur, "\n"); i++ {
			m[i] = 'a'
		}
		return m
	}
	a, b := strings.Split(old, "\n"), strings.Split(cur, "\n")
	marks := map[int]byte{}
	p := 0
	for p < len(a) && p < len(b) && a[p] == b[p] {
		p++
	}
	ea, eb := len(a), len(b)
	for ea > p && eb > p && a[ea-1] == b[eb-1] {
		ea--
		eb--
	}
	ma, mb := a[p:ea], b[p:eb]
	if len(ma)*len(mb) > 1_000_000 { // the table would take over 4 MB
		for i := p; i < eb; i++ {
			marks[i] = 'm'
		}
		return marks
	}
	// LCS table
	n, m := len(ma), len(mb)
	dp := make([][]int32, n+1)
	for i := range dp {
		dp[i] = make([]int32, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if ma[i] == mb[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else {
				dp[i][j] = max(dp[i+1][j], dp[i][j+1])
			}
		}
	}
	i, j := 0, 0
	for i < n || j < m {
		switch {
		case i < n && j < m && ma[i] == mb[j]:
			i++
			j++
		case j < m && (i == n || dp[i][j+1] >= dp[i+1][j]):
			// a line only in the new text: changed if old lines go here too
			if i < n && dp[i+1][j] == dp[i][j+1] {
				marks[p+j] = 'm'
				i++
			} else {
				marks[p+j] = 'a'
			}
			j++
		default:
			if _, ok := marks[p+j]; !ok {
				marks[max(p+j-1, 0)] = 'd'
			}
			i++
		}
	}
	return marks
}

// gitStatus reads the changed files (in the background).
func (u *UI) gitStatus() {
	gi := &u.git
	root := u.gen.root
	if root == "" || gi.busy {
		return
	}
	gi.busy, gi.at = true, time.Now()
	go func() {
		out, err := gitCmd(root, "status", "--porcelain=v1", "-b")
		var files []gitFile
		branch, msg := "", ""
		if err != nil {
			msg = tr("Git のリポジトリではありません（または git が見つかりません）")
		}
		for _, l := range strings.Split(string(out), "\n") {
			if strings.HasPrefix(l, "## ") {
				branch = strings.SplitN(l[3:], "...", 2)[0]
				continue
			}
			if len(l) > 3 {
				files = append(files, gitFile{strings.TrimSpace(l[:2]), strings.Trim(l[3:], "\""), l[0] != ' ' && l[0] != '?'})
			}
		}
		var rows []graphRow
		if err == nil {
			rows = gitLog(root)
		}
		u.post(func() {
			gi.files, gi.branch, gi.err, gi.busy = files, branch, msg, false
			if len(rows) != len(gi.graph.rows) || len(rows) > 0 && rows[0].hash != gi.graph.rows[0].hash {
				gi.graph.sel = -1
			}
			gi.graph.rows = rows
		})
	}()
}

func gitStateColor(st string) (string, color.NRGBA) {
	switch {
	case st == "??":
		return "U", theme.RGB(0x73c991)
	case strings.Contains(st, "A"):
		return "A", theme.RGB(0x73c991)
	case strings.Contains(st, "D"):
		return "D", theme.RGB(0xc74e39)
	case strings.Contains(st, "R"):
		return "R", theme.RGB(0x73c991)
	}
	return "M", theme.RGB(0xe2c08d)
}

func (u *UI) gitPanel(gtx layout.Context) {
	gi := &u.git
	size := gtx.Constraints.Max
	if gi.bReload.Clicked(gtx) || time.Since(gi.at) > 5*time.Second {
		u.gitStatus()
	}
	pad := gtx.Dp(12)
	if u.gen.root == "" {
		theme.At(gtx, pad, gtx.Dp(8), func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg3, tr("フォルダーを開くと、変更したファイルが出ます"))
		})
		return
	}
	head := tr("変更 ") + strconv.Itoa(len(gi.files))
	if gi.branch != "" {
		head = gi.branch + " ・ " + head
	}
	if gi.err != "" {
		head = gi.err
	}
	theme.At(gtx, pad, gtx.Dp(6), func(gtx layout.Context) layout.Dimensions {
		return gi.bReload.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			pointer.CursorPointer.Add(gtx.Ops)
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg2, head+"  ⟳")
		})
	})
	if len(gi.rows) < len(gi.files) {
		gi.rows = make([]widget.Clickable, len(gi.files)+32)
	}
	gi.list.Axis = layout.Vertical
	rowH := gtx.Dp(24)
	y := gtx.Dp(30)
	if gi.err == "" {
		y += u.gitCommitBox(gtx, y) + gtx.Dp(6)
	}
	// the changes on top (up to 40% of the height), the history below
	listH := min(len(gi.files)*rowH, (size.Y-y)*2/5)
	if gi.err == "" {
		u.graphView(gtx, &gi.graph, y+listH+gtx.Dp(4))
	}
	theme.At(gtx, 0, y, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints = layout.Exact(image.Pt(size.X, listH))
		return gi.list.Layout(gtx, len(gi.files), func(gtx layout.Context, i int) layout.Dimensions {
			f := gi.files[i]
			c := &gi.rows[i]
			if c.Clicked(gtx) && !strings.Contains(f.st, "D") {
				u.diffWithHead(filepath.Join(u.gen.root, filepath.FromSlash(f.rel)))
			}
			return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				r := image.Rect(0, 0, size.X, rowH)
				if c.Hovered() {
					theme.Fill(gtx, r, theme.Bg3)
				}
				mark, col := gitStateColor(f.st)
				theme.At(gtx, pad, (rowH-gtx.Dp(16))/2, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Max.X = size.X - pad*2 - gtx.Dp(44)
					return theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg, filepath.Base(f.rel)+"  ")
				})
				theme.At(gtx, size.X-pad-gtx.Dp(8), (rowH-gtx.Dp(16))/2, func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, u.f.Shaper, u.f.Mono, 12, col, mark)
				})
				u.stageBtn(gtx, i, f, size.X-pad-gtx.Dp(34), rowH)
				pointer.CursorPointer.Add(gtx.Ops)
				return layout.Dimensions{Size: r.Max}
			})
		})
	})
}
