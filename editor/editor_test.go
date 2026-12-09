package editor

import (
	"testing"
)

func newTestEditor(text string) *CodeEditor {
	e := &CodeEditor{bps: map[int]bool{}, debugLine: -1, wantCol: -1, centerLine: -1}
	e.composition.Start, e.composition.End = -1, -1
	e.SetText(text)
	return e
}

func TestSnippetLinkedFields(t *testing.T) {
	e := newTestEditor("$0")
	e.expandSnippet(0, 0, "for (int ${i} = 0; ${i} < ${n}; ${i}++) {\n\t${}\n}")
	if a, b := e.Selection(); e.Buf.str(a, b) != "i" {
		t.Fatalf("first field not selected: %q", e.Buf.str(a, b))
	}
	e.typeChar("j")
	if got := e.Text(); got != "for (int j = 0; j < n; j++) {\n    \n}" {
		t.Fatalf("mirror: %q", got)
	}
	e.typeChar("k") // extends the field
	if got := e.Text(); got != "for (int jk = 0; jk < n; jk++) {\n    \n}" {
		t.Fatalf("mirror2: %q", got)
	}
	e.snipNext(false) // -> n
	if a, b := e.Selection(); e.Buf.str(a, b) != "n" {
		t.Fatalf("second field: %q", e.Buf.str(a, b))
	}
	e.insertTyped("N")
	e.snipNext(false) // -> final position inside the body
	if e.snip != nil {
		t.Fatal("session should end")
	}
	l, c := e.CaretPos()
	if l != 2 || c != 5 || e.Text() != "for (int jk = 0; jk < N; jk++) {\n    \n}" {
		t.Fatalf("final caret %d:%d text %q", l, c, e.Text())
	}
}

func TestTypingHelpers(t *testing.T) {
	e := newTestEditor("int main() $0")
	e.typeChar("{")
	if e.Text() != "int main() {}" || e.caret != 12 {
		t.Fatalf("pair: %q %d", e.Text(), e.caret)
	}
	e.newline()
	if e.Text() != "int main() {\n    \n}" {
		t.Fatalf("newline between braces: %q", e.Text())
	}
	e.typeChar("f")
	e.typeChar("(")
	e.typeChar(")") // skips over the auto-inserted closer
	if e.Text() != "int main() {\n    f()\n}" {
		t.Fatalf("skip closer: %q", e.Text())
	}
	e.moveTo(e.Buf.lineStart(1)+4, false)
	e.backspace(false) // removes one indent level
	if e.Text() != "int main() {\nf()\n}" {
		t.Fatalf("dedent backspace: %q", e.Text())
	}
	e.undo = e.undo[:0]
	e.anchor, e.caret = 0, 0
	e.toggleComment()
	if e.Text() != "// int main() {\nf()\n}" {
		t.Fatalf("comment: %q", e.Text())
	}
	e.toggleComment()
	if e.Text() != "int main() {\nf()\n}" {
		t.Fatalf("uncomment: %q", e.Text())
	}
}

func TestBreakpointsFollowEdits(t *testing.T) {
	e := newTestEditor("a\nb\nc\nd")
	e.SetBreakpoints([]int{3})
	e.moveTo(0, false)
	e.edit(0, 0, "x\n", "other") // insert a line at the top
	if bp := e.Breakpoints(); len(bp) != 1 || bp[0] != 4 {
		t.Fatalf("after insert: %v", bp)
	}
	e.edit(0, 2, "", "other") // remove it again
	if bp := e.Breakpoints(); len(bp) != 1 || bp[0] != 3 {
		t.Fatalf("after delete: %v", bp)
	}
	e.restore(&e.undo, &e.redo)
	if e.Text() != "x\na\nb\nc\nd" {
		t.Fatalf("undo: %q", e.Text())
	}
}

func TestColumns(t *testing.T) {
	line := []rune("a\tあx")
	if colOf(line, 2) != 4 || colOf(line, 3) != 6 {
		t.Fatalf("cols %d %d", colOf(line, 2), colOf(line, 3))
	}
	if idxAtCol(line, 4.9) != 2 || idxAtCol(line, 5.1) != 3 {
		t.Fatalf("idxAtCol")
	}
}
