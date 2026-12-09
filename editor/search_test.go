package editor

import (
	"testing"
)

func TestSearchReplace(t *testing.T) {
	e := newTestEditor("int a = A;\nint aa = a + a;\n")
	e.SetBreakpoints([]int{2})
	e.SetSearch("a", true)
	if _, n := e.SearchCount(); n != 5 { // 1 on the first line, 4 on the second
		t.Fatalf("case-sensitive count = %d", n)
	}
	e.SetSearch("a", false)
	if _, n := e.SearchCount(); n != 6 {
		t.Fatalf("case-insensitive count = %d", n)
	}
	e.SetSearch("aa", true)
	if !e.FindFrom(0, false) || e.SelectedText() != "aa" {
		t.Fatalf("find: %q", e.SelectedText())
	}
	if cur, n := e.SearchCount(); cur != 1 || n != 1 {
		t.Fatalf("count at match = %d/%d", cur, n)
	}
	e.SetSearch("a", true)
	if n := e.ReplaceAll("x"); n != 5 {
		t.Fatalf("replaced %d", n)
	}
	if got := e.Text(); got != "int x = A;\nint xx = x + x;\n" {
		t.Fatalf("after replace all: %q", got)
	}
	if bp := e.Breakpoints(); len(bp) != 1 || bp[0] != 2 {
		t.Fatalf("breakpoints moved: %v", bp)
	}
	e.restore(&e.undo, &e.redo) // one undo step
	if got := e.Text(); got != "int a = A;\nint aa = a + a;\n" {
		t.Fatalf("undo: %q", got)
	}
	// replace one at a time, wrapping around
	e.SetSearch("A", true)
	e.moveTo(e.Buf.Len(), false)
	if !e.FindNext(false) || e.SelectedText() != "A" {
		t.Fatal("wrap around")
	}
	e.ReplaceCurrent("B")
	if got := e.Text(); got != "int a = B;\nint aa = a + a;\n" {
		t.Fatalf("replace current: %q", got)
	}
}

func TestWrapSelection(t *testing.T) {
	e := newTestEditor("a + b")
	e.anchor, e.caret = 0, 5
	e.typeChar("(")
	if got := e.Text(); got != "(a + b)" || e.SelectedText() != "a + b" {
		t.Fatalf("wrap: %q sel %q", got, e.SelectedText())
	}
}
