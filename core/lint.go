package core

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"radgin/i18n"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// ---------------------------------------------------------------- external checkers
//
// Checkers that happen to be installed (Ruff, gofmt, ShellCheck ...) run for
// a moment on the file being edited, as g++ -fsyntax-only does for C++:
// nothing stays running between checks, so they cost no memory while idle.
// The settings can add entries to the table (LintTools).

// LintTool is one entry of the table.
type LintTool struct {
	Name     string   `json:"name,omitempty"`     // shown with its messages; default: Cmd
	Ext      []string `json:"ext"`                // the file extensions it checks, without the dot
	Cmd      string   `json:"cmd"`                // the program; "" turns the built-in checkers for Ext off
	Args     []string `json:"args,omitempty"`     // ${file} is the file's path, ${dir} its folder
	Stdin    bool     `json:"stdin,omitempty"`    // it reads the text on standard input, so it runs while typing; otherwise on the saved file
	Pattern  string   `json:"pattern,omitempty"`  // a regexp for one message, with the groups line, col, sev, msg (and file)
	Severity string   `json:"severity,omitempty"` // "error" or "warning" (the default), for messages that do not say
	Names    bool     `json:"names,omitempty"`    // it reports unused and undefined names, so the built-in warnings step aside

	// built-in checkers only
	internal      bool                                                       // it needs no program: it is always there
	pyFind        bool                                                       // the program is a Python found by Engine.pythonExe
	group         string                                                     // the first installed checker of a group runs
	plan          func(a *Engine, t *LintTool, path string) (*LintRun, bool) // how to run it on path
	patterns      []*regexp.Regexp
	sevOf         func(msg string) (sev, clean string) // the severity a message implies
	byteCols      bool                                 // its columns count bytes (Go)
	missingOnFail bool                                 // a failed run means it is not really installed (python)
	ignore        *regexp.Regexp                       // messages that are no mistake of the code
}

// LintRun is a checker ready to run on one file.
type LintRun struct {
	Name    string
	Stdin   bool // it reads the text, so it runs while typing (otherwise after a save)
	Names   bool // it reports unused and undefined names
	tool    *LintTool
	exe     string
	args    []string
	argsFor func(src string) []string     // arguments that depend on the text
	fn      func(src string) []Diagnostic // a check done here, with no program (exe is empty)
	dir     string
	file    string
	key     string
}

// Key tells one checker's marks from another's.
func (r *LintRun) Key() string { return r.key }

// ErrLintMissing: the checker is not really there (it could not be started,
// or it is the Microsoft Store's stand-in for python). It is skipped from
// now on, so choosing again gives the next one of its group.
var ErrLintMissing = errors.New("checker not installed")

// LintError is a checker that ran but failed (unknown options, a broken
// configuration ...); Output is the start of what it printed.
type LintError struct{ Name, Output string }

func (e *LintError) Error() string {
	return i18n.Tf("%s を実行できませんでした: %s", e.Name, e.Output)
}

const (
	lintOutMax  = 1 << 20
	lintTimeout = 2 * time.Minute // a first cargo check builds the dependencies
)

var (
	pyExt = []string{"py", "pyw", "pyi"}
	jsExt = []string{"js", "mjs", "cjs", "jsx", "ts", "mts", "cts", "tsx"}

	// file:line[:col]: [severity[code]:] message
	defaultLintPattern = regexp.MustCompile(`(?m)^(?P<file>.*?):(?P<line>\d+):(?:(?P<col>\d+):)?[ \t]*(?:(?P<sev>fatal error|error|warning|note|info|hint|help)(?:\[[\w-]+\])?:[ \t]*)?(?P<msg>.+?)\r?$`)
	// gcc says the severity; lines without one ("required from here") are not messages
	gccPattern = regexp.MustCompile(`(?m)^(?P<file>.*?):(?P<line>\d+):(?P<col>\d+): (?P<sev>fatal error|error|warning|note): (?P<msg>.+?)\r?$`)
)

// pyCompile checks the text the way Python reads it; compile runs nothing.
const pyCompile = `import sys, warnings
sys.stdout.reconfigure(encoding='utf-8')
src = sys.stdin.buffer.read()
with warnings.catch_warnings(record=True) as ws:
    warnings.simplefilter('always')
    try:
        compile(src, '<stdin>', 'exec', dont_inherit=True)
    except SyntaxError as e:
        print('<stdin>:%d:%d: error: %s' % (e.lineno or 1, e.offset or 1, e.msg))
    except ValueError as e:
        print('<stdin>:1:1: error: %s' % e)
for w in ws:
    print('<stdin>:%d: warning: %s' % (w.lineno, w.message))
`

