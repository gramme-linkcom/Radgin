package dap

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// debugOnce runs file with a breakpoint at line bp and checks that it stops
// there, that a local can be read, and that the program finishes.
func debugOnce(t *testing.T, file, python string, bp int, local string) {
	s, err := startDebugReady(file, python, bp)
	if err != nil {
		t.Fatal(err)
	}
	defer s.sess.Stop()
	select {
	case st := <-s.stops:
		var frames []Frame
		done := make(chan struct{})
		s.sess.Stack(st, func(f []Frame) { frames = f; close(done) })
		<-done
		if len(frames) == 0 || frames[0].Line != bp {
			t.Fatalf("stopped at %+v", frames)
		}
		var vars []Var
		done = make(chan struct{})
		s.sess.Scopes(frames[0].ID, func(sc []Scope) {
			if len(sc) == 0 {
				close(done)
				return
			}
			s.sess.Variables(sc[0].VariablesReference, func(v []Var) { vars = v; close(done) })
		})
		<-done
		found := false
		for _, v := range vars {
			if v.Name == local {
				found = true
			}
		}
		if !found {
			t.Fatalf("no %s in %+v", local, vars)
		}
		s.sess.Step("continue", st)
	case <-time.After(60 * time.Second):
		t.Fatalf("did not stop; output %q", s.out())
	}
	select {
	case <-s.ended:
	case <-time.After(30 * time.Second):
		t.Fatalf("did not end; output %q", s.out())
	}
	if !strings.Contains(s.out(), "result 42") {
		t.Fatalf("output %q", s.out())
	}
}

type readySess struct {
	sess  *Session
	stops chan int
	ended chan struct{}
	mu    sync.Mutex
	buf   strings.Builder
}

func (r *readySess) out() string { r.mu.Lock(); defer r.mu.Unlock(); return r.buf.String() }

func startDebugReady(file, python string, bp int) (*readySess, error) {
	r := &readySess{stops: make(chan int, 4), ended: make(chan struct{})}
	var once sync.Once
	s, err := Start(file, python, map[string][]int{file: {bp}}, func(s *Session) {
		s.OnStopped = func(th int, reason, text string) { r.stops <- th }
		s.OnOutput = func(cat, text string) { r.mu.Lock(); r.buf.WriteString(text); r.mu.Unlock() }
		s.OnEnd = func(error) { once.Do(func() { close(r.ended) }) }
		s.OnExited = func(int) {}
	})
	r.sess = s
	return r, err
}

func TestDebugPython(t *testing.T) {
	py := os.Getenv("RADGIN_TEST_PY")
	if py == "" {
		t.Skip("RADGIN_TEST_PY not set")
	}
	f := filepath.Join(t.TempDir(), "a.py")
	os.WriteFile(f, []byte("x = 40\ny = x + 2\nprint('result', y)\n"), 0o644)
	debugOnce(t, f, py, 3, "y")
}

func TestDebugGo(t *testing.T) {
	if os.Getenv("RADGIN_TEST_DBG") == "" {
		t.Skip()
	}
	d := t.TempDir()
	f := filepath.Join(d, "main.go")
	os.WriteFile(f, []byte("package main\n\nimport \"fmt\"\n\nfunc main() {\n\tx := 40\n\ty := x + 2\n\tfmt.Println(\"result\", y)\n}\n"), 0o644)
	debugOnce(t, f, "", 8, "y")
}

func TestDebugCpp(t *testing.T) {
	if os.Getenv("RADGIN_TEST_DBG") == "" {
		t.Skip()
	}
	f := filepath.Join(t.TempDir(), "a.cpp")
	os.WriteFile(f, []byte("#include <cstdio>\nint main() {\n  int x = 40;\n  int y = x + 2;\n  std::printf(\"result %d\\n\", y);\n  return 0;\n}\n"), 0o644)
	debugOnce(t, f, "", 5, "y")
}
