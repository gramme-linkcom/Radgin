package editor

import (
	"image"
	"sort"
	"strings"
)

// ---------------------------------------------------------------- folding
//
// A block is folded to its first line and a small "⋯" mark: the lines after
// it are not drawn and take no room (the row map in wrap.go gives them zero
// rows). A block is the lines below one that are indented deeper, which fits
// Python, YAML and braces alike; a closing "}" or ")" on the line after goes
// with the block and shows in the mark. Nothing in the text changes.

// fold hides lines start+1 .. end; start stays on screen. closer is the
// closing bracket line that was taken in (shown in the mark), if any.
type fold struct {
	start, end int
	closer     string
}

// pill is a folded block's mark on screen, where a click opens it.
type pill struct {
	rect image.Rectangle
	line int
}

const foldScanMax = 50000 // lines looked at to find where a block ends

// foldIndent is the indent of line i in columns, and whether the line is blank.
func (e *CodeEditor) foldIndent(i int) (cols int, blank bool) {
	e.foldBuf = e.Buf.lineInto(i, e.foldBuf)
	for _, r := range e.foldBuf {
		switch r {
		case ' ', '\t':
			cols += runeCols(r, cols)
		default:
			return cols, false
		}
	}
	return cols, true
}

// foldable tells whether a block starts at line l: the next line with
// something on it is indented deeper.
func (e *CodeEditor) foldable(l int) bool {
	base, blank := e.foldIndent(l)
	if blank {
		return false
	}
	n := e.Buf.lineCount()
	for i := l + 1; i < n && i <= l+200; i++ {
		ind, bl := e.foldIndent(i)
		if bl {
			continue
		}
		return ind > base
	}
	return false
}

// foldRange is where the block that starts at line l ends.
func (e *CodeEditor) foldRange(l int) (end int, closer string, ok bool) {
	if !e.foldable(l) {
		return 0, "", false
	}
	base, _ := e.foldIndent(l)
	n := e.Buf.lineCount()
	end = l
	for i := l + 1; i < n && i < l+foldScanMax; i++ {
		ind, bl := e.foldIndent(i)
		if bl {
			continue
		}
		if ind <= base {
			// a closing bracket at the block's own indent ends it
			t := strings.TrimSpace(string(e.foldBuf))
			if ind == base && t != "" && strings.ContainsRune("}])", rune(t[0])) && len(t) <= 3 {
				end, closer = i, t
			}
			break
		}
		end = i
	}
	return end, closer, end > l
}

// foldAt finds the fold that starts at line l.
func (e *CodeEditor) foldAt(l int) (int, bool) {
	i := sort.Search(len(e.folds), func(i int) bool { return e.folds[i].start >= l })
	return i, i < len(e.folds) && e.folds[i].start == l
}

// hidden tells whether line l is folded away.
func (e *CodeEditor) hidden(l int) bool {
	if len(e.folds) == 0 {
		return false
	}
	i := sort.Search(len(e.folds), func(i int) bool { return e.folds[i].start >= l })
	return i > 0 && l > e.folds[i-1].start && l <= e.folds[i-1].end
}

// rowMapped: lines do not each take one row (a fold or the wrap is on).
func (e *CodeEditor) rowMapped() bool { return e.wrapping() || len(e.folds) > 0 }

func (e *CodeEditor) foldsChanged() {
	e.foldVer++
	e.scrollCaret = false
}

// Fold folds the block that starts at line l; it reports whether there was one.
func (e *CodeEditor) Fold(l int) bool {
	if _, ok := e.foldAt(l); ok {
		return false
	}
	end, closer, ok := e.foldRange(l)
	if !ok {
		return false
	}
	// folds inside this one are swallowed (they open again with it unfolded
	// only as the plain text they are)
	out := e.folds[:0:0]
	for _, f := range e.folds {
		if f.start <= l || f.start > end {
			out = append(out, f)
		}
	}
	out = append(out, fold{l, end, closer})
	sort.Slice(out, func(i, j int) bool { return out[i].start < out[j].start })
	e.folds = out
	// a caret in the part that went away comes to the end of the first line
	if cl := e.Buf.lineOf(e.caret); cl > l && cl <= end {
		e.caret = e.Buf.lineEnd(l)
	}
	if al := e.Buf.lineOf(e.anchor); al > l && al <= end {
		e.anchor = e.Buf.lineEnd(l)
	}
	e.foldsChanged()
	return true
}

