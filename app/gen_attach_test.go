package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gioui.org/layout"

	"radgin/dap"
)

func TestAttachPicker(t *testing.T) {
	u := memUI()
	u.attachProcess()
	if len(u.pal.choices) != len(dap.AttachKinds) || !strings.Contains(u.pal.choices[0].label, "C / C++") {
		t.Fatalf("kinds: %+v", u.pal.choices)
	}
	u.pal.choices[0].run(layout.Context{})
	if !pump(u, func() bool { return len(u.pal.choices) > 0 && strings.Contains(u.pal.choices[0].label, "PID ") }) {
		t.Fatal("no process list")
	}
	for _, it := range u.pal.choices {
		if !strings.Contains(it.label, "PID ") {
			t.Fatalf("item without PID: %q", it.label)
		}
	}
}

// TestAttachThroughUI attaches to a real running program, stops at the
// breakpoint, and lets go of it with Shift+F5 without killing it.
func TestAttachThroughUI(t *testing.T) {
	if os.Getenv("RADGIN_TEST_DBG") == "" {
		t.Skip()
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "loop.cpp")
	os.WriteFile(src, []byte("#include <chrono>\n#include <thread>\nint work(int n) {\n  int twice = n * 2;\n  return twice;\n}\nint main() {\n  for (int i = 0;; i++) {\n    work(i);\n    std::this_thread::sleep_for(std::chrono::milliseconds(50));\n  }\n}\n"), 0o644)
	exe := filepath.Join(dir, "loop.exe")
	if out, err := exec.Command("g++", "-g", "-O0", src, "-o", exe).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	c := exec.Command(exe)
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	gone := make(chan struct{})
	go func() { c.Wait(); close(gone) }()
	t.Cleanup(func() { c.Process.Kill() })

	u := memUI()
	u.setRoot(dir)
	u.openPath(src)
	u.cur().JumpTo(3, 0)
	u.cur().ToggleBreakpointAtCaret()
	u.attachTo("cpp", dap.Proc{PID: c.Process.Pid, Name: "loop.exe"})
	if !pump(u, func() bool { return u.gdbg.paused && len(u.gdbg.frames) > 0 }) {
		t.Fatalf("did not stop: %q", u.gdbg.status)
	}
	if f := u.gdbg.frames[0]; f.Name != "work" || f.Line != 4 {
		t.Fatalf("stopped at %+v", f)
	}
	u.dbgCmd("stop")
	if !pump(u, func() bool { return !u.gdbg.active }) {
		t.Fatal("session did not end")
	}
	select {
	case <-gone:
		t.Fatal("Shift+F5 killed the attached program")
	case <-time.After(1500 * time.Millisecond):
	}
}