// lintInternalMax is the largest text the editor's own checkers read.
const lintInternalMax = 2 << 20

// builtinLintTools: of each group, the first one installed runs.
var builtinLintTools = []*LintTool{
	// Python: Ruff, otherwise Python itself for the syntax
	{Name: "Ruff", Ext: pyExt, Cmd: "ruff", group: "py", Stdin: true, Names: true, sevOf: ruffSeverity,
		Args: []string{"check", "--output-format=concise", "--no-fix", "--quiet", "--stdin-filename", "${file}", "-"}},
	{Name: "Python", Ext: pyExt, group: "py", Stdin: true, missingOnFail: true, plan: pythonPlan, pyFind: true, Args: []string{"-c", pyCompile}},
	// Go: gofmt for the syntax while typing, go build for the rest after a save
	{Name: "gofmt", Ext: []string{"go"}, Cmd: "gofmt", group: "go-syntax", Stdin: true, Severity: "error", byteCols: true,
		Args: []string{"-e", "-l"}},
	{Name: "go build", Ext: []string{"go"}, Cmd: "go", group: "go", Severity: "error", byteCols: true, plan: goPlan},
	// Rust: cargo check in a Cargo project, otherwise rustc on the file alone
	{Name: "cargo check", Ext: []string{"rs"}, Cmd: "cargo", group: "rs", plan: cargoPlan},
	{Name: "rustc", Ext: []string{"rs"}, Cmd: "rustc", group: "rs", Stdin: true, plan: rustcPlan},
	// C and C++ in the general mode (the AtCoder mode has its own check)
	{Name: "g++", Ext: []string{"cpp", "cc", "cxx", "c"}, group: "cxx", Stdin: true, plan: cxxPlan,
		patterns: []*regexp.Regexp{gccPattern}},
	// JavaScript / TypeScript
	{Name: "oxlint", Ext: jsExt, Cmd: "oxlint", group: "js", Names: true, sevOf: oxlintSeverity,
		Args: []string{"--format=unix", "${file}"}},
	{Name: "deno lint", Ext: jsExt, Cmd: "deno", group: "js", Stdin: true, Names: true, plan: denoPlan, sevOf: syntaxErrorSeverity,
		patterns: []*regexp.Regexp{
			regexp.MustCompile(`(?m)^(?P<file>.+?): line (?P<line>\d+), col (?P<col>\d+) - (?P<msg>.+?)\r?$`),
			regexp.MustCompile(`(?m)^[ \t]*(?P<msg>SyntaxError: .+?)\r?\n(?:.*\r?\n){0,8}?[ \t]*at (?P<file>.+?):(?P<line>\d+):(?P<col>\d+)\r?$`),
		}},
	{Name: "node", Ext: []string{"js", "cjs", "mjs"}, Cmd: "node", group: "js", Severity: "error",
		Args: []string{"--check", "${file}"},
		patterns: []*regexp.Regexp{
			regexp.MustCompile(`(?m)^(?P<file>.+):(?P<line>\d+)\r?\n.*\r?\n(?P<caret>[ \t]*)\^.*\r?\n(?:[ \t]*\r?\n)?(?P<msg>\w*Error: .+?)\r?$`),
		}},
	// Java: javac on the saved file
	{Name: "javac", Ext: []string{"java"}, Cmd: "javac", group: "java", plan: javacPlan, patterns: []*regexp.Regexp{javacPattern}, ignore: javacIgnore},
	// JSON: checked in the editor, with no program
	{Name: "JSON", Ext: []string{"json"}, group: "json", Stdin: true, plan: jsonPlan, internal: true},
	// shell scripts: ShellCheck if it is installed, else the structure only
	{Name: "ShellCheck", Ext: []string{"sh", "bash"}, Cmd: "shellcheck", group: "sh", Stdin: true,
		Args: []string{"-f", "gcc", "-S", "warning", "-e", "SC2148", "-"}},
	{Name: "シェル構文", Ext: []string{"sh", "bash"}, group: "sh", Stdin: true, plan: internalPlan(lintShell), internal: true},
	// the rest are checked in the editor, with no program (lint_*.go)
	{Name: "TOML", Ext: []string{"toml"}, group: "toml", Stdin: true, plan: internalPlan(lintTOML), internal: true},
	{Name: "YAML", Ext: []string{"yaml", "yml"}, group: "yaml", Stdin: true, plan: internalPlan(lintYAML), internal: true},
	{Name: "XML", Ext: xmlExt, group: "xml", Stdin: true, plan: internalPlan(lintXML), internal: true},
	{Name: "HTML", Ext: []string{"html", "htm", "xhtml"}, group: "html", Stdin: true, plan: internalPlan(lintHTML), internal: true},
	{Name: "CSS", Ext: []string{"css"}, group: "css", Stdin: true, plan: internalPlan(lintCSS), internal: true},
	{Name: "PowerShell", Ext: []string{"ps1", "psm1", "psd1"}, group: "ps", Stdin: true, plan: internalPlan(lintPowerShell), internal: true},
	{Name: "SQL", Ext: []string{"sql"}, group: "sql", Stdin: true, plan: internalPlan(lintSQL), internal: true},
}

