package editor

import "testing"

const cSrc = "int main() {\n    if (x) {\n        y();\n    }\n    z();\n}\nint g;\n"

func TestFoldRange(t *testing.T) {
	e := newTestEditor(cSrc)
	end, closer, ok := e.foldRange(0)
	if !ok || end != 5 || closer != "}" {
		t.Errorf("main: end %d closer %q ok %v", end, closer, ok)
	}
	end, closer, ok = e.foldRange(1)
	if !ok || end != 3 || closer != "}" {
		t.Errorf("if: end %d closer %q ok %v", end, closer, ok)
	}
	if e.foldable(2) || e.foldable(4) || e.foldable(6) {
		t.Error("a flat line is foldable")
	}

	py := newTestEditor("def f():\n    a = 1\n\n    b = 2\n\nx = 3\n")
	end, closer, ok = py.foldRange(0)
	if !ok || end != 3 || closer != "" {
		t.Errorf("python: end %d closer %q ok %v", end, closer, ok)
	}
	// the blank line after the block is not part of it
	if py.hidden(4) {
		t.Error("blank line after")
	}
}

func TestFoldRows(t *testing.T) {
	e := newTestEditor(cSrc) // 7 lines
	if !e.Fold(0) {
		t.Fatal("no fold")
	}
	// main's line, the line after the block (int g;) and the empty last one
	if e.totalRows() != 3 || e.lineRow(0) != 0 || e.lineRow(6) != 1 {
		t.Errorf("rows %d, line 6 on row %d", e.totalRows(), e.lineRow(6))
	}
	for l := 1; l <= 5; l++ {
		if !e.hidden(l) {
			t.Errorf("line %d is shown", l)
		}
	}
	if e.hidden(0) || e.hidden(6) {
		t.Error("the first or last line is hidden")
	}
	if l := e.lineOfRow(1); l != 6 {
		t.Errorf("row 1 is line %d", l)
	}
	// moving down from the folded line lands after the block
	r, _ := e.visRow(0)
	if off := e.offsetAtRow(r+1, 0); e.Buf.lineOf(off) != 6 {
		t.Errorf("down from the fold: line %d", e.Buf.lineOf(off))
	}
	// the caret that was inside came to the end of the first line
	e2 := newTestEditor(cSrc)
	e2.PlaceCaret(e2.Buf.lineStart(2) + 3)
	e2.Fold(0)
	if e2.Buf.lineOf(e2.caret) != 0 {
		t.Errorf("caret on line %d", e2.Buf.lineOf(e2.caret))
	}
	// an unfolded text has a row for each line again
	e.UnfoldAll()
	if e.totalRows() != 8 || e.lineRow(6) != 6 {
		t.Errorf("after unfold: %d rows", e.totalRows())
	}
}

func TestFoldFollowsEdits(t *testing.T) {
	e := newTestEditor(cSrc)
	e.Fold(1) // the if block: lines 2..3
	e.edit(0, 0, "// top\n", "other")
	if len(e.folds) != 1 || e.folds[0].start != 2 || e.folds[0].end != 4 {
		t.Fatalf("after an edit above: %+v", e.folds)
	}
	if !e.hidden(3) || e.hidden(5) {
		t.Error("hidden lines did not move with it")
	}
	// typing at the end of the first line keeps it
	e.edit(e.Buf.lineEnd(2), e.Buf.lineEnd(2), " // c", "other")
	if len(e.folds) != 1 {
		t.Fatalf("typing on the first line dropped it: %+v", e.folds)
	}
	// an edit that reaches into the hidden lines opens it
	e.edit(e.Buf.lineStart(3), e.Buf.lineStart(3), "q();\n", "other")
	if len(e.folds) != 0 {
		t.Fatalf("an edit inside kept it: %+v", e.folds)
	}
	// undo and redo go through the same path
	e2 := newTestEditor(cSrc)
	e2.Fold(1)
	e2.edit(0, 0, "x\n", "other")
	e2.restore(&e2.undo, &e2.redo)
	if len(e2.folds) != 1 || e2.folds[0].start != 1 {
		t.Fatalf("after undo: %+v", e2.folds)
	}
}

func TestFoldAllAndReveal(t *testing.T) {
	e := newTestEditor("a:\n  b:\n    c: 1\n  d: 2\ne:\n  f: 1\n")
	e.FoldAll()
	if len(e.folds) != 2 || e.folds[0].start != 0 || e.folds[1].start != 4 {
		t.Fatalf("fold all: %+v", e.folds)
	}
	if e.totalRows() != 3 { // two folded lines and the empty one at the end
		t.Errorf("rows %d", e.totalRows())
	}
	// a jump into a hidden line opens the fold that hides it
	e.PlaceCaret(e.Buf.lineStart(2))
	e.revealCaret()
	if e.hidden(2) || len(e.folds) != 1 {
		t.Errorf("reveal: %+v", e.folds)
	}
	e.UnfoldAll()
	if e.Folded() != 0 {
		t.Error("unfold all")
	}
}