// Unfold opens the fold that starts at line l.
func (e *CodeEditor) Unfold(l int) bool {
	i, ok := e.foldAt(l)
	if !ok {
		return false
	}
	e.folds = append(e.folds[:i:i], e.folds[i+1:]...)
	e.foldsChanged()
	return true
}

// ToggleFold folds or opens the block at line l (the one on the line, else
// the innermost one holding it).
func (e *CodeEditor) ToggleFold(l int) bool {
	if e.Unfold(l) {
		return true
	}
	if e.Fold(l) {
		return true
	}
	if up, ok := e.enclosingBlock(l); ok {
		return e.Fold(up)
	}
	return false
}

// enclosingBlock is the first line of the nearest block above line l that
// holds it.
func (e *CodeEditor) enclosingBlock(l int) (int, bool) {
	base, blank := e.foldIndent(l)
	if blank {
		return 0, false
	}
	for i := l - 1; i >= 0 && i > l-foldScanMax; i-- {
		ind, bl := e.foldIndent(i)
		if bl || ind >= base {
			continue
		}
		if e.foldable(i) {
			return i, true
		}
	}
	return 0, false
}

// FoldAtCaret closes the block on the caret's line, else the one around it.
func (e *CodeEditor) FoldAtCaret() bool {
	l := e.Buf.lineOf(e.caret)
	if _, ok := e.foldAt(l); ok {
		return false
	}
	if e.Fold(l) {
		return true
	}
	if up, ok := e.enclosingBlock(l); ok {
		return e.Fold(up)
	}
	return false
}

// UnfoldAtCaret opens the fold on the caret's line.
func (e *CodeEditor) UnfoldAtCaret() bool { return e.Unfold(e.Buf.lineOf(e.caret)) }

// ToggleFoldAtCaret is the command for the line with the caret.
func (e *CodeEditor) ToggleFoldAtCaret() bool { return e.ToggleFold(e.Buf.lineOf(e.caret)) }

// FoldAll folds every block that is not inside another.
func (e *CodeEditor) FoldAll() {
	e.folds = nil
	n := e.Buf.lineCount()
	for l := 0; l < n; l++ {
		if end, closer, ok := e.foldRange(l); ok {
			e.folds = append(e.folds, fold{l, end, closer})
			l = end
		}
	}
	if cl := e.Buf.lineOf(e.caret); e.hidden(cl) {
		e.caret, e.anchor = e.Buf.lineEnd(e.foldStartOf(cl)), e.Buf.lineEnd(e.foldStartOf(cl))
	}
	e.foldsChanged()
}

// UnfoldAll opens every fold.
func (e *CodeEditor) UnfoldAll() {
	if len(e.folds) > 0 {
		e.folds = nil
		e.foldsChanged()
	}
}

// Folded: how many folds are closed.
func (e *CodeEditor) Folded() int { return len(e.folds) }

func (e *CodeEditor) foldStartOf(l int) int {
	i := sort.Search(len(e.folds), func(i int) bool { return e.folds[i].start >= l })
	if i > 0 && l <= e.folds[i-1].end {
		return e.folds[i-1].start
	}
	return l
}

// revealCaret opens the fold that hides the caret's line (a search, a jump
// or an edit has put it there).
func (e *CodeEditor) revealCaret() {
	for _, l := range []int{e.Buf.lineOf(e.caret), e.Buf.lineOf(e.anchor)} {
		for e.hidden(l) {
			e.Unfold(e.foldStartOf(l))
		}
	}
}

// editFolds keeps the folds right when lines l0..l1 are replaced by text
// with delta lines more: a fold before moves down, one the edit touches
// inside is dropped. An edit on the first line alone keeps it.
func (e *CodeEditor) editFolds(l0, l1, delta int) {
	if len(e.folds) == 0 {
		return
	}
	out := e.folds[:0]
	for _, f := range e.folds {
		switch {
		case l0 > f.end: // after the fold
			out = append(out, f)
		case l1 < f.start: // before it
			f.start, f.end = f.start+delta, f.end+delta
			out = append(out, f)
		case l0 == f.start && l1 == f.start && delta == 0: // typing on the first line
			out = append(out, f)
		}
	}
	e.folds = out
	e.foldVer++
}

func (e *CodeEditor) clearFolds() {
	if len(e.folds) > 0 {
		e.folds = nil
		e.foldVer++
	}
}
