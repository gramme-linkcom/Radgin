package editor

import "sort"

// ---------------------------------------------------------------- soft wrap (表示 > 折り返し)
//
// With Wrap on, a line wider than the window is drawn on several rows,
// broken after a space where it can, else at the edge. The text is not
// changed. Each line's first row is cached per version and width; huge
// files are not wrapped (they would be measured on every edit).

const wrapMaxBytes = 4 << 20

type wrapCache struct {
	ver, cols, n, fv int
	rows             []int // rows[i]: the first row of line i; rows[n]: the total
}

// wrapping: whether the lines are being wrapped now.
func (e *CodeEditor) wrapping() bool {
	return e.Wrap && e.wrapCols > 0 && e.Buf.NBytes <= wrapMaxBytes
}

// wrapBreaks appends to out the columns where line's rows after the first
// start, for rows of width columns.
func wrapBreaks(line []rune, width int, out []int) []int {
	start, c, space := 0, 0, -1
	for _, r := range line {
		w := runeCols(r, c)
		if c+w > start+width && c > start {
			b := c
			if space > start {
				b = space
			}
			out = append(out, b)
			start = b
			space = -1
		}
		c += w
		if r == ' ' || r == '\t' {
			space = c
		}
	}
	return out
}

// brks is the columns where line's rows start: [0] when not wrapping.
func (e *CodeEditor) brks(line []rune) []int {
	e.brkBuf = append(e.brkBuf[:0], 0)
	if e.wrapping() {
		e.brkBuf = wrapBreaks(line, e.wrapCols, e.brkBuf)
	}
	return e.brkBuf
}

func (e *CodeEditor) wrapRows() []int {
	n := e.Buf.lineCount()
	w := &e.wrap
	cols := 0
	if e.wrapping() {
		cols = e.wrapCols
	}
	if w.rows != nil && w.ver == e.Buf.Version && w.cols == cols && w.n == n && w.fv == e.foldVer {
		return w.rows
	}
	w.ver, w.cols, w.n, w.fv = e.Buf.Version, cols, n, e.foldVer
	if cap(w.rows) < n+1 {
		w.rows = make([]int, n+1)
	}
	w.rows = w.rows[:n+1]
	var tmp []int
	r := 0
	for i := range n {
		w.rows[i] = r
		if e.hidden(i) {
			continue // a folded line takes no row
		}
		tmp = tmp[:0]
		if cols > 0 {
			tmp = wrapBreaks(e.Buf.line(i), cols, tmp)
		}
		r += 1 + len(tmp)
	}
	w.rows[n] = r
	return w.rows
}

// lineRow is the first row of line i.
func (e *CodeEditor) lineRow(i int) int {
	if !e.rowMapped() {
		return i
	}
	rs := e.wrapRows()
	return rs[min(max(i, 0), len(rs)-1)]
}

func (e *CodeEditor) totalRows() int {
	if !e.rowMapped() {
		return e.Buf.lineCount()
	}
	rs := e.wrapRows()
	return rs[len(rs)-1]
}

// lineOfRow is the line drawn on row r (clamped to the text).
func (e *CodeEditor) lineOfRow(r int) int {
	n := e.Buf.lineCount()
	if !e.rowMapped() {
		return min(max(r, 0), n-1)
	}
	rs := e.wrapRows()
	l := sort.SearchInts(rs[:n], r+1) - 1
	return min(max(l, 0), n-1)
}

// visRow: the row of rune offset off, and its column within that row.
func (e *CodeEditor) visRow(off int) (row, col int) {
	l := e.Buf.lineOf(off)
	line := e.Buf.line(l)
	c := colOf(line, off-e.Buf.lineStart(l))
	b := e.brks(line)
	k := sort.SearchInts(b, c+1) - 1
	return e.lineRow(l) + k, c - b[k]
}

// offsetAtRow is the rune offset nearest to column col of row r.
func (e *CodeEditor) offsetAtRow(r int, col float32) int {
	l := e.lineOfRow(r)
	line := e.Buf.line(l)
	b := e.brks(line)
	k := min(max(r-e.lineRow(l), 0), len(b)-1)
	c := float32(b[k]) + max(col, 0)
	if k+1 < len(b) {
		c = min(c, float32(b[k+1])-0.6) // stay on this row
	}
	return e.Buf.lineStart(l) + idxAtCol(line, c)
}
