package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// lintHelper is the test binary run as a checker (see TestMain).
func lintHelper(mode string) {
	switch mode {
	case "warn":
		b, _ := io.ReadAll(os.Stdin)
		fmt.Printf("-:2:3: warning: saw %d bytes\n", len(b))
		os.Exit(1)
	case "args":
		wd, _ := os.Getwd()
		fmt.Printf("-:1:1: warning: %s | %s\n", strings.Join(os.Args[1:], " "), wd)
	case "fail":
		fmt.Println("boom: unknown option --frobnicate")
		os.Exit(2)
	case "quiet-fail":
		os.Exit(1)
	case "sleep":
		time.Sleep(30 * time.Second)
	}
	os.Exit(0)
}

func builtin(name string) *LintTool {
	for _, t := range builtinLintTools {
		if t.Name == name {
			return t
		}
	}
	panic(name)
}

func TestLintParse(t *testing.T) {
	type want struct {
		line, col int
		sev, msg  string
	}
	user := &LintTool{Pattern: `^(?P<file>.+?)\((?P<line>\d+),(?P<col>\d+)\): (?P<sev>error|warning) (?P<msg>.+)$`}
	cases := []struct {
		name  string
		tool  *LintTool
		file  string
		stdin bool
		src   string
		out   string
		want  []want
	}{
		{"ruff", builtin("Ruff"), `C:\work\a.py`, true, "", `C:\work\a.py:1:8: F401 [*] ` + "`os`" + ` imported but unused
a.py:3:5: F841 Local variable ` + "`x`" + ` is assigned to but never used
C:\work\a.py:5:1: SyntaxError: Expected an indented block after function definition
C:\work\a.py:6:2: invalid-syntax: Expected an expression
Found 4 errors.
`, []want{
			{1, 8, "warning", "F401 `os` imported but unused"},
			{3, 5, "warning", "F841 Local variable `x` is assigned to but never used"},
			{5, 1, "error", "SyntaxError: Expected an indented block after function definition"},
			{6, 2, "error", "invalid-syntax: Expected an expression"},
		}},
		{"gofmt counts bytes", builtin("gofmt"), `C:\w\m.go`, true, "package main\n\nfunc main() {\n\ts := \"あいう\"; y(\n}\n",
			"<standard input>:4:21: expected operand, found '}'\n", []want{{4, 15, "error", "expected operand, found '}'"}}},
		{"go build keeps this file's", builtin("go build"), `C:\w\b.go`, false, "package main\n",
			"# command-line-arguments\n.\\b.go:5:2: \"os\" imported and not used\n.\\other.go:3:1: undefined: z\n", []want{{5, 2, "error", `"os" imported and not used`}}},
		{"go vet", builtin("go build"), `C:\w\b_test.go`, false, "",
			"# m\n# [m]\nvet.exe: .\\b_test.go:10:17: cannot use 3 (untyped int constant) as string value\n", []want{{10, 17, "error", "cannot use 3 (untyped int constant) as string value"}}},
		{"rustc", builtin("rustc"), `C:\w\main.rs`, true, "",
			"<anon>:2:5: error[E0425]: cannot find value `x` in this scope\n<anon>:3:9: warning: unused variable: `y`\nerror: aborting due to 1 previous error; 1 warning emitted\n",
			[]want{{2, 5, "error", "cannot find value `x` in this scope"}, {3, 9, "warning", "unused variable: `y`"}}},
		{"cargo", builtin("cargo check"), `C:\p\src\main.rs`, false, "",
			"src/main.rs:2:9: warning: unused variable: `x`\nsrc/lib.rs:1:1: error: expected item\nwarning: `p` (bin \"p\") generated 1 warning\n",
			[]want{{2, 9, "warning", "unused variable: `x`"}}},
		{"g++", builtin("g++"), `C:\w\a.cpp`, true, "", `In file included from <stdin>:1:
./mylib.h:3:5: error: 'foo' was not declared in this scope
<stdin>: In function 'int main()':
<stdin>:3:28: error: 'y' was not declared in this scope
<stdin>:3:17: warning: unused variable 'x' [-Wunused-variable]
<stdin>:10:5:   required from here
<stdin>:4:1: note: declared here
`, []want{{3, 28, "error", "'y' was not declared in this scope"}, {3, 17, "warning", "unused variable 'x' [-Wunused-variable]"}}},
		{"shellcheck", builtin("ShellCheck"), `C:\w\a.sh`, true, "",
			"-:3:6: warning: Double quote to prevent globbing and word splitting. [SC2086]\n-:5:1: error: Couldn't parse this function. [SC1073]\n-:7:1: note: Use $(...) notation. [SC2006]\n",
			[]want{{3, 6, "warning", "Double quote to prevent globbing and word splitting. [SC2086]"}, {5, 1, "error", "Couldn't parse this function. [SC1073]"}}},
		{"oxlint", builtin("oxlint"), `C:\w\a.js`, false, "",
			"a.js:2:5: Variable 'unused' is declared but never used. [Warning/eslint(no-unused-vars)]\na.js:4:1: Expected a semicolon [Error]\n2 problems\n",
			[]want{{2, 5, "warning", "Variable 'unused' is declared but never used. [eslint(no-unused-vars)]"}, {4, 1, "error", "Expected a semicolon"}}},
		{"deno", builtin("deno lint"), `C:\t\a.ts`, true, "", "file:///C:/t/$deno$stdin.mts: line 2, col 5 - `unused` is never used (no-unused-vars)\n" + `Error linting: C:\t\$deno$stdin.js
   SyntaxError: Expected ',', got ';'
  |
1 | let x = (1;
  |           ~
    at file:///C:/t/$deno$stdin.js:1:11
Checked 1 file
`, []want{{2, 5, "warning", "`unused` is never used (no-unused-vars)"}, {1, 11, "error", "SyntaxError: Expected ',', got ';'"}}},
		{"node", builtin("node"), `C:\t\a.js`, false, "", `C:\t\a.js:3
console.log(x)
             ^

SyntaxError: missing ) after argument list
    at wrapSafe (node:internal/modules/cjs/loader:1486:18)

Node.js v22.14.0
`, []want{{3, 14, "error", "SyntaxError: missing ) after argument list"}}},
		{"python", builtin("Python"), `C:\t\a.py`, true, "",
			"<stdin>:2:9: error: invalid syntax\n<stdin>:3: warning: invalid escape sequence '\\d'\n",
			[]want{{2, 9, "error", "invalid syntax"}, {3, 0, "warning", "invalid escape sequence '\\d'"}}},
		{"pattern of the settings", user, `C:\t\a.cs`, false, "",
			"a.cs(3,5): error CS0103: The name 'x' does not exist\nb.cs(1,1): error CS1002: ; expected\n",
			[]want{{3, 5, "error", "CS0103: The name 'x' does not exist"}}},
	}
	for _, c := range cases {
		ds, matched := c.tool.parse(c.out, c.file, c.stdin, c.src)
		if !matched {
			t.Errorf("%s: nothing matched", c.name)
		}
		var got []want
		for _, d := range ds {
			got = append(got, want{d.Line, d.Col, d.Severity, d.Message})
		}
		if fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%s:\n got %v\nwant %v", c.name, got, c.want)
		}
	}
}

