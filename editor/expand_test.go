package editor

import (
	"testing"

	"radgin/core"
)

func selText(e *CodeEditor) string {
	a, b := e.Selection()
	return string([]rune(e.Buf.String())[a:b])
}

func TestExpandSelection(t *testing.T) {
	src := "int f(int a) {\n    return g(a + 1, b);\n}\n"
	e := newTestEditor(src)
	e.PlaceCaret(len("int f(int a) {\n    return g(a + ") + 1) // inside "1"
	var steps []string
	for i := 0; i < 10; i++ {
		e.ExpandSelection()
		steps = append(steps, selText(e))
	}
	if steps[0] != "1" || steps[1] != "a + 1, b" || steps[2] != "(a + 1, b)" || steps[3] != "g(a + 1, b)" || steps[4] != "return g(a + 1, b);" { // word, inside, with brackets, the call, the statement
		t.Fatalf("steps %q", steps)
	}
	if steps[len(steps)-1] != src {
		t.Fatalf("the last step is not the whole file: %q", steps[len(steps)-1])
	}
	// shrink walks back over the same steps
	for i := len(steps) - 2; i >= 0; i-- {
		e.ShrinkSelection()
		if got := selText(e); got != steps[i] {
			t.Fatalf("shrink to step %d: got %q want %q", i, got, steps[i])
		}
	}
}

func TestProblemsAndNext(t *testing.T) {
	e := newTestEditor("a\nb\nc\nd\ne\n")
	e.SetToolDiagnostics("ruff", "Ruff", []core.Diagnostic{
		{Line: 4, Col: 1, Severity: "warning", Message: "w"},
		{Line: 2, Col: 3, Severity: "error", Message: "e"},
	})
	ps := e.Problems()
	if len(ps) != 2 || ps[0].Line != 2 || ps[1].Line != 4 {
		t.Fatalf("problems %+v", ps)
	}
	if er, w := e.ProblemCounts(); er != 1 || w != 1 {
		t.Errorf("counts %d %d", er, w)
	}
	e.PlaceCaret(0)
	p, _ := e.NextProblem(1)
	if p.Line != 2 {
		t.Errorf("first next: %+v", p)
	}
	if p, _ = e.NextProblem(1); p.Line != 4 {
		t.Errorf("second next: %+v", p)
	}
	if p, _ = e.NextProblem(1); p.Line != 2 {
		t.Errorf("wrap around: %+v", p)
	}
	if p, _ = e.NextProblem(-1); p.Line != 4 {
		t.Errorf("previous wraps: %+v", p)
	}
	if p, _ = e.NextProblem(-1); p.Line != 2 {
		t.Errorf("previous: %+v", p)
	}
}

func TestLastEdit(t *testing.T) {
	a, b := newTestEditor("hello\n"), newTestEditor("world\n")
	if _, s := a.LastEdit(); s != 0 {
		t.Fatal("no edit yet")
	}
	a.apply(5, 5, []rune("!"))
	b.apply(0, 0, []rune("x"))
	oa, sa := a.LastEdit()
	_, sb := b.LastEdit()
	if oa != 6 || sb <= sa {
		t.Errorf("a at %d stamp %d, b stamp %d", oa, sa, sb)
	}
}
