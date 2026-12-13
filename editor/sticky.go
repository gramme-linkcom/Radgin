package editor

import (
	"image"
	"strings"

	"gioui.org/layout"
	"gioui.org/op/clip"

	"radgin/theme"
)

// ---------------------------------------------------------------- sticky scroll
//
// While a block's first lines are scrolled out of sight, they stay pinned at
// the top of the editor (the class, then the function, then the loop that the
// top line is inside), as in VS Code. A click on one jumps there. The blocks
// come from the indent, like the folds.

const (
	stickyMax    = 3    // lines pinned at most
	stickyScan   = 3000 // lines looked up for the headers of a line
	stickyMaxLen = 2 << 20
)

// sticky is the state kept between frames.
type stickyState struct {
	lines []int // the pinned lines, outermost first (as last drawn)
	hsVer int   // headersOf's cache: the version, line and result
	hsLn  int
	hs    []int
}

// stickyOn: whether the pinning applies to this text.
func (e *CodeEditor) stickyOn() bool {
	if e.NoSticky || e.Fit || e.lineH == 0 || e.Buf.NBytes > stickyMaxLen {
		return false
	}
	l := e.Language()
	return !l.markdown && !l.typst && l != LangPlain && !l.markup
}

// skipHeader: a line that is not the head of a block, though it sits at a
// lower indent (a comment, a preprocessor line).
func (e *CodeEditor) skipHeader(line []rune) bool {
	t := strings.TrimSpace(string(line))
	if t == "" {
		return true
	}
	l := e.Language()
	for _, c := range l.lineComments {
		if strings.HasPrefix(t, strings.TrimSpace(c)) {
			return true
		}
	}
	if l.cxx && t[0] == '#' {
		return true
	}
	if t[0] == '}' || t[0] == ')' || t[0] == ']' {
		return len(t) <= 2 // a closing bracket alone
	}
	return false
}

// headersOf lists the lines that the block structure around line l puts above
// it, outermost first.
func (e *CodeEditor) headersOf(l int) []int {
	s := &e.stk
	if s.hs != nil && s.hsVer == e.Buf.Version && s.hsLn == l {
		return s.hs
	}
	hs := s.hs[:0]
	cur, blank := e.foldIndent(l)
	i := l - 1
	if blank { // on a blank line: the block of the line above
		for i >= 0 {
			ind, bl := e.foldIndent(i)
			if !bl {
				cur = ind
				break
			}
			i--
		}
	}
	for ; i >= 0 && l-i <= stickyScan && cur > 0; i-- {
		ind, bl := e.foldIndent(i)
		if bl || ind >= cur {
			continue
		}
		if e.skipHeader(e.foldBuf) {
			continue
		}
		if strings.TrimSpace(string(e.foldBuf)) == "{" { // Allman style: the head is the line above the brace
			j := i - 1
			for ; j >= 0; j-- {
				if _, bl := e.foldIndent(j); !bl && !e.skipHeader(e.foldBuf) {
					break
				}
			}
			if j < 0 {
				break
			}
			i = j
		}
		hs = append(hs, i)
		cur = ind
	}
	for a, b := 0, len(hs)-1; a < b; a, b = a+1, b-1 {
		hs[a], hs[b] = hs[b], hs[a]
	}
	s.hs, s.hsVer, s.hsLn = hs, e.Buf.Version, l
	if s.hs == nil {
		s.hs = []int{}
	}
	return s.hs
}

// pinned works out which lines to pin when row topRow is the first one in view.
func (e *CodeEditor) pinned(topRow int) []int {
	out := e.stk.lines[:0]
	for len(out) < stickyMax {
		k := len(out)
		hs := e.headersOf(e.lineOfRow(topRow + k))
		if len(hs) <= k {
			break
		}
		out = append(out, hs[k])
	}
	e.stk.lines = out
	return out
}

// layoutSticky draws the pinned lines over the top of the text.
func (e *CodeEditor) layoutSticky(gtx layout.Context, width int) {
	e.stk.lines = e.stk.lines[:0]
	if !e.stickyOn() || e.scrollY <= float64(e.padTop()) || e.Buf.lineCount() < 3 {
		return
	}
	topRow := (int(e.scrollY) - e.padTop() + e.lineH - 1) / e.lineH
	lines := e.pinned(topRow)
	if len(lines) == 0 {
		return
	}
	h := len(lines) * e.lineH
	bg := theme.RGB(0x1b1c21)
	theme.Fill(gtx, image.Rect(0, 0, width, h), bg)
	theme.Fill(gtx, image.Rect(0, h-1, width, h), theme.Alpha(theme.Fg, 0x26))
	for i, l := range lines {
		y := i * e.lineH
		num := itoa(l + 1)
		digits := len(itoa(e.Buf.lineCount()))
		digits = max(digits, 3)
		bpW := gtx.Dp(18)
		nx := bpW + int(float32(digits-len(num))*e.charW)
		theme.At(gtx, nx, y+(e.lineH-e.textH)/2, func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, e.f.Shaper, e.f.Mono, e.FontSize*0.86, theme.Fg4, num)
		})
		line := e.Buf.line(l)
		st := lsNormal
		if l < len(e.lineStates) {
			st = e.lineStates[l]
		}
		spans, _ := e.lexAny(line, st)
		clipSt := clip.Rect{Min: image.Pt(e.gutterW+gtx.Dp(2), y), Max: image.Pt(width, y+e.lineH)}.Push(gtx.Ops)
		col := 0
		cols := make([]int, len(line)+1)
		for k, r := range line {
			cols[k] = col
			col += runeCols(r, col)
		}
		cols[len(line)] = col
		for _, sp := range spans {
			if sp.kind == tkSpace || sp.start >= sp.end {
				continue
			}
			seg := strings.ReplaceAll(string(line[sp.start:sp.end]), "\t", "    ")
			x := e.textX + int(float32(cols[sp.start])*e.charW-e.scrollX)
			c := sp.kind.color()
			theme.At(gtx, x, y+(e.lineH-e.textH)/2, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Max.X = 1 << 20
				return theme.Label(gtx, e.f.Shaper, e.f.Mono, e.FontSize, c, seg)
			})
		}
		clipSt.Pop()
	}
}

// clickSticky jumps to the pinned line at y, if there is one.
func (e *CodeEditor) clickSticky(y int) bool {
	i := y / max(e.lineH, 1)
	if y < 0 || i >= len(e.stk.lines) {
		return false
	}
	l := e.stk.lines[i]
	line := e.Buf.line(l)
	e.JumpTo(l, len(leadingWS(line)))
	return true
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for ; n > 0; n /= 10 {
		i--
		b[i] = byte('0' + n%10)
	}
	return string(b[i:])
}