// xmlExt: the files that are XML, with their usual extensions.
var xmlExt = []string{"xml", "svg", "csproj", "vbproj", "fsproj", "props", "targets", "xaml", "axaml", "plist", "xsd", "xsl", "xslt", "resx", "nuspec", "rss", "atom", "gpx", "kml", "wsdl", "storyboard", "xib"}

func ruffSeverity(msg string) (string, string) {
	msg = strings.Replace(msg, " [*] ", " ", 1) // "fixable"
	if strings.HasPrefix(msg, "SyntaxError") || strings.HasPrefix(msg, "invalid-syntax") || strings.HasPrefix(msg, "E999") {
		return "error", msg
	}
	return "warning", msg
}

// oxlintSeverity reads "message [Warning/rule]".
func oxlintSeverity(msg string) (string, string) {
	i := strings.LastIndex(msg, " [")
	if i < 0 || !strings.HasSuffix(msg, "]") {
		return "warning", msg
	}
	sev, rule, _ := strings.Cut(msg[i+2:len(msg)-1], "/")
	clean := msg[:i]
	if rule != "" {
		clean += " [" + rule + "]"
	}
	if strings.EqualFold(sev, "error") {
		return "error", clean
	}
	return "warning", clean
}

func syntaxErrorSeverity(msg string) (string, string) {
	if strings.HasPrefix(msg, "SyntaxError") {
		return "error", msg
	}
	return "warning", msg
}

// goPlan: go build of the file's package (as in its module), or of the file
// alone outside a module; go vet for test files, which go build skips.
func goPlan(a *Engine, t *LintTool, path string) (*LintRun, bool) {
	exe := lookTool("go")
	if exe == "" {
		return nil, false
	}
	dir := filepath.Dir(path)
	inMod := findUp(dir, "go.mod")
	var args []string
	switch {
	case strings.HasSuffix(strings.ToLower(path), "_test.go"):
		if !inMod {
			return nil, false
		}
		args = []string{"vet", "."}
	case inMod:
		args = []string{"build", "-gcflags=-e", "-o", os.DevNull, "."}
	default:
		args = []string{"build", "-gcflags=-e", "-o", os.DevNull, path}
	}
	return t.newRun(exe, args, dir, false, path), true
}

func cargoPlan(a *Engine, t *LintTool, path string) (*LintRun, bool) {
	dir := filepath.Dir(path)
	exe := lookTool("cargo")
	if exe == "" || !findUp(dir, "Cargo.toml") {
		return nil, false
	}
	return t.newRun(exe, []string{"check", "--quiet", "--message-format=short"}, dir, false, path), true
}

func rustcPlan(a *Engine, t *LintTool, path string) (*LintRun, bool) {
	exe := lookTool("rustc")
	if exe == "" {
		return nil, false
	}
	out := filepath.Join(workDir(), "lint")
	os.MkdirAll(out, 0o755)
	args := []string{"--edition=2021", "--error-format=short", "--emit=metadata", "--crate-type=bin", "--crate-name=main", "--out-dir", out, "-"}
	return t.newRun(exe, args, filepath.Dir(path), true, path), true
}

