package editor

import (
	"slices"
	"sort"
	"strings"
	"unicode"
)

// ---------------------------------------------------------------- find / replace
//
// The editor highlights every match of the current query; the UI's find bar
// drives it through these methods.

type searchState struct {
	query     []rune
	matchCase bool
	ver       int // buffer version the matches were computed for
	matches   []int
	valid     bool
}

// SetSearch sets the highlighted query ("" clears it).
func (e *CodeEditor) SetSearch(q string, matchCase bool) {
	rs := []rune(q)
	if string(rs) == string(e.srch.query) && matchCase == e.srch.matchCase {
		return
	}
	e.srch = searchState{query: rs, matchCase: matchCase}
}

// WordAtCaret is the name the caret is in or touches (the selection when one
// is made), "" when there is none.
func (e *CodeEditor) WordAtCaret() string {
	if s := e.SelectedText(); s != "" {
		if strings.ContainsAny(s, "\n") {
			return ""
		}
		return s
	}
	l := e.Buf.lineOf(e.caret)
	line := e.Buf.line(l)
	i := e.caret - e.Buf.lineStart(l)
	a, b := i, i
	for a > 0 && isIdent(line[a-1]) {
		a--
	}
	for b < len(line) && isIdent(line[b]) {
		b++
	}
	return string(line[a:b])
}

func (e *CodeEditor) SelectedText() string {
	a, b := e.Selection()
	return e.Buf.str(a, b)
}

func foldRune(r rune, matchCase bool) rune {
	if matchCase {
		return r
	}
	return unicode.ToLower(r)
}

// matches returns the start offsets of non-overlapping matches.
func (e *CodeEditor) matches() []int {
	s := &e.srch
	if s.valid && s.ver == e.Buf.Version {
		return s.matches
	}
	s.valid, s.ver, s.matches = true, e.Buf.Version, s.matches[:0]
	q := s.query
	if len(q) == 0 {
		return nil
	}
	fq := make([]rune, len(q))
	for i, r := range q {
		fq[i] = foldRune(r, s.matchCase)
	}
	find := func(t []rune, base int) {
		for i := 0; i+len(q) <= len(t); {
			ok := true
			for j := range fq {
				if foldRune(t[i+j], s.matchCase) != fq[j] {
					ok = false
					break
				}
			}
			if ok {
				s.matches = append(s.matches, base+i)
				i += len(q)
			} else {
				i++
			}
		}
	}
	huge := e.Buf.NBytes > HugeBytes
	if slices.Contains(q, '\n') && !huge {
		find(e.Buf.runes(), 0)
		return s.matches
	}
	// line by line, without decoding the whole text at once; in a huge file
	// only around the caret, so each keystroke stays quick
	l0, l1 := 0, e.Buf.lineCount()
	if huge {
		cl := e.Buf.lineOf(e.caret)
		l0, l1 = max(0, cl-50000), min(l1, cl+50000)
	}
	var t []rune
	for l := l0; l < l1; l++ {
		t = e.Buf.lineInto(l, t)
		find(t, e.Buf.lineStart(l))
	}
	return s.matches
}

// SearchCount returns the 1-based index of the selected match (0 if the
// selection is not a match) and the number of matches.
func (e *CodeEditor) SearchCount() (int, int) {
	m := e.matches()
	a, b := e.Selection()
	if b-a == len(e.srch.query) {
		if i := sort.SearchInts(m, a); i < len(m) && m[i] == a {
			return i + 1, len(m)
		}
	}
	return 0, len(m)
}

// FindFrom selects the first match at or after off (before off when back),
// wrapping around. It reports whether there is any match.
func (e *CodeEditor) FindFrom(off int, back bool) bool {
	m := e.matches()
	if len(m) == 0 {
		return false
	}
	var k int
	if back {
		k = sort.SearchInts(m, off) - 1
		if k < 0 {
			k = len(m) - 1
		}
	} else {
		k = sort.SearchInts(m, off)
		if k == len(m) {
			k = 0
		}
	}
	e.selectMatch(m[k])
	return true
}

// FindNext moves to the next (or previous) match from the selection.
func (e *CodeEditor) FindNext(back bool) bool {
	a, b := e.Selection()
	if back {
		return e.FindFrom(a, true)
	}
	if b == a {
		return e.FindFrom(a, false)
	}
	return e.FindFrom(a+1, false)
}

func (e *CodeEditor) selectMatch(start int) {
	e.anchor, e.caret = start, start+len(e.srch.query)
	e.snip, e.comp = nil, nil
	e.wantCol = -1
	e.centerLine = e.Buf.lineOf(start)
	e.scrollCaret = true
}

// ReplaceCurrent replaces the selected match with repl and moves to the next.
func (e *CodeEditor) ReplaceCurrent(repl string) bool {
	if cur, _ := e.SearchCount(); cur == 0 {
		return e.FindNext(false)
	}
	a, b := e.Selection()
	e.edit(a, b, repl, "other")
	e.FindFrom(a+len([]rune(repl)), false)
	return true
}

// ReplaceAll replaces every match as one undo step and returns the count.
func (e *CodeEditor) ReplaceAll(repl string) int {
	m := append([]int(nil), e.matches()...)
	if len(m) == 0 {
		return 0
	}
	e.pushUndo("other", 0)
	e.lastKind = "" // never coalesce with the next edit
	rs, n := []rune(repl), len(e.srch.query)
	for i := len(m) - 1; i >= 0; i-- {
		e.apply(m[i], m[i]+n, rs)
	}
	e.caret = e.Buf.clamp(e.caret)
	e.anchor = e.caret
	e.snip, e.comp = nil, nil
	e.changed()
	return len(m)
}
