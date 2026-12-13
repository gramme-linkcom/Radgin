package main

import (
	"image"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/x/explorer"

	"radgin/theme"
)

// ---------------------------------------------------------------- the diff viewer: two texts side by side
//
// Opened from the git panel (a changed file against HEAD) or the palette
// (the current file against HEAD, or against a chosen file). Lines are
// paired by an LCS on the changed middle part; deleted lines show on the
// left only, added ones on the right only.

type diffRow struct {
	l, r int  // line numbers (0-based), -1 for none
	kind byte // ' ' same, '-' only left, '+' only right, '~' changed
}

type diffTab struct {
	left, right  []string
	lName, rName string
	rows         []diffRow
	adds, dels   int
	list         layout.List
	bNext, bPrev widget.Clickable
	changes      []int // rows where a change starts
}

func newDiffTab(left, right, lName, rName string) *diffTab {
	d := &diffTab{left: strings.Split(left, "\n"), right: strings.Split(right, "\n"), lName: lName, rName: rName}
	d.list.Axis = layout.Vertical
	d.rows = diffRows(d.left, d.right)
	prev := byte(' ')
	for i, r := range d.rows {
		switch r.kind {
		case '-':
			d.dels++
		case '+':
			d.adds++
		case '~':
			d.adds++
			d.dels++
		}
		if r.kind != ' ' && prev == ' ' {
			d.changes = append(d.changes, i)
		}
		prev = r.kind
	}
	return d
}

// diffRows pairs the lines of a and b.
func diffRows(a, b []string) []diffRow {
	var rows []diffRow
	p := 0
	for p < len(a) && p < len(b) && a[p] == b[p] {
		rows = append(rows, diffRow{p, p, ' '})
		p++
	}
	ea, eb := len(a), len(b)
	for ea > p && eb > p && a[ea-1] == b[eb-1] {
		ea--
		eb--
	}
	n, m := ea-p, eb-p
	var mid []diffRow
	if n*m > 4_000_000 { // too big for the table: everything in the middle changed
		for k := 0; k < max(n, m); k++ {
			r := diffRow{-1, -1, '~'}
			if k < n {
				r.l = p + k
			} else {
				r.kind = '+'
			}
			if k < m {
				r.r = p + k
			} else {
				r.kind = '-'
			}
			mid = append(mid, r)
		}
	} else {
		dp := make([]int32, (n+1)*(m+1))
		at := func(i, j int) int32 { return dp[i*(m+1)+j] }
		for i := n - 1; i >= 0; i-- {
			for j := m - 1; j >= 0; j-- {
				if a[p+i] == b[p+j] {
					dp[i*(m+1)+j] = at(i+1, j+1) + 1
				} else {
					dp[i*(m+1)+j] = max(at(i+1, j), at(i, j+1))
				}
			}
		}
		i, j := 0, 0
		var dl, ad []int // a run of deletions and additions, paired when both
		flush := func() {
			for k := 0; k < max(len(dl), len(ad)); k++ {
				r := diffRow{-1, -1, '~'}
				if k < len(dl) {
					r.l = dl[k]
				} else {
					r.kind = '+'
				}
				if k < len(ad) {
					r.r = ad[k]
				} else {
					r.kind = '-'
				}
				mid = append(mid, r)
			}
			dl, ad = dl[:0], ad[:0]
		}
		for i < n || j < m {
			switch {
			case i < n && j < m && a[p+i] == b[p+j]:
				flush()
				mid = append(mid, diffRow{p + i, p + j, ' '})
				i++
				j++
			case j < m && (i == n || at(i, j+1) >= at(i+1, j)):
				ad = append(ad, p+j)
				j++
			default:
				dl = append(dl, p+i)
				i++
			}
		}
		flush()
	}
	rows = append(rows, mid...)
	for k := 0; ea+k < len(a); k++ {
		rows = append(rows, diffRow{ea + k, eb + k, ' '})
	}
	return rows
}

// openDiff shows two texts in a new tab.
func (u *UI) openDiff(left, right, lName, rName string) {
	t := u.newTab("")
	t.diff = newDiffTab(left, right, lName, rName)
	t.diffTitle = filepath.Base(rName) + " ↔ " + filepath.Base(lName)
	u.addTab(t)
}

// diffWithHead compares a file with its last commit.
func (u *UI) diffWithHead(path string) {
	dir := filepath.Dir(path)
	cur, err := os.ReadFile(path)
	if t := u.tabOfPath(path); t != nil {
		cur, err = []byte(t.ed.Buf.String()), nil
	}
	if err != nil {
		u.status(err.Error(), msgBad)
		return
	}
	old, gerr := gitCmd(dir, "show", "HEAD:./"+filepath.Base(path))
	if gerr != nil {
		old = nil // new file: everything added
	}
	norm := func(b []byte) string { return strings.ReplaceAll(string(b), "\r\n", "\n") }
	u.openDiff(norm(old), norm(cur), filepath.Base(path)+"（HEAD）", path)
}