// cxxPlan: the compiler of the settings with -fsyntax-only on the text, the
// file's folder for its own headers, and the precompiled bits/stdc++.h.
func cxxPlan(a *Engine, t *LintTool, path string) (*LintRun, bool) {
	s := a.cfg()
	exe := lookTool(s.Compiler)
	if exe == "" {
		return nil, false
	}
	dir := filepath.Dir(path)
	isC := strings.EqualFold(filepath.Ext(path), ".c")
	r := t.newRun(exe, nil, dir, true, path)
	r.argsFor = func(src string) []string {
		var args []string
		if isC {
			args = []string{"-x", "c"}
		} else {
			args = pchFlags(s.Flags)
			if strings.Contains(src, "bits/stdc++.h") {
				if inc := a.pchInclude(s.Flags); inc != "" {
					args = append([]string{"-I", inc}, args...)
				}
			}
			args = append(args, "-x", "c++")
		}
		return append(args, "-fsyntax-only", "-fdiagnostics-color=never", "-fno-diagnostics-show-caret", "-I", dir, "-")
	}
	return r, true
}

func denoPlan(a *Engine, t *LintTool, path string) (*LintRun, bool) {
	exe := lookTool("deno")
	if exe == "" {
		return nil, false
	}
	ext := "js"
	switch strings.ToLower(strings.TrimPrefix(filepath.Ext(path), ".")) {
	case "ts", "mts", "cts":
		ext = "ts"
	case "tsx":
		ext = "tsx"
	case "jsx":
		ext = "jsx"
	}
	return t.newRun(exe, []string{"lint", "--compact", "--ext=" + ext, "-"}, filepath.Dir(path), true, path), true
}

// findUp reports whether dir or a folder above it holds name.
func findUp(dir, name string) bool {
	for {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return true
		}
		up := filepath.Dir(dir)
		if up == dir {
			return false
		}
		dir = up
	}
}

// ---------------------------------------------------------------- choosing

var (
	lintMu     sync.Mutex
	lintLook   = map[string]lookEntry{}
	lintBroken = map[string]bool{}
	lintPats   = map[string]*regexp.Regexp{}
)

type lookEntry struct {
	path string
	at   time.Time
}

// lookTool finds a program on PATH (or checks a path). A miss is looked for
// again after a while, so a checker installed meanwhile is picked up.
func lookTool(cmd string) string {
	if cmd == "" {
		return ""
	}
	lintMu.Lock()
	e, ok := lintLook[cmd]
	lintMu.Unlock()
	if ok && (e.path != "" || time.Since(e.at) < 30*time.Second) {
		return e.path
	}
	p, err := exec.LookPath(cmd)
	if err != nil {
		p = ""
	} else if abs, err := filepath.Abs(p); err == nil {
		p = abs // a relative path would be taken from the folder the checker runs in
	}
	lintMu.Lock()
	lintLook[cmd] = lookEntry{p, time.Now()}
	lintMu.Unlock()
	return p
}

func isBroken(key string) bool {
	lintMu.Lock()
	defer lintMu.Unlock()
	return lintBroken[key]
}

func markBroken(key string) {
	lintMu.Lock()
	lintBroken[key] = true
	lintMu.Unlock()
}

// resetLintTools forgets what was found, after the settings change.
func resetLintTools() {
	lintMu.Lock()
	lintLook = map[string]lookEntry{}
	lintBroken = map[string]bool{}
	lintMu.Unlock()
}

func hasExt(exts []string, ext string) bool {
	for _, e := range exts {
		if strings.EqualFold(strings.TrimPrefix(e, "."), ext) {
			return true
		}
	}
	return false
}

// LintPlans picks the checkers for the file at path: the settings' entries
// for its extension if there are any, otherwise the first installed
// built-in checker of each group.
func (a *Engine) LintPlans(path string) []*LintRun {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
	if ext == "" {
		return nil
	}
	s := a.cfg()
	var out []*LintRun
	user := false
	for i := range s.LintTools {
		t := &s.LintTools[i]
		if !hasExt(t.Ext, ext) {
			continue
		}
		user = true
		if r, ok := t.prepare(a, path); ok {
			out = append(out, r)
		}
	}
	if user {
		return out
	}
	done := map[string]bool{}
	for _, t := range builtinLintTools {
		if done[t.group] || !hasExt(t.Ext, ext) {
			continue
		}
		if r, ok := t.prepare(a, path); ok {
			done[t.group] = true
			out = append(out, r)
		}
	}
	return out
}