func TestFoldCommands(t *testing.T) {
	e := newTestEditor(cSrc)
	e.PlaceCaret(e.Buf.lineStart(2) + 2) // inside the if block, not on a block start
	if !e.FoldAtCaret() || len(e.folds) != 1 || e.folds[0].start != 1 {
		t.Fatalf("fold around the caret: %+v", e.folds)
	}
	if e.Buf.lineOf(e.caret) != 1 {
		t.Errorf("caret on line %d", e.Buf.lineOf(e.caret))
	}
	if !e.UnfoldAtCaret() || len(e.folds) != 0 {
		t.Error("unfold at caret")
	}
	if !e.ToggleFold(0) || len(e.folds) != 1 || !e.ToggleFold(0) || len(e.folds) != 0 {
		t.Error("toggle")
	}
}

func TestFoldWithWrap(t *testing.T) {
	e := newTestEditor("a:\n  b: aaaa bbbb cccc dddd eeee ffff\n  c: 1\nd: 2\n")
	e.Wrap, e.wrapCols = true, 10
	if e.totalRows() <= 4 {
		t.Fatalf("no wrapped rows: %d", e.totalRows())
	}
	rowsOpen := e.totalRows()
	e.Fold(0)
	if e.totalRows() != 3 {
		t.Errorf("folded and wrapped: %d rows (was %d)", e.totalRows(), rowsOpen)
	}
	if e.lineOfRow(1) != 3 {
		t.Errorf("row 1 is line %d", e.lineOfRow(1))
	}
}

func TestWordAtCaret(t *testing.T) {
	e := newTestEditor("int foo_bar = baz(1);\n")
	for off, want := range map[int]string{4: "foo_bar", 7: "foo_bar", 11: "foo_bar", 12: "", 14: "baz", 17: "baz", 18: "1", 20: ""} {
		e.PlaceCaret(off)
		if got := e.WordAtCaret(); got != want {
			t.Errorf("at %d: %q, want %q", off, got, want)
		}
	}
	e.anchor, e.caret = 4, 11
	if e.WordAtCaret() != "foo_bar" {
		t.Error("selection")
	}
}

func TestReplaceTextKeepsPlace(t *testing.T) {
	e := newTestEditor("int  main( ){\nreturn  0;\n}\n")
	e.PlaceCaret(e.Buf.lineStart(1) + 8) // after "return  "
	if !e.ReplaceText("int main() {\n    return 0;\n}\n") {
		t.Fatal("no change")
	}
	if e.Text() != "int main() {\n    return 0;\n}\n" {
		t.Fatalf("text %q", e.Text())
	}
	l := e.Buf.lineOf(e.caret)
	if l != 1 || e.caret-e.Buf.lineStart(l) != 4+len("return ") {
		t.Errorf("caret on line %d col %d", l, e.caret-e.Buf.lineStart(l))
	}
	e.restore(&e.undo, &e.redo)
	if e.Text() != "int  main( ){\nreturn  0;\n}\n" {
		t.Errorf("undo: %q", e.Text())
	}
	if e.ReplaceText(e.Text()) {
		t.Error("same text reported as a change")
	}
}

func TestReplaceTextTellsTheApp(t *testing.T) {
	e := newTestEditor("a  b\n")
	n := 0
	e.OnChange = func() { n++ }
	if !e.ReplaceText("a b\n") || n != 1 {
		t.Errorf("OnChange called %d times", n)
	}
	e.ReplaceText("a b\n")
	if n != 1 {
		t.Error("called for no change")
	}
}

func TestBreakpointInfo(t *testing.T) {
	e := newTestEditor("a\nb\nc\nd\n")
	calls := 0
	e.OnBreakpoint = func(int, bool) { calls++ }
	e.SetBreakpointInfo(3, BPInfo{Cond: "i == 2"})
	if lines := e.Breakpoints(); len(lines) != 1 || lines[0] != 3 || calls != 1 {
		t.Fatalf("breakpoints %v, calls %d", lines, calls)
	}
	if b, ok := e.BreakpointInfoAt(3); !ok || b.Cond != "i == 2" {
		t.Fatalf("info %+v %v", b, ok)
	}
	// the extras move with their line
	e.apply(0, 0, []rune("x\n"))
	if m := e.BreakpointInfos(); m[4].Cond != "i == 2" || len(m) != 1 {
		t.Errorf("after an inserted line: %v", m)
	}
	// plain info clears; removing the breakpoint removes the extras
	e.SetBreakpointInfo(4, BPInfo{})
	if len(e.BreakpointInfos()) != 0 || len(e.Breakpoints()) != 1 {
		t.Error("plain should keep the breakpoint but drop the extras")
	}
	e.SetBreakpointInfo(4, BPInfo{Log: "i = {i}"})
	e.toggleBP(3)
	if len(e.BreakpointInfos()) != 0 || len(e.Breakpoints()) != 0 {
		t.Error("toggling off should drop everything")
	}
	e.SetBreakpointInfo(99, BPInfo{Cond: "x"}) // out of range: ignored
	if len(e.Breakpoints()) != 0 {
		t.Error("out of range line")
	}
}
