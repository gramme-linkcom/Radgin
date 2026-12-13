package dap

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"radgin/core"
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
	needDlv(t)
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

// stopsOf runs file with a breakpoint on line bp that carries spec, continues
// at every stop, and tells how often it stopped and what was printed.
func stopsOf(t *testing.T, file string, bp int, spec core.BPSpec, opt Options) (int, string) {
	t.Helper()
	if opt.BP == nil {
		opt.BP = map[string]map[int]core.BPSpec{}
	}
	opt.BP[file] = map[int]core.BPSpec{bp: spec}
	s, err := startDebugReadyWith(file, "", bp, opt)
	if err != nil {
		t.Fatal(err)
	}
	defer s.sess.Stop()
	n := 0
	for {
		select {
		case th := <-s.stops:
			n++
			if n > 20 {
				t.Fatalf("stopped too often; output %q", s.out())
			}
			s.sess.Step("continue", th)
		case <-s.ended:
			return n, s.out()
		case <-time.After(60 * time.Second):
			t.Fatalf("hung after %d stops; output %q", n, s.out())
		}
	}
}

func TestDebugCppConditions(t *testing.T) {
	if os.Getenv("RADGIN_TEST_DBG") == "" {
		t.Skip()
	}
	f := filepath.Join(t.TempDir(), "a.cpp")
	os.WriteFile(f, []byte(`#include <cstdio>
int main() {
  int s = 0;
  for (int i = 0; i < 6; i++) {
    s += i;
  }
  std::printf("S %d\n", s);
  return 0;
}
`), 0o644)
	if n, out := stopsOf(t, f, 5, core.BPSpec{}, Options{}); n != 6 || !strings.Contains(out, "S 15") {
		t.Errorf("plain: %d stops, output %q", n, out)
	}
	if n, _ := stopsOf(t, f, 5, core.BPSpec{Cond: "i == 3"}, Options{}); n != 1 {
		t.Errorf("condition i == 3: %d stops, want 1", n)
	}
	if n, _ := stopsOf(t, f, 5, core.BPSpec{Hit: "4"}, Options{}); n != 3 {
		t.Errorf("hit count 4: %d stops, want 3 (the 4th, 5th and 6th hit)", n)
	}
	n, out := stopsOf(t, f, 5, core.BPSpec{Log: "i = {i}, s = {s}"}, Options{})
	if n != 0 {
		t.Errorf("logpoint stopped %d times", n)
	}
	for _, want := range []string{"i = 0, s = 0", "i = 5, s = 10", "S 15"} {
		if !strings.Contains(out, want) {
			t.Errorf("logpoint output missing %q: %q", want, out)
		}
	}
	// a breakpoint on a function
	s, err := startDebugReadyWith(f, "", 8, Options{Funcs: []string{"main"}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.sess.Stop()
	select {
	case <-s.stops:
	case <-time.After(60 * time.Second):
		t.Fatalf("function breakpoint did not stop; output %q", s.out())
	}
}

func TestDebugJavaConditions(t *testing.T) {
	if !HasJDB() {
		t.Skip("no JDK")
	}
	f := filepath.Join(t.TempDir(), "Main.java")
	os.WriteFile(f, []byte(`public class Main {
    public static void main(String[] a) {
        int s = 0;
        for (int i = 0; i < 6; i++) {
            s += i;
        }
        System.out.println("S " + s);
    }
}
`), 0o644)
	if n, out := stopsOf(t, f, 5, core.BPSpec{}, Options{}); n != 6 || !strings.Contains(out, "S 15") {
		t.Errorf("plain: %d stops, output %q", n, out)
	}
	if n, _ := stopsOf(t, f, 5, core.BPSpec{Cond: "i == 3"}, Options{}); n != 1 {
		t.Errorf("condition i == 3: %d stops, want 1", n)
	}
	if n, _ := stopsOf(t, f, 5, core.BPSpec{Hit: "4"}, Options{}); n != 3 {
		t.Errorf("hit count 4: %d stops, want 3", n)
	}
	if n, _ := stopsOf(t, f, 5, core.BPSpec{Cond: "i > 1", Hit: "2"}, Options{}); n != 3 {
		t.Errorf("condition and hit count: %d stops, want 3 (i = 3, 4, 5)", n)
	}
	n, out := stopsOf(t, f, 5, core.BPSpec{Log: "i = {i}, s = {s}"}, Options{})
	if n != 0 {
		t.Errorf("logpoint stopped %d times", n)
	}
	for _, want := range []string{"i = 0, s = 0", "i = 5, s = 10", "S 15"} {
		if !strings.Contains(out, want) {
			t.Errorf("logpoint output missing %q: %q", want, out)
		}
	}
}

// TestDebugCppException: with "stop on exceptions" gdb stops where the
// program throws, even though the exception is caught right away.
func TestDebugCppException(t *testing.T) {
	if os.Getenv("RADGIN_TEST_DBG") == "" {
		t.Skip()
	}
	f := filepath.Join(t.TempDir(), "t.cpp")
	os.WriteFile(f, []byte(`#include <cstdio>
#include <stdexcept>
void boom(int n) {
  if (n > 1) throw std::runtime_error("bad");
}
int main() {
  try {
    boom(2);
  } catch (const std::exception&) {
    std::printf("caught\n");
  }
  return 0;
}
`), 0o644)
	run := func(exc bool) (stops int, reason string, frames []Frame, out string) {
		var mu sync.Mutex
		var buf strings.Builder
		stopCh := make(chan struct {
			th  int
			why string
		}, 8)
		ended := make(chan struct{})
		var once sync.Once
		s, err := StartWith(f, "", nil, Options{Exceptions: exc}, func(s *Session) {
			s.OnStopped = func(th int, why, text string) {
				stopCh <- struct {
					th  int
					why string
				}{th, why}
			}
			s.OnOutput = func(cat, text string) { mu.Lock(); buf.WriteString(text); mu.Unlock() }
			s.OnEnd = func(error) { once.Do(func() { close(ended) }) }
			s.OnExited = func(int) {}
		})
		if err != nil {
			t.Fatal(err)
		}
		defer s.Stop()
		for {
			select {
			case st := <-stopCh:
				stops++
				if stops == 1 {
					reason = st.why
					frames = framesOf(t, s, st.th)
				}
				s.Step("continue", st.th)
			case <-ended:
				mu.Lock()
				defer mu.Unlock()
				return stops, reason, frames, buf.String()
			case <-time.After(60 * time.Second):
				t.Fatal("hung")
			}
		}
	}
	if n, _, _, out := run(false); n != 0 || !strings.Contains(out, "caught") {
		t.Errorf("without the setting: %d stops, output %q", n, out)
	}
	n, why, fr, out := run(true)
	if n != 1 || why != "exception" {
		t.Errorf("with the setting: %d stops, reason %q, want 1 stop (exception)", n, why)
	}
	found := false
	for _, x := range fr {
		if x.Name == "boom" {
			found = true
		}
	}
	if !found {
		t.Errorf("the stack does not show boom: %+v", fr)
	}
	if !strings.Contains(out, "caught") {
		t.Errorf("program did not go on after the stop: %q", out)
	}
}

// TestDebugGoConditions: Delve takes conditions, hit counts and log messages
// itself; this checks that what Radgin sends is understood.
func TestDebugGoConditions(t *testing.T) {
	if os.Getenv("RADGIN_TEST_DBG") == "" {
		t.Skip()
	}
	needDlv(t)
	f := filepath.Join(t.TempDir(), "main.go")
	os.WriteFile(f, []byte(`package main

import "fmt"

func main() {
	s := 0
	for i := 0; i < 6; i++ {
		s += i
	}
	fmt.Println("S", s)
}
`), 0o644)
	if n, out := stopsOf(t, f, 8, core.BPSpec{}, Options{}); n != 6 || !strings.Contains(out, "S 15") {
		t.Errorf("plain: %d stops, output %q", n, out)
	}
	if n, _ := stopsOf(t, f, 8, core.BPSpec{Cond: "i == 3"}, Options{}); n != 1 {
		t.Errorf("condition i == 3: %d stops, want 1", n)
	}
	if n, _ := stopsOf(t, f, 8, core.BPSpec{Hit: "4"}, Options{}); n != 3 {
		t.Errorf("hit count 4: %d stops, want 3", n)
	}
	n, out := stopsOf(t, f, 8, core.BPSpec{Log: "i = {i}, s = {s}"}, Options{})
	if n != 0 {
		t.Errorf("logpoint stopped %d times", n)
	}
	for _, want := range []string{"i = 0, s = 0", "i = 5, s = 10"} {
		if !strings.Contains(out, want) {
			t.Errorf("logpoint output missing %q: %q", want, out)
		}
	}
}

// needDlv skips a test that needs Delve when it is not installed.
func needDlv(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("dlv"); err != nil {
		t.Skip("dlv is not installed")
	}
}
