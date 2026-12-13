package main

import (
	"image"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/widget"

	"radgin/theme"
)

// ---------------------------------------------------------------- search across the folder: regular expressions and replace

// searchRe is the search as a regular expression (plain text is quoted).
func searchRe(q string, matchCase, isRe, word bool) (*regexp.Regexp, error) {
	if !isRe {
		q = regexp.QuoteMeta(q)
	}
	if word {
		q = `\b(?:` + q + `)\b`
	}
	if !matchCase {
		q = "(?i)" + q
	}
	return regexp.Compile(q)
}

// toggleBtn draws a small on/off button (Aa, .*).
func (u *UI) toggleBtn(gtx layout.Context, b *widget.Bool, text string, x, y int) {
	theme.At(gtx, x, y, func(gtx layout.Context) layout.Dimensions {
		return b.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			r := image.Rect(0, 0, gtx.Dp(26), gtx.Dp(22))
			if b.Value {
				theme.FillRound(gtx, r, gtx.Dp(3), theme.RGB(0x2c3446))
				theme.StrokeRound(gtx, r, gtx.Dp(3), 1, theme.RGB(0x4a7bf7))
			}
			theme.At(gtx, gtx.Dp(5), gtx.Dp(3), func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.Mono, 12, theme.Fg2, text)
			})
			pointer.CursorPointer.Add(gtx.Ops)
			return layout.Dimensions{Size: r.Max}
		})
	})
}

// confirmReplace asks, then replaces in every file with a hit.
func (u *UI) confirmReplace() {
	s := &u.srch
	if len(s.hits) == 0 || s.running {
		u.status("先に検索してください（検索が終わってから置換できます）", msgNormal)
		return
	}
	files := map[string]bool{}
	for _, h := range s.hits {
		files[filepath.Join(h.root, h.rel)] = true
	}
	q, to := s.lastQ, s.repl.Text()
	u.askConfirm(strconv.Itoa(len(files))+" ファイルの「"+q+"」を「"+to+"」に置き換えますか？", func() {
		u.replaceInFiles(files, q, to)
	})
}

// replaceInFiles: open tabs change in the editor (undoable with Ctrl+Z,
// saved as usual); other files are rewritten on disk.
func (u *UI) replaceInFiles(files map[string]bool, q, to string) {
	s := &u.srch
	re, err := searchRe(q, s.caseOn.Value, s.reOn.Value, s.wordOn.Value)
	if err != nil {
		return
	}
	repl := func(src string) string {
		if s.reOn.Value {
			return re.ReplaceAllString(src, to)
		}
		return re.ReplaceAllLiteralString(src, to)
	}
	n, inTabs := 0, 0
	op := newUndoOp("「" + q + "」→「" + to + "」の置換")
	for p := range files {
		if t := u.tabOfPath(p); t != nil {
			old := t.ed.Buf.String()
			if nw := repl(old); nw != old {
				if !op.add(p, old, nw) {
					continue
				}
				t.ed.ReplaceText(nw)
				inTabs++
				n++
			}
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if nw := repl(string(b)); nw != string(b) {
			if !op.add(p, string(b), nw) {
				continue // no backup: leave the file alone
			}
			if os.WriteFile(p, []byte(nw), 0o644) == nil {
				n++
			}
		}
	}
	op.commit()
	msg := strconv.Itoa(n) + " ファイルを置き換えました（編集 > 最後の一括置換を元に戻す で戻せます）"
	if inTabs > 0 {
		msg += "（開いているタブの " + strconv.Itoa(inTabs) + " 個はまだ保存していません）"
	}
	u.status(msg, msgGood)
	u.startSearch(s.ed.Text(), s.caseOn.Value)
}

// tabOfPath is the open text tab of a file, if any.
func (u *UI) tabOfPath(p string) *genTab {
	for _, t := range u.gen.tabs {
		if t.nb == nil && t.hex == nil && t.data == nil && t.pdf == nil && t.path != "" && sameFile(t.path, p) {
			return t
		}
	}
	return nil
}

func sameFile(a, b string) bool {
	return filepath.Clean(a) == filepath.Clean(b) || len(a) == len(b) && equalFold(a, b)
}

func equalFold(a, b string) bool {
	for i := 0; i < len(a); i++ {
		x, y := a[i], b[i]
		if 'A' <= x && x <= 'Z' {
			x += 32
		}
		if 'A' <= y && y <= 'Z' {
			y += 32
		}
		if x != y {
			return false
		}
	}
	return true
}
