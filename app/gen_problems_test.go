package main

import (
	"image"
	"os"
	"path/filepath"
	"testing"

	"gioui.org/layout"

	"radgin/core"
	"radgin/theme"
)

func TestJumpForwardAndLastEdit(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.go"), filepath.Join(dir, "b.go")
	os.WriteFile(a, []byte("package a\n\nfunc A() {}\n"), 0o644)
	os.WriteFile(b, []byte("package b\n\nfunc B() {}\n"), 0o644)
	u := memUI()
	u.setRoot(dir)
	u.openPath(a)
	u.curTab().ed.PlaceCaret(3)
	// a jump from a.go to b.go, back, and forward again
	u.jumpTo(core.LSPLocation{Path: b, Line: 2, Col: 5})
	if !samePath(u.curTab().path, b) {
		t.Fatalf("not at b.go: %s", u.curTab().path)
	}
	u.jumpBack()
	if !samePath(u.curTab().path, a) || u.curTab().ed.Caret() != 3 {
		t.Fatalf("back: %s at %d", u.curTab().path, u.curTab().ed.Caret())
	}
	if len(u.fwd) != 1 {
		t.Fatalf("forward history %v", u.fwd)
	}
	u.jumpForward()
	if !samePath(u.curTab().path, b) {
		t.Fatalf("forward: %s", u.curTab().path)
	}
	// a new jump forgets the forward history
	u.jumpBack()
	u.jumpTo(core.LSPLocation{Path: b, Line: 0, Col: 0})
	if len(u.fwd) != 0 {
		t.Errorf("forward history survived a new jump: %v", u.fwd)
	}

	// the last edit is the one in the most recently changed file
	u.openPath(a)
	u.curTab().ed.PlaceCaret(0)
	u.openPath(b)
	ed := u.curTab().ed
	ed.PlaceCaret(len("package b\n"))
	ed.ReplaceText("package b\n// x\n\nfunc B() {}\n")
	u.openPath(a)
	u.goLastEdit()
	if !samePath(u.curTab().path, b) {
		t.Errorf("last edit is in b.go, but at %s", u.curTab().path)
	}
}

func TestProblemsList(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.py")
	os.WriteFile(a, []byte("x = 1\ny = 2\nz = 3\n"), 0o644)
	u := memUI()
	u.setRoot(dir)
	u.openPath(a)
	ed := u.curTab().ed
	ed.SetToolDiagnostics("ruff", "Ruff", []core.Diagnostic{{Line: 3, Col: 1, Severity: "error", Message: "boom"}, {Line: 1, Col: 1, Severity: "warning", Message: "meh"}})
	rows := u.allProblems()
	if len(rows) != 2 || rows[0].p.Line != 1 || rows[1].p.Line != 3 || !samePath(rows[0].path, a) {
		t.Fatalf("rows %+v", rows)
	}
	if e, w := u.problemCounts(); e != 1 || w != 1 {
		t.Errorf("counts %d %d", e, w)
	}
	u.goToProblem(rows[1])
	if l, _ := ed.CaretPos(); l != 3 {
		t.Errorf("went to line %d", l)
	}
	ed.PlaceCaret(0)
	u.nextProblem(1) // the one under the caret is not "next"
	if l, _ := ed.CaretPos(); l != 3 {
		t.Errorf("next problem from the first: line %d", l)
	}
	u.nextProblem(1)
	if l, _ := ed.CaretPos(); l != 1 {
		t.Errorf("next problem wraps to the first: line %d", l)
	}
}

// RADGIN_SHOT=dir: the 問題 panel.
func TestShotProblems(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "main.py")
	os.WriteFile(a, []byte("x = 1\ny = undefined\nimport os\n"), 0o644)
	u := memUI()
	u.setRoot(dir)
	u.openPath(a)
	u.curTab().ed.SetToolDiagnostics("ruff", "Ruff", []core.Diagnostic{
		{Line: 2, Col: 5, Severity: "error", Message: "F821 Undefined name `undefined`"},
		{Line: 3, Col: 8, Severity: "warning", Message: "F401 `os` imported but unused"}})
	shot(t, "problems", image.Pt(760, 120), func(gtx layout.Context) {
		theme.Fill(gtx, image.Rectangle{Max: gtx.Constraints.Max}, theme.Bg1)
		u.problemsBody(gtx)
	})
}
