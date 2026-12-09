package editor

import (
	"strings"
	"testing"
	"time"

	"gioui.org/layout"
	"gioui.org/op"

	"radgin/core"
)

func labelsOf(items []CompItem) string {
	var b strings.Builder
	for _, it := range items {
		b.WriteString(it.Label + " ")
	}
	return b.String()
}

func TestSenseCompletionInPython(t *testing.T) {
	e := newTestEditor("from collections import deque\nq = deque()\nq$0")
	e.Lang = LangPy
	e.typeChar(".")
	e.refreshCompletion(false)
	if e.comp == nil || !strings.Contains(labelsOf(e.comp.items), "popleft") {
		t.Fatalf("after q.: %+v", e.comp)
	}
	e.closeComp()
	e.typeChar("\nqu")
	e.refreshCompletion(false)
	if e.comp == nil || !strings.HasPrefix(labelsOf(e.comp.items), "quit ") && !strings.Contains(labelsOf(e.comp.items), "quit") {
		t.Fatalf("after qu: %+v", e.comp)
	}
}

func TestSenseLintWaitsForAPause(t *testing.T) {
	e := newTestEditor("import os\n$0")
	e.Lang = LangPy
	var ops op.Ops
	t0 := time.Unix(1000, 0)
	gtx := func(d time.Duration) layout.Context { return layout.Context{Ops: &ops, Now: t0.Add(d)} }
	e.updateLint(gtx(0))
	if len(e.lint) != 1 || !strings.Contains(e.lint[0].msg, "'os'") {
		t.Fatalf("first marks: %+v", e.lint)
	}
	e.typeChar("print(os")
	e.updateLint(gtx(100 * time.Millisecond))
	if len(e.lint) != 1 {
		t.Fatalf("marks changed while typing: %+v", e.lint)
	}
	e.updateLint(gtx(600 * time.Millisecond))
	if len(e.lint) != 1 || e.lint[0].msg != "'(' が閉じていません" || e.lint[0].sev != "error" {
		t.Fatalf("after the pause: %+v", e.lint)
	}
	if msg, isErr := e.DiagAtCaret(); msg != "'(' が閉じていません" || !isErr {
		t.Fatalf("the caret line's problem: %q %v", msg, isErr)
	}
	e.NoLint = func() bool { return true }
	e.updateLint(gtx(time.Second))
	if e.lint != nil {
		t.Fatal("lint not turned off")
	}
}

// An external checker's marks come before the lint's, move with the lines
// below an edit and go from the lines it touched.
func TestToolMarks(t *testing.T) {
	e := newTestEditor("import os\nx = 1\n\ny = 2$0")
	e.Lang = LangPy
	var ops op.Ops
	gtx := layout.Context{Ops: &ops, Now: time.Unix(1000, 0)}
	e.updateLint(gtx)
	if len(e.lint) != 1 {
		t.Fatalf("the lint's own: %+v", e.lint)
	}
	e.SetToolDiagnostics("ruff", "Ruff", []core.Diagnostic{
		{Line: 1, Col: 8, Severity: "warning", Message: "F401 `os` imported but unused"},
		{Line: 4, Col: 1, Severity: "error", Message: "F821 Undefined name"},
	})
	e.SetNamesChecked(true)
	e.updateLint(gtx)
	if len(e.lint) != 0 {
		t.Fatalf("Ruff checks names, so the lint's warnings step aside: %+v", e.lint)
	}
	if msg, isErr := e.DiagAtCaret(); msg != "Ruff: F821 Undefined name" || !isErr {
		t.Fatalf("the caret line: %q %v", msg, isErr)
	}
	e.caret, e.anchor = 0, 0
	e.typeChar("# top\n") // a whole line in front: everything moves down
	if l := e.tools[0].marks; len(l) != 2 || l[0].line != 1 || l[1].line != 4 {
		t.Fatalf("after a line above: %+v", l)
	}
	e.caret = len("# top\nimport os")
	e.anchor = e.caret
	e.typeChar(", sys") // on the line of the first mark: it goes
	if l := e.tools[0].marks; len(l) != 1 || l[0].line != 4 {
		t.Fatalf("after editing the marked line: %+v", l)
	}
	e.SetToolDiagnostics("ruff", "Ruff", nil)
	if msg, _ := e.DiagAtCaret(); msg != "" {
		t.Fatalf("cleared, yet %q", msg)
	}
	e.ClearToolDiagnostics()
	e.SetNamesChecked(false)
	e.updateLint(gtx)
	if len(e.lint) != 2 {
		t.Fatalf("the lint's warnings again (os and sys unused): %+v", e.lint)
	}
}