func (t *LintTool) prepare(a *Engine, path string) (*LintRun, bool) {
	var r *LintRun
	if t.plan != nil {
		var ok bool
		if r, ok = t.plan(a, t, path); !ok {
			return nil, false
		}
	} else {
		exe := lookTool(t.Cmd)
		if exe == "" {
			return nil, false
		}
		dir := filepath.Dir(path)
		rep := strings.NewReplacer("${file}", path, "${dir}", dir)
		args := make([]string, len(t.Args))
		for i, s := range t.Args {
			args[i] = rep.Replace(s)
		}
		r = t.newRun(exe, args, dir, t.Stdin, path)
	}
	if isBroken(r.key) {
		return nil, false
	}
	return r, true
}

func (t *LintTool) newRun(exe string, args []string, dir string, stdin bool, path string) *LintRun {
	name := t.Name
	if name == "" {
		name = filepath.Base(t.Cmd)
	}
	return &LintRun{Name: name, Stdin: stdin, Names: t.Names, tool: t, exe: exe, args: args, dir: dir, file: path, key: name + "\x00" + exe}
}

// LintToolsFound lists the built-in checkers that are installed. It runs
// python for a moment to tell it from the Store's stand-in.
func (a *Engine) LintToolsFound() []string {
	compiler := a.cfg().Compiler
	var out []string
	seen := map[string]bool{}
	for _, t := range builtinLintTools {
		if seen[t.Name] {
			continue
		}
		if t.internal {
			seen[t.Name] = true
			out = append(out, t.Name)
			continue
		}
		cmd := t.Cmd
		if cmd == "" {
			cmd = compiler
		}
		exe := lookTool(cmd)
		if t.pyFind {
			exe, _ = a.pythonExe()
		}
		if exe == "" || isBroken(t.Name+"\x00"+exe) {
			continue
		}
		if t.missingOnFail {
			args := append([]string(nil), t.Args...)
			args[len(args)-1] = "import sys; sys.exit(sys.version_info < (3, 7))"
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			c := exec.CommandContext(ctx, exe, args...)
			hideWindow(c)
			err := c.Run()
			cancel()
			if err != nil {
				markBroken(t.Name + "\x00" + exe)
				continue
			}
		}
		seen[t.Name] = true
		out = append(out, t.Name)
	}
	return out
}

// CheckLintTools finds the mistakes in the settings' entries.
func CheckLintTools(ts []LintTool) error {
	for i, t := range ts {
		if len(t.Ext) == 0 {
			return errors.New(i18n.Tf("%d 番目に ext（拡張子）がありません", i+1))
		}
		if t.Pattern != "" {
			if _, err := regexp.Compile(t.Pattern); err != nil {
				return errors.New(i18n.Tf("%d 番目の pattern が読めません: %v", i+1, err))
			}
		}
	}
	return nil
}

// ---------------------------------------------------------------- running

// capped keeps the first max bytes written to it. (Not an embedded Buffer:
// io.Copy would use its ReadFrom and read past the limit.)
type capped struct {
	buf bytes.Buffer
	max int
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.buf.Len(); room > 0 {
		c.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

// Run checks the file; src is its text (what the checker reads when it
// takes standard input). Cancelling ctx ends the checker and what it started.
func (r *LintRun) Run(ctx context.Context, src string) (ds []Diagnostic, err error) {
	if r.fn != nil {
		// a checker of the editor's own: a huge text (a dump, a bundle) is
		// left alone, and a mistake in it must not take the editor down
		if len(src) > lintInternalMax {
			return []Diagnostic{}, nil
		}
		defer func() {
			if recover() != nil {
				ds, err = []Diagnostic{}, nil
			}
		}()
		return r.fn(src), nil
	}
	args := r.args
	if r.argsFor != nil {
		args = r.argsFor(src)
	}
	tctx, cancel := context.WithTimeout(ctx, lintTimeout)
	defer cancel()
	cmd := exec.Command(r.exe, args...)
	cmd.Dir = r.dir
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	hideWindow(cmd)
	if r.Stdin {
		cmd.Stdin = strings.NewReader(src)
	}
	out := &capped{max: lintOutMax}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		markBroken(r.key)
		return nil, ErrLintMissing
	}
	job := killWithUs(cmd.Process) // what it starts ends with it (go build's compilers ...)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var werr error
	select {
	case werr = <-done:
		job.close()
	case <-tctx.Done():
		job.close()
		cmd.Process.Kill()
		<-done
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &LintError{Name: r.Name, Output: i18n.T("2 分たっても終わりませんでした")}
	}
	text := strings.ToValidUTF8(out.buf.String(), "?")
	ds, matched := r.tool.parse(text, r.file, r.Stdin, src)
	if werr != nil && !matched {
		var ee *exec.ExitError
		if !errors.As(werr, &ee) {
			return nil, &LintError{Name: r.Name, Output: werr.Error()}
		}
		if r.tool.missingOnFail || ee.ExitCode() == 9009 || strings.Contains(text, "Microsoft Store") {
			markBroken(r.key) // the Store's python stand-in, a py launcher without Python ...
			return nil, ErrLintMissing
		}
		if line := firstLine(text); line != "" {
			return nil, &LintError{Name: r.Name, Output: line}
		}
	}
	return ds, nil
}

func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			if utf8.RuneCountInString(l) > 160 {
				l = string([]rune(l)[:160]) + "…"
			}
			return l
		}
	}
	return ""
}

