package dap

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const javaSrc = `import java.util.*;

public class Main {
    static int sq(int x) {
        int y = x * x;
        return y;
    }

    public static void main(String[] args) {
        int a = 3;
        int[] arr = {1, 2, 3};
        String s = "日本語, ok";
        int b = sq(a);
        System.out.println("result " + (b + 33) + " " + s);
    }
}
`

func TestDebugJava(t *testing.T) {
	if !HasJDB() {
		t.Skip("no JDK")
	}
	f := filepath.Join(t.TempDir(), "Main.java")
	os.WriteFile(f, []byte(javaSrc), 0o644)
	debugOnce(t, f, "", 13, "arr")
}

// wait1 runs one asynchronous session call and waits for its answer.
func wait1[T any](t *testing.T, call func(func(T))) T {
	t.Helper()
	ch := make(chan T, 1)
	call(func(v T) { ch <- v })
	select {
	case v := <-ch:
		return v
	case <-time.After(30 * time.Second):
		t.Fatal("no answer")
	}
	var z T
	return z
}

func TestDebugJavaSteps(t *testing.T) {
	if !HasJDB() {
		t.Skip("no JDK")
	}
	f := filepath.Join(t.TempDir(), "Main.java")
	os.WriteFile(f, []byte(javaSrc), 0o644)
	s, err := startDebugReady(f, "", 13)
	if err != nil {
		t.Fatal(err)
	}
	defer s.sess.Stop()
	stop := func() int {
		select {
		case th := <-s.stops:
			return th
		case <-time.After(60 * time.Second):
			t.Fatalf("did not stop; output %q", s.out())
		}
		return 0
	}
	top := func(th int) []Frame { return wait1(t, func(fn func([]Frame)) { s.sess.Stack(th, fn) }) }
	th := stop()
	fr := top(th)
	if fr[0].Line != 13 || fr[0].Source.Path != f {
		t.Fatalf("frames %+v", fr)
	}
	// open the array
	sc := wait1(t, func(fn func([]Scope)) { s.sess.Scopes(fr[0].ID, fn) })
	vars := wait1(t, func(fn func([]Var)) { s.sess.Variables(sc[0].VariablesReference, fn) })
	var arr Var
	for _, v := range vars {
		if v.Name == "arr" {
			arr = v
		}
		if v.Name == "s" && !strings.Contains(v.Value, "日本語, ok") {
			t.Fatalf("s = %q", v.Value)
		}
	}
	if arr.VariablesReference == 0 {
		t.Fatalf("arr can't be opened: %+v", vars)
	}
	items := wait1(t, func(fn func([]Var)) { s.sess.Variables(arr.VariablesReference, fn) })
	if len(items) != 3 || items[2].Name != "[2]" || items[2].Value != "3" {
		t.Fatalf("arr items %+v", items)
	}
	// evaluate
	type ev struct {
		res, err string
	}
	e := wait1(t, func(fn func(ev)) {
		s.sess.Evaluate("a + 1", fr[0].ID, "watch", func(r string, _ int, er string) { fn(ev{r, er}) })
	})
	if e.res != "4" {
		t.Fatalf("a + 1 = %+v", e)
	}
	e = wait1(t, func(fn func(ev)) {
		s.sess.Evaluate("zz", fr[0].ID, "watch", func(r string, _ int, er string) { fn(ev{r, er}) })
	})
	if e.err == "" {
		t.Fatalf("zz gave %+v", e)
	}
	// step into sq, look at main's frame, step out
	s.sess.Step("stepIn", th)
	th = stop()
	fr = top(th)
	if len(fr) < 2 || fr[0].Line != 5 || !strings.Contains(fr[0].Name, "sq") {
		t.Fatalf("after step in %+v", fr)
	}
	sc = wait1(t, func(fn func([]Scope)) { s.sess.Scopes(fr[1].ID, fn) })
	vars = wait1(t, func(fn func([]Var)) { s.sess.Variables(sc[0].VariablesReference, fn) })
	if !hasVar(vars, "a") {
		t.Fatalf("main's frame %+v", vars)
	}
	s.sess.Step("next", th)
	th = stop()
	if fr = top(th); fr[0].Line != 6 {
		t.Fatalf("after next %+v", fr)
	}
	s.sess.Step("stepOut", th)
	th = stop()
	if fr = top(th); fr[0].Line != 13 || !strings.Contains(fr[0].Name, "main") {
		t.Fatalf("after step out %+v", fr)
	}
	s.sess.Step("continue", th)
	select {
	case <-s.ended:
	case <-time.After(30 * time.Second):
		t.Fatalf("did not end; output %q", s.out())
	}
	if !strings.Contains(s.out(), "result 42 日本語, ok") {
		t.Fatalf("output %q", s.out())
	}
}

func hasVar(vs []Var, name string) bool {
	for _, v := range vs {
		if v.Name == name {
			return true
		}
	}
	return false
}

func TestJavaCompileError(t *testing.T) {
	if !HasJDB() {
		t.Skip("no JDK")
	}
	f := filepath.Join(t.TempDir(), "Main.java")
	os.WriteFile(f, []byte("public class Main { void f() { int x = ; } }\n"), 0o644)
	if _, err := startDebugReady(f, "", 1); err == nil || !strings.Contains(err.Error(), "コンパイルエラー") {
		t.Fatalf("err %v", err)
	}
}

func TestJavaParsers(t *testing.T) {
	got := splitTop(`"a, b", "c", d`)
	if len(got) != 3 || got[0] != `"a, b"` || got[2] != "d" {
		t.Fatalf("%q", got)
	}
	if jdbError([]string{"com.sun.tools.example.debug.expr.ParseException: Name unknown: zz", " zz = null"}) != "Name unknown: zz" {
		t.Fatal("ParseException")
	}
	if jdbPromptRe.FindString("main[1] > ") != "main[1] " {
		t.Fatal("prompt")
	}
	d := t.TempDir()
	f := filepath.Join(d, "A.java")
	os.WriteFile(f, []byte("// x\npackage a.b;\nclass A{}\n"), 0o644)
	if c := javaClass(f); c != "a.b.A" {
		t.Fatal(c)
	}
}

func TestDebugJavaPause(t *testing.T) {
	if !HasJDB() {
		t.Skip("no JDK")
	}
	f := filepath.Join(t.TempDir(), "Main.java")
	os.WriteFile(f, []byte("public class Main {\n    public static void main(String[] a) throws Exception {\n        long n = 0;\n        while (true) {\n            n++;\n            if (n % 100000000 == 0) Thread.sleep(1);\n        }\n    }\n}\n"), 0o644)
	s, err := startDebugReady(f, "", 1)
	if err != nil {
		t.Fatal(err)
	}
	defer s.sess.Stop()
	// on a slow machine the first pause can land while the JVM is still
	// starting (inside its own classes): go on and pause again
	var fr []Frame
	for try := 0; try < 10; try++ {
		time.Sleep(500 * time.Millisecond)
		s.sess.Request("pause", map[string]any{"threadId": 1}, nil)
		select {
		case th := <-s.stops:
			fr = wait1(t, func(fn func([]Frame)) { s.sess.Stack(th, fn) })
			if len(fr) > 0 && strings.Contains(fr[len(fr)-1].Name, "Main.main") {
				return
			}
			s.sess.Step("continue", th)
		case <-time.After(30 * time.Second):
			t.Fatal("did not pause")
		}
	}
	t.Fatalf("never paused in Main.main; last frames %+v", fr)
}
