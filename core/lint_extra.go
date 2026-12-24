package core

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"unicode/utf8"
)

// ---------------------------------------------------------------- Java: javac
//
// javac cannot read the text from standard input, so it checks the saved
// file (the setup takes care to wait for the save, and to wait a little
// after it). Its messages are made English whatever the system language, so
// the pattern below can read them.

var (
	javacPattern = regexp.MustCompile(`(?m)^(?P<file>.+?\.java):(?P<line>\d+): (?P<sev>error|warning): (?P<msg>.+?)\r?\n.*\r?\n(?P<caret>[ \t]*)\^`)
	// not a mistake of the code: a file may have any name in the editor
	javacIgnore = regexp.MustCompile(`is public, should be declared in a file named`)
)

// javacPlan: javac on the file, the other classes found as sources from where
// its package starts (JavaSourceRoot), the class files going to a folder of
// ours (nothing is left next to the code).
func javacPlan(a *Engine, t *LintTool, path string) (*LintRun, bool) {
	exe := lookTool("javac")
	if exe == "" {
		return nil, false
	}
	out := filepath.Join(workDir(), "lint-java")
	os.MkdirAll(out, 0o755)
	// where the package starts is looked up at each check: the "package" line
	// is often written (or changed) after the file was opened. A source is
	// taken over a .class next to it, which may be stale or of another JDK.
	r := t.newRun(exe, nil, filepath.Dir(path), false, path)
	r.argsFor = func(string) []string {
		return []string{"-J-Duser.language=en", "-J-Duser.country=US", "-J-Dfile.encoding=UTF-8", "-encoding", "UTF-8",
			"-proc:none", "-implicit:none", "-Xlint:-options", "-Xmaxerrs", "200", "-Xprefer:source", "-sourcepath", JavaSourceRoot(path), "-d", out, path}
	}
	return r, true
}

// ---------------------------------------------------------------- JSON
//
// JSON is checked in the editor itself: nothing runs and nothing is kept.
// Comments and trailing commas are let through, since files such as
// tsconfig.json and .vscode/settings.json (JSONC) have them.

func jsonPlan(a *Engine, t *LintTool, path string) (*LintRun, bool) {
	return internalPlan(lintJSON)(a, t, path)
}

// internalPlan makes the plan of a checker that runs in the editor: fn
// reads the text and nothing else is started.
func internalPlan(fn func(string) []Diagnostic) func(*Engine, *LintTool, string) (*LintRun, bool) {
	return func(a *Engine, t *LintTool, path string) (*LintRun, bool) {
		r := t.newRun("", nil, filepath.Dir(path), true, path)
		r.fn = fn
		return r, true
	}
}

// lintJSON finds the first mistake in a JSON text.
func lintJSON(src string) []Diagnostic {
	if strings.TrimSpace(src) == "" {
		return []Diagnostic{}
	}
	b := blankJSONC([]byte(src))
	var v json.RawMessage
	err := json.Unmarshal(b, &v)
	if err == nil {
		return []Diagnostic{}
	}
	var se *json.SyntaxError
	if !errors.As(err, &se) {
		return []Diagnostic{}
	}
	line, col := lineColAt(src, int(se.Offset)) // the offset is just after the bad byte
	return []Diagnostic{{Line: line, Col: col, Severity: "error", Message: "JSON: " + se.Error()}}
}

// lineColAt: the 1-based line and column (in characters) of the byte before
// offset in s (the one the decoder stopped at).
func lineColAt(s string, offset int) (line, col int) {
	if offset > len(s) {
		offset = len(s)
	}
	if offset > 0 {
		offset--
	}
	line, col = 1, 1
	for i := 0; i < offset; {
		r, n := utf8.DecodeRuneInString(s[i:])
		i += n
		if r == '\n' {
			line, col = line+1, 1
		} else {
			col++
		}
	}
	return line, col
}

// blankJSONC replaces the comments and the commas before a closing bracket
// with spaces, so the text is JSON if it was JSONC, with every other byte
// where it was.
func blankJSONC(b []byte) []byte {
	out := append([]byte(nil), b...)
	inStr := false
	lastComma := -1 // a comma seen since the last token that is not blank
	for i := 0; i < len(out); i++ {
		c := out[i]
		if inStr {
			switch c {
			case '\\':
				i++
			case '"':
				inStr = false
			}
			continue
		}
		switch {
		case c == '"':
			inStr, lastComma = true, -1
		case c == '/' && i+1 < len(out) && out[i+1] == '/':
			for ; i < len(out) && out[i] != '\n'; i++ {
				out[i] = ' '
			}
			i--
		case c == '/' && i+1 < len(out) && out[i+1] == '*':
			j := i + 2
			for j+1 < len(out) && !(out[j] == '*' && out[j+1] == '/') {
				j++
			}
			end := min(j+2, len(out))
			for k := i; k < end; k++ {
				if out[k] != '\n' && out[k] != '\r' {
					out[k] = ' '
				}
			}
			i = end - 1
		case c == ',':
			lastComma = i
		case c == '}' || c == ']':
			if lastComma >= 0 {
				out[lastComma] = ' '
			}
			lastComma = -1
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
		default:
			lastComma = -1
		}
	}
	return out
}

// ---------------------------------------------------------------- Python itself
//
// With no Ruff, Python reads the text for its syntax. Which Python: the one
// chosen in the editor (the notebooks', the one that runs the file), else the
// first on PATH that is a real one: on Windows "python" is often the Store's
// stand-in, which does nothing (and the checker would be given up for good).

// pythonExe finds a Python to check with; viaLauncher says it is the py
// launcher, which wants -3.
func (a *Engine) pythonExe() (exe string, viaLauncher bool) {
	if a.PythonHint != nil {
		if p := a.PythonHint(); p != "" {
			if _, err := os.Stat(p); err == nil {
				return p, false
			}
		}
	}
	names := []string{"python3", "python"}
	if runtime.GOOS == "windows" {
		names = []string{"python.exe", "python3.exe"}
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" || strings.Contains(strings.ToLower(dir), `\windowsapps`) {
			continue
		}
		for _, n := range names {
			p := filepath.Join(dir, n)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p, false
			}
		}
	}
	if p := lookTool("py"); p != "" {
		return p, true
	}
	return "", false
}

func pythonPlan(a *Engine, t *LintTool, path string) (*LintRun, bool) {
	exe, launcher := a.pythonExe()
	if exe == "" {
		return nil, false
	}
	args := []string{"-c", pyCompile}
	if launcher {
		args = []string{"-3", "-c", pyCompile}
	}
	return t.newRun(exe, args, filepath.Dir(path), true, path), true
}

// PythonChoice is the Python the editor would use (the hint), "" if none.
func (a *Engine) PythonChoice() string {
	if a.PythonHint == nil {
		return ""
	}
	return a.PythonHint()
}

// StripJSONC makes JSON of a JSONC text (the .vscode/*.json files): the
// comments and the commas before a closing bracket become spaces.
func StripJSONC(b []byte) []byte { return blankJSONC(b) }
