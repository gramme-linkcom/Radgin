package editor

import (
	"image"
	"image/color"
	"radgin/i18n"
	"strings"
	"time"

	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"

	"radgin/theme"
)

// ---------------------------------------------------------------- bracket pair colours, indent guides, reference counts
//
// Three things drawn on top of the text, each switched on by a field the app
// sets from the settings: BracketColors, IndentGuides and RefLens.

// the bracket colours, innermost level last repeats (as in VS Code)
var bracketPalette = [3]color.NRGBA{theme.RGB(0xffd700), theme.RGB(0xda70d6), theme.RGB(0x179fff)}

const (
	tkBr0 tokKind = tkSpace + 1 + iota
	tkBr1
	tkBr2
	tkBrBad
)

// bracketsWanted: the colouring applies to this file.
func (e *CodeEditor) bracketsWanted() bool {
	L := e.Language()
	return e.BracketColors && L != LangPlain && !L.markdown && e.Buf.Len() <= 1<<20
}

// depthAt is how many brackets are open at the start of line (0-based). It
// works on from the last line it knew, so an edit costs only the lines after
// it that are looked at.
func (e *CodeEditor) depthAt(line int) int {
	if len(e.brDepth) == 0 || len(e.brDepth) > e.Buf.lineCount()+1 {
		e.brDepth = append(e.brDepth[:0], 0)
	}
	n := e.Buf.lineCount()
	for len(e.brDepth) <= line && len(e.brDepth) <= n {
		i := len(e.brDepth) - 1
		st := uint8(lsNormal)
		if i < len(e.lineStates) {
			st = e.lineStates[i]
		}
		e.brLine = e.Buf.lineInto(i, e.brLine)
		spans, _ := e.lexAny(e.brLine, st)
		d := int(e.brDepth[i])
		for _, sp := range spans {
			if sp.kind != tkPunct {
				continue
			}
			for _, r := range e.brLine[sp.start:sp.end] {
				switch r {
				case '(', '[', '{':
					d++
				case ')', ']', '}':
					d--
				}
			}
		}
		e.brDepth = append(e.brDepth, int16(min(max(d, -1000), 1000)))
	}
	return int(e.brDepth[min(line, len(e.brDepth)-1)])
}

// colorBrackets splits the punctuation spans of a line (which starts at
// bracket depth depth) so that each bracket has the colour of its depth; a closing one with nothing to close is red.
func (e *CodeEditor) colorBrackets(depth int, text []rune, spans []span) []span {
	d := max(depth, 0)
	out := e.brSpans[:0]
	for _, sp := range spans {
		if sp.kind != tkPunct {
			out = append(out, sp)
			continue
		}
		from := sp.start
		for j := sp.start; j < sp.end; j++ {
			var kind tokKind
			switch text[j] {
			case '(', '[', '{':
				kind = tkBr0 + tokKind(d%3)
				d++
			case ')', ']', '}':
				if d == 0 {
					kind = tkBrBad
				} else {
					d--
					kind = tkBr0 + tokKind(d%3)
				}
			default:
				continue
			}
			if from < j {
				out = append(out, span{from, j, tkPunct})
			}
			out = append(out, span{j, j + 1, kind})
			from = j + 1
		}
		if from < sp.end {
			out = append(out, span{from, sp.end, tkPunct})
		}
	}
	e.brSpans = out
	return out
}

// brColor is the colour of a bracket span.
func brColor(k tokKind) color.NRGBA {
	switch k {
	case tkBr0, tkBr1, tkBr2:
		return bracketPalette[k-tkBr0]
	case tkBrBad:
		return theme.WA
	}
	return theme.SynPunct
}

// ---------------------------------------------------------------- indent guides