func testEngine(tools ...LintTool) *Engine {
	s := defaultSettings()
	s.LintTools = tools
	return &Engine{settings: s}
}

func TestLintPlansFromTheSettings(t *testing.T) {
	self, _ := os.Executable()
	a := testEngine(LintTool{Name: "mine", Ext: []string{"py"}, Cmd: self}, LintTool{Ext: []string{".sh"}, Cmd: ""})
	ps := a.LintPlans(`C:\x\a.PY`)
	if len(ps) != 1 || ps[0].Name != "mine" {
		t.Fatalf("an entry for .py replaces the built-in checkers: %+v", ps)
	}
	if ps := a.LintPlans(`C:\x\a.sh`); len(ps) != 0 {
		t.Fatalf("an empty cmd turns the built-in checkers off: %+v", ps)
	}
	if ps := a.LintPlans(`C:\x\a.zzz`); len(ps) != 0 {
		t.Fatalf("nothing checks .zzz: %+v", ps)
	}
	if err := CheckLintTools([]LintTool{{Cmd: "x"}}); err == nil {
		t.Fatal("an entry without ext should be refused")
	}
	if err := CheckLintTools([]LintTool{{Ext: []string{"x"}, Pattern: "("}}); err == nil {
		t.Fatal("a broken pattern should be refused")
	}
}

