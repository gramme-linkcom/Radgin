package dap

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestParseTasklist(t *testing.T) {
	in := "\"System Idle Process\",\"0\",\"Services\",\"0\",\"8 K\"\r\n\"System\",\"4\",\"Services\",\"0\",\"148 K\"\r\n" +
		"\"zeta.exe\",\"300\",\"Console\",\"1\",\"1,000 K\"\r\n\"Alpha.exe\",\"250\",\"Console\",\"1\",\"2,000 K\"\r\n\"Alpha.exe\",\"90\",\"Console\",\"1\",\"2,000 K\"\r\n"
	ps := parseTasklist([]byte(in))
	if len(ps) != 3 || ps[0] != (Proc{90, "Alpha.exe"}) || ps[1] != (Proc{250, "Alpha.exe"}) || ps[2] != (Proc{300, "zeta.exe"}) {
		t.Errorf("tasklist: %+v", ps)
	}
	ps = parsePs([]byte("  12 bash\n  3 init d\n"))
	if len(ps) != 2 || ps[0].PID != 12 {
		t.Errorf("ps: %+v", ps)
	}
}

// attachTarget builds and starts a program that loops for ever, calling work().
func attachTarget(t *testing.T, name, src string) (string, *exec.Cmd, chan struct{}) {
	t.Helper()
	d := t.TempDir()
	f := filepath.Join(d, name)
	os.WriteFile(f, []byte(src), 0o644)
	exe, err := buildForDebug(f)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(exe) })
	c := exec.Command(exe)
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	gone := make(chan struct{})
	go func() { c.Wait(); close(gone) }()
	t.Cleanup(func() { c.Process.Kill() })
	return f, c, gone
}

// TestAttachCpp attaches gdb to a running program: it stops at a breakpoint,
// shows the locals, steps, and on Stop lets the program go on.
func TestAttachCpp(t *testing.T) {
	if os.Getenv("RADGIN_TEST_DBG") == "" {
		t.Skip()
	}
	f, c, gone := attachTarget(t, "loop.cpp", `#include <chrono>
#include <thread>
int work(int n) {
  int twice = n * 2;
  return twice;
}
int main() {
  for (int i = 0;; i++) {
    work(i);
    std::this_thread::sleep_for(std::chrono::milliseconds(50));
  }
}
`)
	s, err := startAttachReady(c.Process.Pid, "cpp", f, 5)
	if err != nil {
		t.Fatal(err)
	}
	var th int
	select {
	case th = <-s.stops:
	case <-time.After(30 * time.Second):
		t.Fatalf("no stop at the breakpoint; output %q", s.out())
	}
	fr := framesOf(t, s.sess, th)
	if len(fr) < 2 || fr[0].Name != "work" || fr[0].Line != 5 || fr[1].Name != "main" {
		t.Fatalf("stopped at %+v", fr)
	}
	if v := varsOf(t, s.sess, fr[0].ID); v["twice"] == "" || v["n"] == "" {
		t.Fatalf("locals %v", v)
	}
	s.sess.Step("next", th)
	select {
	case <-s.stops:
	case <-time.After(20 * time.Second):
		t.Fatal("no stop after next")
	}
	s.sess.Step("continue", th)
	select {
	case <-s.stops: // the next round of the loop
	case <-time.After(20 * time.Second):
		t.Fatal("breakpoint did not hit again")
	}
	s.sess.Stop()
	select {
	case <-s.ended:
	case <-time.After(20 * time.Second):
		t.Fatal("session did not end")
	}
	select {
	case <-gone:
		t.Fatal("the program was killed by Stop; it should go on")
	case <-time.After(1500 * time.Millisecond):
	}
}

func startAttachReady(pid int, lang, file string, bp int) (*readySess, error) {
	r := &readySess{stops: make(chan int, 4), ended: make(chan struct{})}
	s, err := StartAttach(pid, lang, map[string][]int{file: {bp}}, Options{}, func(s *Session) {
		s.OnStopped = func(th int, reason, text string) { r.stops <- th }
		s.OnOutput = func(cat, text string) { r.mu.Lock(); r.buf.WriteString(text); r.mu.Unlock() }
		s.OnEnd = func(error) { close(r.ended) }
		s.OnExited = func(int) {}
	})
	r.sess = s
	return r, err
}

func framesOf(t *testing.T, s *Session, th int) []Frame {
	t.Helper()
	var fr []Frame
	done := make(chan struct{})
	s.Stack(th, func(f []Frame) { fr = f; close(done) })
	<-done
	return fr
}

func varsOf(t *testing.T, s *Session, frame int) map[string]string {
	t.Helper()
	m := map[string]string{}
	done := make(chan struct{})
	s.Scopes(frame, func(sc []Scope) {
		if len(sc) == 0 {
			close(done)
			return
		}
		s.Variables(sc[0].VariablesReference, func(v []Var) {
			for _, x := range v {
				m[x.Name] = x.Value
			}
			close(done)
		})
	})
	<-done
	return m
}

// TestAttachGo attaches Delve to a running Go program.
func TestAttachGo(t *testing.T) {
	if os.Getenv("RADGIN_TEST_DBG") == "" {
		t.Skip()
	}
	needDlv(t)
	d := t.TempDir()
	f := filepath.Join(d, "main.go")
	os.WriteFile(f, []byte(`package main

import "time"

func work(n int) int {
	twice := n * 2
	return twice
}

func main() {
	for i := 0; ; i++ {
		work(i)
		time.Sleep(50 * time.Millisecond)
	}
}
`), 0o644)
	exe := filepath.Join(d, "loop.exe")
	b := exec.Command("go", "build", "-gcflags=all=-N -l", "-o", exe, f)
	b.Dir = d
	if out, err := b.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	c := exec.Command(exe)
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	gone := make(chan struct{})
	go func() { c.Wait(); close(gone) }()
	t.Cleanup(func() { c.Process.Kill() })

	s, err := startAttachReady(c.Process.Pid, "go", f, 7)
	if err != nil {
		t.Fatal(err)
	}
	var th int
	select {
	case th = <-s.stops:
	case <-time.After(40 * time.Second):
		t.Fatalf("no stop at the breakpoint; output %q", s.out())
	}
	fr := framesOf(t, s.sess, th)
	if len(fr) == 0 || fr[0].Line != 7 {
		t.Fatalf("stopped at %+v", fr)
	}
	if v := varsOf(t, s.sess, fr[0].ID); v["twice"] == "" {
		t.Fatalf("locals %v", v)
	}
	s.sess.Step("continue", th)
	s.sess.Stop()
	select {
	case <-s.ended:
	case <-time.After(20 * time.Second):
		t.Fatal("session did not end")
	}
	select {
	case <-gone:
		t.Fatal("the program was killed by Stop; it should go on")
	case <-time.After(1500 * time.Millisecond):
	}
}