// guideUnit is the width of one indent level in columns: what the file's
// own indentation says (2 or 4 spaces), else the tab width.
func (e *CodeEditor) guideUnit() int {
	if e.guideVer == e.Buf.Version && e.guideW > 0 {
		return e.guideW
	}
	g, seen := 0, 0
	for i := 0; i < e.Buf.lineCount() && seen < 300; i++ {
		l := e.Buf.line(i)
		n := 0
		for n < len(l) && l[n] == ' ' {
			n++
		}
		if n == len(l) || n == 0 || (n < len(l) && l[n] == '\t') {
			continue
		}
		seen++
		g = gcd(g, n)
	}
	switch {
	case g == 2 || g == 4 || g == 8:
	default:
		g = tabWidth
	}
	e.guideW, e.guideVer = g, e.Buf.Version
	return g
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// indentCols is the width of the leading blanks of line i; a blank line has
// the smaller indent of the code around it, so that guides run on through.
func (e *CodeEditor) indentCols(i int, line []rune) int {
	c, blank := 0, true
	for _, r := range line {
		if r == ' ' || r == '\t' {
			c += runeCols(r, c)
			continue
		}
		blank = false
		break
	}
	if !blank {
		return c
	}
	look := func(step int) int {
		for k, j := 0, i+step; k < 40 && j >= 0 && j < e.Buf.lineCount(); k, j = k+1, j+step {
			l := e.Buf.line(j)
			c, nb := 0, false
			for _, r := range l {
				if r == ' ' || r == '\t' {
					c += runeCols(r, c)
					continue
				}
				nb = true
				break
			}
			if nb {
				return c
			}
		}
		return 0
	}
	return min(look(-1), look(1))
}

// drawGuides draws the vertical lines of a line's indent levels.
func (e *CodeEditor) drawGuides(gtx layout.Context, i int, line []rune, y, h int) {
	if !e.IndentGuides || e.Language().markdown {
		return
	}
	unit := e.guideUnit()
	ind := e.indentCols(i, line)
	cl := theme.Alpha(theme.Fg4, 0x44)
	for col := 0; col < ind; col += unit {
		x := e.textX + int(float32(col)*e.charW-e.scrollX)
		if x < e.gutterW || x > e.viewW {
			continue
		}
		theme.Fill(gtx, image.Rect(x, y, x+max(1, gtx.Dp(1)), y+h), cl)
	}
}

// ---------------------------------------------------------------- reference counts

type lensRect struct {
	r    image.Rectangle
	line int
}

// lensKinds are the definitions that get a count.
func lensKind(k string) bool {
	switch k {
	case "関数", "クラス", "メソッド", "構造体", "型":
		return true
	}
	return false
}

// refCounts counts, for each name that a definition has, its whole-word
// occurrences in the text. Redone only after the text has been still for a
// moment (a keystroke must not cost a scan of the file).
func (e *CodeEditor) refCounts(gtx layout.Context, syms []Symbol) map[string]int {
	if e.lensVer == e.Buf.Version && e.lens != nil {
		return e.lens
	}
	if e.lens != nil && time.Since(e.lastEditTime) < 350*time.Millisecond {
		gtx.Execute(op.InvalidateCmd{At: e.lastEditTime.Add(380 * time.Millisecond)})
		return e.lens
	}
	want := map[string]int{}
	for _, s := range syms {
		if lensKind(s.Kind) {
			want[s.Name] = 0
		}
	}
	for i := 0; i < e.Buf.lineCount(); i++ {
		e.lensLine = e.Buf.lineInto(i, e.lensLine)
		l := e.lensLine
		for j := 0; j < len(l); {
			if !isIdentStart(l[j]) {
				j++
				continue
			}
			k := j + 1
			for k < len(l) && isIdent(l[k]) {
				k++
			}
			if _, ok := want[string(l[j:k])]; ok {
				want[string(l[j:k])]++
			}
			j = k
		}
	}
	e.lens, e.lensVer = want, e.Buf.Version
	return want
}

// lensWanted: counts are shown for this file.
func (e *CodeEditor) lensWanted() bool {
	L := e.Language()
	return e.RefLens && !e.Fit && L != LangPlain && !L.markdown && !L.typst && e.Buf.Len() <= 512<<10
}

// lensText is what stands after a definition: how many times its name is
// used elsewhere in the file.
func lensText(count int) string {
	n := max(count-1, 0)
	return "  " + i18n.Tf("%d 個の参照", n)
}

// drawLens writes the count at the end of definition line i (row 0), and
// remembers where, for a click.
func (e *CodeEditor) drawLens(gtx layout.Context, i int, line []rune, endCol, y int, counts map[string]int, syms map[int]Symbol) {
	s, ok := syms[i]
	if !ok {
		return
	}
	txt := lensText(counts[s.Name])
	x := e.textX + int(float32(endCol)*e.charW-e.scrollX)
	if x > e.viewW-int(e.charW*6) {
		return
	}
	fs := e.FontSize * 0.82
	g := gtx
	g.Constraints.Max.X = 1 << 20
	m := op.Record(g.Ops)
	d := theme.Label(g, e.f.Shaper, e.f.UI, fs, theme.Fg4, txt)
	call := m.Stop()
	oy := y + (e.lineH-d.Size.Y)/2
	st := op.Offset(image.Pt(x, oy)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	st.Pop()
	r := image.Rect(x, y, x+d.Size.X, y+e.lineH)
	e.lensRects = append(e.lensRects, lensRect{r, i})
	c := clip.Rect(r).Push(gtx.Ops)
	pointer.CursorPointer.Add(gtx.Ops)
	c.Pop()
}

// clickLens: a press on a count shows the references of its definition.
func (e *CodeEditor) clickLens(pt image.Point) bool {
	for _, l := range e.lensRects {
		if pt.In(l.r) {
			line := e.Buf.line(l.line)
			name := ""
			for _, s := range e.Symbols() {
				if s.Line == l.line && lensKind(s.Kind) {
					name = s.Name
					break
				}
			}
			col := strings.Index(string(line), name)
			if name == "" || col < 0 {
				return false
			}
			e.PlaceCaret(e.Buf.lineStart(l.line) + len([]rune(string(line)[:col])))
			if e.OnRefs != nil {
				e.OnRefs()
			}
			return true
		}
	}
	return false
}

// lensSyms maps a line to the definition that starts on it.
func (e *CodeEditor) lensSyms(syms []Symbol) map[int]Symbol {
	m := map[int]Symbol{}
	for _, s := range syms {
		if lensKind(s.Kind) {
			if _, dup := m[s.Line]; !dup {
				m[s.Line] = s
			}
		}
	}
	return m
}

// scrollRange is the range of wheel movement the editor takes: its own
// scroll, and a pixel more at either end so that Ctrl + wheel still reaches
// it there (a Fit editor takes none: its parent scrolls).
func (e *CodeEditor) scrollRange(maxScroll float64) pointer.ScrollRange {
	slack := 1
	if e.Fit {
		slack = 0
	}
	return pointer.ScrollRange{Min: -int(e.scrollY) - slack, Max: int(maxScroll-e.scrollY) + slack}
}