func TestLintRun(t *testing.T) {
	self, _ := os.Executable()
	dir := t.TempDir()
	file := filepath.Join(dir, "a.lua")
	a := testEngine(LintTool{Name: "fake", Ext: []string{"lua"}, Cmd: self, Stdin: true, Args: []string{"${file}", "${dir}"}})
	plan := func() *LintRun {
		ps := a.LintPlans(file)
		if len(ps) != 1 {
			t.Fatalf("plans: %+v", ps)
		}
		return ps[0]
	}

	t.Setenv("RADGIN_LINT_HELPER", "warn")
	ds, err := plan().Run(context.Background(), "local x = 1\n")
	if err != nil || len(ds) != 1 || ds[0].Line != 2 || ds[0].Col != 3 || ds[0].Message != "saw 12 bytes" {
		t.Fatalf("the text goes on standard input: %+v %v", ds, err)
	}

	t.Setenv("RADGIN_LINT_HELPER", "args")
	ds, err = plan().Run(context.Background(), "")
	if want := file + " " + dir + " | " + dir; err != nil || len(ds) != 1 || ds[0].Message != want {
		t.Fatalf("${file}, ${dir} and the folder it runs in:\n got %+v %v\nwant %q", ds, err, want)
	}

	t.Setenv("RADGIN_LINT_HELPER", "fail")
	_, err = plan().Run(context.Background(), "")
	var le *LintError
	if !errors.As(err, &le) || le.Output != "boom: unknown option --frobnicate" {
		t.Fatalf("a checker that fails says why: %v", err)
	}

	t.Setenv("RADGIN_LINT_HELPER", "quiet-fail")
	if ds, err = plan().Run(context.Background(), ""); err != nil || len(ds) != 0 {
		t.Fatalf("exiting 1 without a word is no problem: %+v %v", ds, err)
	}

	t.Setenv("RADGIN_LINT_HELPER", "sleep")
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, cancel)
	start := time.Now()
	if _, err = plan().Run(ctx, ""); !errors.Is(err, context.Canceled) || time.Since(start) > 10*time.Second {
		t.Fatalf("cancelling stops it: %v after %v", err, time.Since(start))
	}

	gone := testEngine(LintTool{Ext: []string{"lua"}, Cmd: filepath.Join(dir, "no-such-checker.exe")})
	if ps := gone.LintPlans(file); len(ps) != 0 {
		t.Fatalf("a program that is not there is skipped: %+v", ps)
	}
}

// The checkers installed here, on real code (skipped where missing).
func TestLintInstalledCheckers(t *testing.T) {
	a := testEngine()
	dir := t.TempDir()
	run := func(t *testing.T, name, file, src string) []Diagnostic {
		t.Helper()
		path := filepath.Join(dir, file)
		os.WriteFile(path, []byte(src), 0o644)
		for _, tool := range builtinLintTools {
			if tool.Name != name {
				continue
			}
			r, ok := tool.prepare(a, path)
			if !ok {
				continue
			}
			ds, err := r.Run(context.Background(), src)
			if errors.Is(err, ErrLintMissing) {
				continue // the Store's python stand-in ...: the next of the group
			}
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			return ds
		}
		for _, p := range a.LintPlans(path) {
			if p.Name == name {
				t.Fatalf("%s is still chosen after it turned out missing", name)
			}
		}
		t.Skipf("%s is not installed", name)
		return nil
	}
	t.Run("gofmt", func(t *testing.T) {
		ds := run(t, "gofmt", "a.go", "package main\n\nfunc main() {\n\tx := (1\n}\n")
		if len(ds) == 0 || ds[0].Line != 4 || ds[0].Severity != "error" {
			t.Fatalf("%+v", ds)
		}
	})
	t.Run("go build", func(t *testing.T) {
		ds := run(t, "go build", "b.go", "package main\n\nimport \"os\"\n\nfunc main() {\n\ts := \"あ\"; y()\n}\n")
		// the column of y counts characters, not the bytes of あ
		if len(ds) != 3 || ds[0].Line != 3 || ds[2].Line != 6 || ds[2].Col != 12 {
			t.Fatalf("%+v", ds)
		}
	})
	t.Run("g++", func(t *testing.T) {
		if _, err := exec.LookPath(a.cfg().Compiler); err != nil {
			t.Skip("no compiler")
		}
		ds := run(t, "g++", "c.cpp", "int main() {\n  int x;\n  return y;\n}\n")
		found := false
		for _, d := range ds {
			found = found || d.Line == 3 && d.Severity == "error"
		}
		if !found {
			t.Fatalf("%+v", ds)
		}
	})
	t.Run("deno", func(t *testing.T) {
		ds := run(t, "deno lint", "f.ts", "let x = (1;\n")
		if len(ds) != 1 || ds[0].Line != 1 || ds[0].Col != 11 || ds[0].Severity != "error" {
			t.Fatalf("%+v", ds)
		}
	})
	t.Run("node", func(t *testing.T) {
		ds := run(t, "node", "d.js", "let x = 1;\nfoo(\nconsole.log(x)\n")
		if len(ds) != 1 || ds[0].Line != 3 || ds[0].Severity != "error" {
			t.Fatalf("%+v", ds)
		}
	})
	t.Run("javac", func(t *testing.T) {
		// the file is called Foo.java while the class is Main: no mistake here
		syn := "import java.util.*;\npublic class Main {\n\tpublic static void main(String[] a) {\n\t\tint x = 1\n\t}\n}\n"
		ds := run(t, "javac", "Foo.java", syn)
		if len(ds) != 1 || ds[0].Line != 4 || ds[0].Severity != "error" || ds[0].Col != 12 {
			t.Fatalf("a syntax error: %+v", ds)
		}
		// the tabs and the あ before the mistake must not shift its column
		typ := "public class Main {\n\tpublic static void main(String[] a) {\n\t\tString s = \"あ\"; foo(s);\n\t}\n}\n"
		if ds = run(t, "javac", "Foo.java", typ); len(ds) != 1 || ds[0].Line != 3 || ds[0].Col != 19 {
			t.Fatalf("a type error: %+v", ds)
		}
		for _, d := range ds {
			if strings.Contains(d.Message, "should be declared in a file") {
				t.Fatalf("the file name is no mistake: %+v", d)
			}
		}
		if ds := run(t, "javac", "Ok.java", "public class Ok { void f() {} }\n"); len(ds) != 0 {
			t.Fatalf("clean code: %+v", ds)
		}
	})
	t.Run("python", func(t *testing.T) {
		ds := run(t, "Python", "e.py", "def f(:\n    pass\n")
		if len(ds) != 1 || ds[0].Line != 1 || ds[0].Severity != "error" {
			t.Fatalf("%+v", ds)
		}
	})
}

