package editor

import (
	"sort"
	"sync/atomic"
	"time"
)

// Problem is one thing wrong in the file: an error or a warning (1-based
// line and column).
type Problem struct {
	Line, Col int
	Sev, Msg  string
}

// eachProblem calls fn for every mark that counts: a mark of a stronger
// source (compiler, then external checkers, then lint) hides the weaker ones
// on its line.
func (e *CodeEditor) eachProblem(fn func(d diagLine)) {
	if e.probSeen == nil {
		e.probSeen, e.probGot = map[int]bool{}, map[int]bool{}
	}
	clear(e.probSeen)
	for _, layer := range e.markLayers() {
		clear(e.probGot)
		for _, ds := range layer {
			for _, d := range ds {
				if !e.probSeen[d.line] {
					fn(d)
					e.probGot[d.line] = true
				}
			}
		}
		for l := range e.probGot {
			e.probSeen[l] = true
		}
	}
}

// Problems lists what the compiler, the checkers and the lint found, by position.
func (e *CodeEditor) Problems() []Problem {
	var out []Problem
	e.eachProblem(func(d diagLine) { out = append(out, Problem{d.line + 1, d.col + 1, d.sev, d.msg}) })
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Line != out[j].Line {
			return out[i].Line < out[j].Line
		}
		return out[i].Col < out[j].Col
	})
	return out
}

// ProblemCounts: how many errors and warnings the file has (cheap enough to
// ask every frame).
func (e *CodeEditor) ProblemCounts() (errs, warns int) {
	e.eachProblem(func(d diagLine) {
		if d.sev == "error" {
			errs++
		} else {
			warns++
		}
	})
	return
}

// NextProblem moves the caret to the next problem (dir 1) or the previous
// one (dir -1), starting over at the other end of the file.
func (e *CodeEditor) NextProblem(dir int) (Problem, bool) {
	ps := e.Problems()
	if len(ps) == 0 {
		return Problem{}, false
	}
	l := e.Buf.lineOf(e.caret)
	c := e.caret - e.Buf.lineStart(l)
	pick := ps[0]
	if dir < 0 {
		pick = ps[len(ps)-1]
	}
	for i := range ps {
		p := ps[i]
		pc := p.Col - 1 // a mark may lie past the end of its line
		if p.Line-1 < e.Buf.lineCount() {
			pc = min(pc, e.Buf.lineEnd(p.Line-1)-e.Buf.lineStart(p.Line-1))
		}
		after := p.Line-1 > l || p.Line-1 == l && pc > c
		before := p.Line-1 < l || p.Line-1 == l && pc < c
		if dir > 0 && after {
			pick = p
			break
		}
		if dir < 0 && before {
			pick = p // the last one before the caret wins
		}
	}
	e.JumpTo(pick.Line-1, pick.Col-1)
	return pick, true
}

// ---------------------------------------------------------------- last edit

var editClock atomic.Int64

// noteEdit remembers where (and when, as a counter) the text last changed.
func (e *CodeEditor) noteEdit(at int) {
	e.lastEditAt, e.lastEditStamp, e.lastEditTime = at, editClock.Add(1), time.Now()
}

// LastEdit tells where the text was last changed and when (a counter that
// grows with every edit in any editor; 0 if never).
func (e *CodeEditor) LastEdit() (off int, stamp int64) {
	return min(e.lastEditAt, e.Buf.Len()), e.lastEditStamp
}
