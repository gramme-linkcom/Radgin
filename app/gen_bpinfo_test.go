package main

import (
	"os"
	"path/filepath"
	"testing"

	"radgin/editor"
)

func TestBreakpointExtras(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "a.cpp")
	os.WriteFile(f, []byte("int main() {\n  int s = 0;\n  for (int i = 0; i < 3; i++) s += i;\n  return s;\n}\n"), 0o644)
	u := memUI()
	u.setRoot(dir)
	u.openPath(f)
	ed := u.cur()
	ed.JumpTo(2, 0) // the 3rd line (0-based 2)

	u.editBreakpoint("cond")
	u.pal.askFn("i == 2")
	if b, ok := ed.BreakpointInfoAt(3); !ok || b.Cond != "i == 2" {
		t.Fatalf("condition not set: %+v %v", b, ok)
	}
	u.editBreakpoint("hit")
	u.pal.askFn("many") // not a number: refused, the condition stays
	if b, _ := ed.BreakpointInfoAt(3); b.Hit != "" || b.Cond != "i == 2" {
		t.Fatalf("bad hit count was taken: %+v", b)
	}
	u.editBreakpoint("hit")
	u.pal.askFn(">=2")
	u.editBreakpoint("log")
	u.pal.askFn("i = {i}")
	specs := u.allBreakpointSpecs()[f]
	if s := specs[3]; s.Cond != "i == 2" || s.Hit != ">=2" || s.Log != "i = {i}" {
		t.Fatalf("specs %+v", specs)
	}
	// an empty answer takes the extra off
	u.editBreakpoint("cond")
	u.pal.askFn("")
	if b, _ := ed.BreakpointInfoAt(3); b.Cond != "" || b.Hit != ">=2" {
		t.Fatalf("after clearing the condition: %+v", b)
	}

	// function breakpoints
	u.addFuncBreakpoint(" solve ")
	u.addFuncBreakpoint("solve")
	u.addFuncBreakpoint("Foo::bar")
	if len(u.S.FuncBPs) != 2 || u.S.FuncBPs[0] != "solve" {
		t.Fatalf("function breakpoints %v", u.S.FuncBPs)
	}
	u.removeFuncBreakpoint("solve")
	if len(u.S.FuncBPs) != 1 || u.S.FuncBPs[0] != "Foo::bar" {
		t.Fatalf("after removing: %v", u.S.FuncBPs)
	}
	u.toggleStopOnException()
	if !u.S.StopOnException {
		t.Error("stop on exception should be on")
	}
	_ = editor.BPInfo{}
}
