package editor

import "strings"

// ---------------------------------------------------------------- expand / shrink selection
//
// Shift+Alt+→ widens the selection one step at a time: the word, what is
// inside the nearest brackets, the brackets with it, the line, the next
// brackets out, and finally the whole file. Shift+Alt+← takes the steps back.

// selCandidates lists the ranges that could be the next, wider selection of
// [a, b].
func (e *CodeEditor) selCandidates(a, b int) [][2]int {
	var out [][2]int
	n := e.Buf.Len()
	// the word under the selection
	wa, wb := a, b
	for wa > 0 && isIdent(e.at(wa-1)) {
		wa--
	}
	for wb < n && isIdent(e.at(wb)) {
		wb++
	}
	if wb > wa {
		out = append(out, [2]int{wa, wb})
	}
	// the brackets around it, from the inside out
	open, close := "([{", ")]}"
	var stack []int
	found := 0
	for j := a - 1; j >= 0 && j > a-20000 && found < 8; j-- {
		r := e.at(j)
		if i := strings.IndexRune(close, r); i >= 0 {
			stack = append(stack, i)
			continue
		}
		i := strings.IndexRune(open, r)
		if i < 0 {
			continue
		}
		if k := len(stack); k > 0 {
			if stack[k-1] == i {
				stack = stack[:k-1]
			}
			continue
		}
		d := 0
	scan:
		for k := j; k < n && k < j+20000; k++ {
			switch e.at(k) {
			case rune(open[i]):
				d++
			case rune(close[i]):
				d--
				if d == 0 {
					if k >= b {
						out = append(out, [2]int{j + 1, k}, [2]int{j, k + 1})
						found++
					}
					break scan
				}
			}
		}
	}
	// the line: without its indent, then whole, then everything
	la, lb := e.Buf.lineOf(a), e.Buf.lineOf(b)
	ls, le := e.Buf.lineStart(la), e.Buf.lineEnd(lb)
	ts, te := ls, le
	for ts < te && (e.at(ts) == ' ' || e.at(ts) == '\t') {
		ts++
	}
	for te > ts && (e.at(te-1) == ' ' || e.at(te-1) == '\t' || e.at(te-1) == '\r') {
		te--
	}
	out = append(out, [2]int{ts, te}, [2]int{ls, le}, [2]int{0, n})
	return out
}

// ExpandSelection widens the selection to the next larger piece of text.
func (e *CodeEditor) ExpandSelection() {
	a, b := e.Selection()
	if !(len(e.expHist) > 0 && e.expLast == [2]int{a, b}) {
		e.expHist = e.expHist[:0]
	}
	best, bestLen := [2]int{-1, -1}, 1<<62
	for _, c := range e.selCandidates(a, b) {
		if c[0] <= a && c[1] >= b && (c[0] < a || c[1] > b) && c[1]-c[0] < bestLen {
			best, bestLen = c, c[1]-c[0]
		}
	}
	if best[0] < 0 {
		return
	}
	e.expHist = append(e.expHist, [2]int{a, b})
	e.anchor, e.caret = best[0], best[1]
	e.expLast = best
	e.scrollCaret = true
}

// ShrinkSelection takes the last ExpandSelection back; without one it
// collapses the selection to the caret.
func (e *CodeEditor) ShrinkSelection() {
	a, b := e.Selection()
	if n := len(e.expHist); n > 0 && e.expLast == [2]int{a, b} {
		prev := e.expHist[n-1]
		e.expHist = e.expHist[:n-1]
		e.anchor, e.caret = prev[0], prev[1]
		e.expLast = prev
		e.scrollCaret = true
		return
	}
	e.anchor = e.caret
}
