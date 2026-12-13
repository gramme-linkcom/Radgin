package main

import (
	"bufio"
	"bytes"
	"image"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/widget"

	"radgin/theme"
)

// ---------------------------------------------------------------- search across the folder (Ctrl+Shift+F)

type hit struct {
	root string // the workspace folder it is in
	rel  string
	line int // 0-based
	col  int
	text string
}

type searchUI struct {
	ed      widget.Editor
	focus   bool
	caseOn  widget.Bool
	reOn    widget.Bool // regular expression
	wordOn  widget.Bool // whole words only
	repl    widget.Editor
	bRepl   widget.Clickable
	err     string
	list    layout.List
	rows    []widget.Clickable
	hits    []hit
	files   int
	running bool
	gen     atomic.Int64 // bumped to stop an older search
	lastQ   string
	root    string // the open folders when it ran (UI.rootsKey)
	multi   bool   // several folders: file names get their folder in front
}

const maxHits = 10000

func (u *UI) openSearch() {
	u.showSide(sideSearch)
	u.srch.focus = true
	if ed := u.cur(); ed != nil {
		if s := ed.SelectedText(); s != "" && !strings.Contains(s, "\n") {
			u.srch.ed.SetText(s)
		}
	}
}

// startSearch looks for q in the folder's text files, in the background.
func (u *UI) startSearch(q string, matchCase bool) {
	s := &u.srch
	id := s.gen.Add(1)
	roots := u.roots()
	s.hits, s.files, s.lastQ, s.root, s.multi = nil, 0, q, u.rootsKey(), len(roots) > 1
	if q == "" || len(roots) == 0 {
		s.running = false
		return
	}
	s.running = true
	re, err := searchRe(q, matchCase, s.reOn.Value, s.wordOn.Value)
	s.err = ""
	if err != nil {
		s.err, s.running = "正規表現が正しくありません: "+err.Error(), false
		return
	}
	go func() {
		var batch []hit
		files, total := 0, 0
		flush := func(done bool) {
			b, f := batch, files
			batch = nil
			u.post(func() {
				if s.gen.Load() != id {
					return
				}
				s.hits = append(s.hits, b...)
				s.files = f
				if done {
					s.running = false
				}
			})
		}
		for _, root := range roots {
			if total >= maxHits {
				break
			}
			filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
				if s.gen.Load() != id {
					return filepath.SkipAll
				}
				if err != nil {
					return nil
				}
				if d.IsDir() {
					if path != root && skipDir(d.Name()) {
						return filepath.SkipDir
					}
					return nil
				}
				if info, err := d.Info(); err != nil || info.Size() > 8<<20 {
					return nil
				}
				data, err := os.ReadFile(path)
				if err != nil || bytes.IndexByte(data[:min(len(data), 8000)], 0) >= 0 {
					return nil
				}
				rel, _ := filepath.Rel(root, path)
				found := false
				sc := bufio.NewScanner(bytes.NewReader(data))
				sc.Buffer(make([]byte, 64<<10), 1<<20)
				for ln := 0; sc.Scan(); ln++ {
					line := sc.Bytes()
					if loc := re.FindIndex(line); loc != nil {
						i := loc[0]
						t := strings.TrimSpace(string(line))
						if len(t) > 200 {
							t = t[:200]
						}
						batch = append(batch, hit{root, rel, ln, len([]rune(string(line[:i]))), t})
						found = true
						total++
						if total >= maxHits {
							break
						}
					}
				}
				if found {
					files++
				}
				if len(batch) >= 200 {
					flush(false)
				}
				if total >= maxHits {
					return filepath.SkipAll
				}
				return nil
			})
		}
		flush(true)
	}()
}