func (t *LintTool) pats() []*regexp.Regexp {
	if t.patterns != nil {
		return t.patterns
	}
	if t.Pattern != "" {
		lintMu.Lock()
		re, ok := lintPats[t.Pattern]
		if !ok {
			re, _ = regexp.Compile("(?m)" + t.Pattern)
			lintPats[t.Pattern] = re
		}
		lintMu.Unlock()
		if re != nil {
			return []*regexp.Regexp{re}
		}
	}
	return []*regexp.Regexp{defaultLintPattern}
}

// parse picks the messages about file out of a checker's output. matched
// says whether anything looked like a message at all (about any file).
func (t *LintTool) parse(out, file string, stdin bool, src string) (ds []Diagnostic, matched bool) {
	ds = []Diagnostic{}
	var lines []string // src's, for columns that count bytes
	for _, re := range t.pats() {
		names := re.SubexpNames()
		for _, m := range re.FindAllStringSubmatch(out, -1) {
			matched = true
			var f, sev, msg string
			line, col, caret := 0, 0, -1
			for i, n := range names {
				switch n {
				case "file":
					f = m[i]
				case "line":
					line, _ = strconv.Atoi(m[i])
				case "col":
					col, _ = strconv.Atoi(m[i])
				case "caret":
					caret = len(m[i])
				case "sev":
					sev = strings.ToLower(m[i])
				case "msg":
					msg = strings.TrimSpace(m[i])
				}
			}
			if line <= 0 || msg == "" || !lintFileMatches(f, file, stdin) || t.ignore != nil && t.ignore.MatchString(msg) {
				continue
			}
			switch sev {
			case "error", "fatal error", "e":
				sev = "error"
			case "warning", "w":
				sev = "warning"
			case "":
				if t.sevOf != nil {
					sev, msg = t.sevOf(msg)
				} else {
					sev = t.Severity
				}
			default: // note, info, hint, help
				continue
			}
			if sev != "error" {
				sev = "warning"
			}
			if col == 0 && caret >= 0 {
				col = caret + 1
			}
			if t.byteCols && col > 1 {
				if lines == nil {
					lines = strings.Split(src, "\n")
				}
				if l := line - 1; l < len(lines) && col-1 <= len(lines[l]) {
					col = utf8.RuneCountInString(lines[l][:col-1]) + 1
				}
			}
			ds = append(ds, Diagnostic{Line: line, Col: col, Severity: sev, Message: msg})
		}
	}
	return ds, matched
}

// lintFileMatches: a message's file is the one being checked. Standard input
// goes by names like "-", "<stdin>", "<standard input>" or "$deno$stdin.ts".
func lintFileMatches(f, file string, stdin bool) bool {
	f = strings.TrimSpace(f)
	if f == "" || strings.EqualFold(baseName(f), baseName(file)) {
		return true
	}
	if !stdin {
		return false
	}
	return f == "-" || strings.Contains(strings.ToLower(f), "stdin") || strings.HasPrefix(f, "<") && strings.HasSuffix(f, ">")
}

// baseName is the last part of a path written with either slash.
func baseName(p string) string {
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[i+1:]
	}
	return p
}