// diffWithChosen compares the current file with one picked in a dialog.
func (u *UI) diffWithChosen() {
	t := u.curTab()
	if t == nil || t.ed == nil || t.diff != nil {
		return
	}
	cur, name := t.ed.Buf.String(), t.path
	if name == "" {
		name = tr("無題")
	}
	go func() {
		rc, err := u.expl.ChooseFile()
		if err != nil {
			if err != explorer.ErrUserDecline {
				u.post(func() { u.status(err.Error(), msgBad) })
			}
			return
		}
		defer rc.Close()
		b, _ := io.ReadAll(io.LimitReader(rc, 16<<20))
		other := tr("選んだファイル")
		if f, ok := rc.(*os.File); ok {
			other = f.Name()
		}
		u.post(func() { u.openDiff(strings.ReplaceAll(string(b), "\r\n", "\n"), cur, other, name) })
	}()
}

func (u *UI) diffTabView(gtx layout.Context, t *genTab) layout.Dimensions {
	d := t.diff
	size := gtx.Constraints.Max
	theme.Fill(gtx, image.Rectangle{Max: size}, theme.Bg1)
	headH := gtx.Dp(32)
	if d.bNext.Clicked(gtx) || d.bPrev.Clicked(gtx) {
		fwd := d.bNext.Pressed() || !d.bPrev.Pressed()
		cur := d.list.Position.First + 3
		target := -1
		for _, c := range d.changes {
			if fwd && c > cur {
				target = c
				break
			}
			if !fwd && c < cur {
				target = c
			}
		}
		if target >= 0 {
			d.list.Position.First, d.list.Position.Offset = max(target-3, 0), 0
		}
	}
	// header: the two names, the counts, next/previous change
	half := size.X / 2
	theme.Fill(gtx, image.Rect(0, 0, size.X, headH), theme.Bg2)
	for k, s := range []string{d.lName, d.rName} {
		s := s
		theme.At(gtx, k*half+gtx.Dp(10), gtx.Dp(8), func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = half - gtx.Dp(190)
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg2, s)
		})
	}
	stat := "+" + strconv.Itoa(d.adds) + "  −" + strconv.Itoa(d.dels)
	if d.adds+d.dels == 0 {
		stat = tr("差分はありません")
	}
	theme.At(gtx, size.X-gtx.Dp(180), gtx.Dp(8), func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, u.f.Shaper, u.f.Mono, 12, theme.Fg3, stat)
	})
	theme.At(gtx, size.X-gtx.Dp(70), gtx.Dp(5), func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.button(gtx, &d.bPrev, btnOpt{text: "↑", textSz: 12, minW: 26})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.button(gtx, &d.bNext, btnOpt{text: "↓", textSz: 12, minW: 26})
			}),
		)
	})
	theme.Fill(gtx, image.Rect(0, headH, size.X, headH+1), theme.Line)
	// rows
	lh := gtx.Sp(unit.Sp(float32(u.cfg.FontSize) * 0.9 * 1.45))
	numW := gtx.Dp(44)
	red, green := theme.RGB(0x4b1818), theme.RGB(0x1e3a1e)
	side := func(gtx layout.Context, x, line int, kind byte, lines []string, isLeft bool) {
		r := image.Rect(x, 0, x+half, lh)
		switch {
		case line < 0:
			theme.Fill(gtx, r, theme.Bg2) // nothing on this side
			return
		case kind == '-' || kind == '~' && isLeft:
			theme.Fill(gtx, r, red)
		case kind == '+' || kind == '~' && !isLeft:
			theme.Fill(gtx, r, green)
		}
		n := strconv.Itoa(line + 1)
		theme.At(gtx, x+gtx.Dp(4), (lh-gtx.Sp(12))/2-gtx.Dp(1), func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.Mono, 11, theme.Fg3, n)
		})
		s := strings.ReplaceAll(lines[line], "\t", "    ")
		if len(s) > 400 {
			s = s[:400]
		}
		theme.At(gtx, x+numW, (lh-gtx.Sp(unit.Sp(float32(u.cfg.FontSize)*0.9)))/2-gtx.Dp(2), func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = half - numW - gtx.Dp(4)
			return theme.Label(gtx, u.f.Shaper, u.f.Mono, unit.Sp(float32(u.cfg.FontSize)*0.9), theme.Fg, s)
		})
	}
	theme.At(gtx, 0, headH+1, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints = layout.Exact(image.Pt(size.X, size.Y-headH-1))
		return d.list.Layout(gtx, len(d.rows), func(gtx layout.Context, i int) layout.Dimensions {
			row := d.rows[i]
			side(gtx, 0, row.l, row.kind, d.left, true)
			side(gtx, half, row.r, row.kind, d.right, false)
			theme.Fill(gtx, image.Rect(half, 0, half+1, lh), theme.Line)
			return layout.Dimensions{Size: image.Pt(size.X, lh)}
		})
	})
	return layout.Dimensions{Size: size}
}
