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
	return startDebugReadyWith(file, python, bp, Options{})
}

func startDebugReadyWith(file, python string, bp int, opt Options) (*readySess, error) {
	r := &readySess{stops: make(chan int, 4), ended: make(chan struct{})}
	var once sync.Once
	s, err := StartWith(file, python, map[string][]int{file: {bp}}, opt, func(s *Session) {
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

func TestOptionsApply(t *testing.T) {
	l := map[string]any{"cwd": "/a"}
	Options{Args: []string{"x", "y z"}, Cwd: "/b", Env: map[string]string{"K": "v"}}.apply(l)
	if l["cwd"] != "/b" || len(l["args"].([]string)) != 2 || l["env"].(map[string]string)["K"] != "v" {
		t.Errorf("%v", l)
	}
	l = map[string]any{"cwd": "/a"}
	Options{}.apply(l)
	if l["cwd"] != "/a" || l["args"] != nil || l["env"] != nil {
		t.Errorf("empty options changed the request: %v", l)
	}
	// what the in-process adapters read after the JSON round trip
	if got := argStrings([]any{"a", 1, "b"}); len(got) != 2 || got[1] != "b" {
		t.Errorf("args %v", got)
	}
	if got := envPairs(map[string]any{"B": "2", "A": "1", "C": 3}); len(got) != 2 || got[0] != "A=1" {
		t.Errorf("env %v", got)
	}
}

// runWithOptions debugs file to its end with the options and returns what it printed.
func runWithOptions(t *testing.T, file string, bp int, opt Options) string {
	t.Helper()
	s, err := startDebugReadyWith(file, "", bp, opt)
	if err != nil {
		t.Fatal(err)
	}
	defer s.sess.Stop()
	select {
	case th := <-s.stops:
		s.sess.Step("continue", th)
	case <-time.After(60 * time.Second):
		t.Fatalf("did not stop; output %q", s.out())
	}
	select {
	case <-s.ended:
	case <-time.After(30 * time.Second):
		t.Fatalf("did not end; output %q", s.out())
	}
	return s.out()
}

func TestDebugJavaOptions(t *testing.T) {
	if !HasJDB() {
		t.Skip("no JDK")
	}
	d := t.TempDir()
	work := filepath.Join(d, "work")
	os.MkdirAll(work, 0o755)
	f := filepath.Join(d, "Main.java")
	os.WriteFile(f, []byte(`public class Main {
    public static void main(String[] a) {
        String cwd = new java.io.File(".").getAbsoluteFile().getParentFile().getName();
        System.out.println("GOT " + String.join("|", a) + " " + System.getenv("RADGIN_T") + " " + cwd);
    }
}
`), 0o644)
	out := runWithOptions(t, f, 4, Options{Args: []string{"one", "two words"}, Cwd: work, Env: map[string]string{"RADGIN_T": "yes"}})
	if !strings.Contains(out, "GOT one|two words yes work") {
		t.Fatalf("output %q", out)
	}
}

func TestDebugCppOptions(t *testing.T) {
	if os.Getenv("RADGIN_TEST_DBG") == "" {
		t.Skip()
	}
	d := t.TempDir()
	work := filepath.Join(d, "work")
	os.MkdirAll(work, 0o755)
	f := filepath.Join(d, "a.cpp")
	os.WriteFile(f, []byte(`#include <cstdio>
#include <cstdlib>
int main(int argc, char** argv) {
  const char* e = std::getenv("RADGIN_T");
  std::printf("GOT %d %s %s\n", argc, argc > 2 ? argv[2] : "-", e ? e : "none");
  return 0;
}
`), 0o644)
	out := runWithOptions(t, f, 5, Options{Args: []string{"one", "two words"}, Cwd: work, Env: map[string]string{"RADGIN_T": "yes"}})
	if !strings.Contains(out, "GOT 3 two words yes") {
		t.Fatalf("output %q", out)
	}
}