func TestLintJSON(t *testing.T) {
	cases := []struct {
		name, src string
		line, col int // 0: no mistake
	}{
		{"fine", "{\"a\": [1, 2, {\"b\": null}], \"c\": \"あ\"}", 0, 0},
		{"empty", "  \n", 0, 0},
		{"comments and trailing commas (JSONC)", "{\n  // note\n  \"a\": 1, /* x */\n  \"b\": [1, 2,],\n}\n", 0, 0},
		{"a slash inside a string is no comment", "{\"u\": \"http://x/*y*/\"}", 0, 0},
		{"a missing comma", "{\n  \"a\": 1\n  \"b\": 2\n}\n", 3, 3},
		{"an unclosed object (the last character)", "{\"a\": 1,\n \"b\": 2\n", 2, 8},
		{"single quotes", "{'a': 1}", 1, 2},
		{"text after the value", "{\"a\": 1} x", 1, 10},
		{"the column counts characters", "{\"あい\": tru}", 1, 11},
	}
	for _, c := range cases {
		ds := lintJSON(c.src)
		if c.line == 0 {
			if len(ds) != 0 {
				t.Errorf("%s: %+v", c.name, ds)
			}
			continue
		}
		if len(ds) != 1 || ds[0].Line != c.line || ds[0].Col != c.col || ds[0].Severity != "error" {
			t.Errorf("%s: got %+v, want %d:%d", c.name, ds, c.line, c.col)
		}
	}
	a := testEngine()
	ps := a.LintPlans(filepath.Join(t.TempDir(), "x.json"))
	if len(ps) != 1 || ps[0].Name != "JSON" || !ps[0].Stdin {
		t.Fatalf("a .json file gets the JSON check, which reads the text: %+v", ps)
	}
	if ds, err := ps[0].Run(context.Background(), "{"); err != nil || len(ds) != 1 {
		t.Fatalf("%+v %v", ds, err)
	}
	found := strings.Join(a.LintToolsFound(), ",")
	if !strings.Contains(found, "JSON") {
		t.Fatalf("it is listed as there: %s", found)
	}
}

func TestLintPythonSkipsTheStoreStandIn(t *testing.T) {
	dir := t.TempDir()
	stub := filepath.Join(dir, "Microsoft", "WindowsApps")
	real := filepath.Join(dir, "Python312")
	for _, d := range []string{stub, real} {
		os.MkdirAll(d, 0o755)
		os.WriteFile(filepath.Join(d, "python.exe"), nil, 0o755)
		os.WriteFile(filepath.Join(d, "python3"), nil, 0o755)
	}
	t.Setenv("PATH", stub+string(os.PathListSeparator)+real)
	a := testEngine()
	exe, launcher := a.pythonExe()
	if exe == "" || launcher || strings.Contains(strings.ToLower(exe), "windowsapps") || !strings.HasPrefix(exe, real) {
		t.Fatalf("the Store's stand-in comes first on PATH, the real one is meant: %q", exe)
	}
	// the Python chosen in the editor comes before PATH
	chosen := filepath.Join(dir, "venv", "python.exe")
	os.MkdirAll(filepath.Dir(chosen), 0o755)
	os.WriteFile(chosen, nil, 0o755)
	a.PythonHint = func() string { return chosen }
	if exe, _ := a.pythonExe(); exe != chosen {
		t.Fatalf("the chosen Python: %q", exe)
	}
	a.PythonHint = func() string { return filepath.Join(dir, "gone", "python.exe") }
	if exe, _ := a.pythonExe(); !strings.HasPrefix(exe, real) {
		t.Fatalf("a chosen Python that is gone falls back to PATH: %q", exe)
	}
}
