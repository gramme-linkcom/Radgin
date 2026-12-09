package editor

import "testing"

func TestEachCaret(t *testing.T) {
	e := newTestEditor("ab\nab\nab")
	e.caret, e.anchor = 2, 2
	e.addCaret(5, 5)
	e.addCaret(8, 8)
	e.multiType("X")
	if got := e.Buf.String(); got != "abX\nabX\nabX" {
		t.Fatalf("type: %q", got)
	}
	e.eachCaret(func() { e.backspace(false) })
	if got := e.Buf.String(); got != "ab\nab\nab" {
		t.Fatalf("backspace: %q", got)
	}
	e.restore(&e.undo, &e.redo)
	if got := e.Buf.String(); got != "abX\nabX\nabX" {
		t.Fatalf("undo: %q", got)
	}
	e.caret, e.anchor = 2, 0
	e.extra = nil
	e.selectAllMatches()
	if e.Carets() != 3 {
		t.Fatalf("matches: %d", e.Carets())
	}
}