func (u *UI) searchPanel(gtx layout.Context) {
	s := &u.srch
	size := gtx.Constraints.Max
	s.ed.SingleLine, s.ed.Submit = true, true
	if s.focus {
		s.focus = false
		gtx.Execute(key.FocusCmd{Tag: &s.ed})
	}
	changed, submitted := editorChanged(gtx, &s.ed)
	if s.caseOn.Update(gtx) || s.reOn.Update(gtx) || s.wordOn.Update(gtx) {
		changed = true
	}
	s.repl.SingleLine = true
	editorChanged(gtx, &s.repl)
	if s.bRepl.Clicked(gtx) {
		u.confirmReplace()
	}
	if changed || submitted || s.root != u.rootsKey() && s.lastQ != "" {
		u.startSearch(s.ed.Text(), s.caseOn.Value)
	}
	pad := gtx.Dp(10)
	y := gtx.Dp(4)
	theme.At(gtx, pad, y, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Max.X = size.X - 2*pad - gtx.Dp(90)
		return u.field(gtx, &s.ed, fieldOpt{size: 12.5, hint: "検索"})
	})
	u.toggleBtn(gtx, &s.caseOn, "Aa", size.X-pad-gtx.Dp(84), y+gtx.Dp(3))
	u.toggleBtn(gtx, &s.wordOn, "ab", size.X-pad-gtx.Dp(56), y+gtx.Dp(3))
	u.toggleBtn(gtx, &s.reOn, ".*", size.X-pad-gtx.Dp(28), y+gtx.Dp(3))
	y += gtx.Dp(34)
	theme.At(gtx, pad, y, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Max.X = size.X - 2*pad - gtx.Dp(62)
		return u.field(gtx, &s.repl, fieldOpt{size: 12.5, hint: "置換（正規表現なら $1 が使えます）"})
	})
	theme.At(gtx, size.X-pad-gtx.Dp(56), y+gtx.Dp(2), func(gtx layout.Context) layout.Dimensions {
		return u.button(gtx, &s.bRepl, btnOpt{text: "全置換", textSz: 11.5})
	})
	y += gtx.Dp(36)
	msg := ""
	switch {
	case u.gen.root == "":
		msg = "フォルダーを開くと、中のファイルをまとめて検索できます"
	case s.err != "":
		msg = s.err
	case s.lastQ == "":
	case s.running:
		msg = "検索中… " + strconv.Itoa(len(s.hits)) + " 件"
	case len(s.hits) == 0:
		msg = "見つかりません"
	default:
		msg = strconv.Itoa(s.files) + " ファイルで " + strconv.Itoa(len(s.hits)) + " 件"
		if len(s.hits) >= maxHits {
			msg += "（多すぎるので打ち切りました）"
		}
	}
	if msg != "" {
		theme.At(gtx, pad+gtx.Dp(2), y, func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 11.5, theme.Fg3, msg)
		})
		y += gtx.Dp(20)
	}
	if len(s.rows) < len(s.hits) {
		s.rows = make([]widget.Clickable, len(s.hits)+256)
	}
	s.list.Axis = layout.Vertical
	rowH := gtx.Dp(36)
	theme.At(gtx, 0, y, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints = layout.Exact(image.Pt(size.X, max(size.Y-y, 0)))
		return s.list.Layout(gtx, len(s.hits), func(gtx layout.Context, i int) layout.Dimensions {
			h := s.hits[i]
			c := &s.rows[i]
			if c.Clicked(gtx) {
				u.openPath(filepath.Join(h.root, h.rel))
				if ed := u.cur(); ed != nil {
					ed.JumpTo(h.line, h.col)
					ed.Focus()
				}
			}
			return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				r := image.Rect(0, 0, size.X, rowH)
				if c.Hovered() {
					theme.Fill(gtx, r, theme.Bg3)
				}
				theme.At(gtx, pad, gtx.Dp(2), func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, u.f.Shaper, u.f.UI, 11, theme.Fg3, filepath.ToSlash(u.hitName(h))+":"+strconv.Itoa(h.line+1))
				})
				theme.At(gtx, pad+gtx.Dp(8), gtx.Dp(18), func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Max.X = size.X - pad*2
					return theme.Label(gtx, u.f.Shaper, u.f.Mono, 11.5, theme.Fg, h.text)
				})
				pointer.CursorPointer.Add(gtx.Ops)
				return layout.Dimensions{Size: r.Max}
			})
		})
	})
}
