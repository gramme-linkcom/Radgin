package main

import (
	"bytes"
	"os"
	"path/filepath"
	"radgin/core"
	"radgin/dap"
	"radgin/jupyter"
	"radgin/term"
	"strings"
	"unicode/utf8"
)

// ---------------------------------------------------------------- run the active file
//
// Ctrl+F5 in the general mode: the file is saved and run in the terminal
// with the usual tool for its language.

func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func cmdQuote(s string) string { return `"` + s + `"` }

// termIsCmd tells whether the terminal commands go to runs cmd.exe.
func (u *UI) termIsCmd() bool {
	s := u.curTerm()
	sh := term.DefaultShells()[0]
	if s != nil {
		sh = s.shell
	}
	return strings.EqualFold(filepath.Base(sh), "cmd.exe")
}

// runCommandFor gives the command line that runs path, or "" when the
// language has no runner.
func (u *UI) runCommandFor(path string, cmd bool) string {
	q := psQuote
	call := "& "
	join := "; if ($?) { "
	end := " }"
	if cmd {
		q, call, join, end = cmdQuote, "", " && ", ""
	}
	ext := strings.ToLower(filepath.Ext(path))
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	exe := filepath.Join(os.TempDir(), "radgin-run", base+".exe")
	os.MkdirAll(filepath.Dir(exe), 0o755)
	switch ext {
	case ".py", ".pyw":
		return call + q(u.pythonPath()) + " " + q(path)
	case ".go":
		return "go run " + q(path)
	case ".c":
		return "gcc -g " + q(path) + " -o " + q(exe) + join + call + q(exe) + end
	case ".cpp", ".cc", ".cxx", ".c++":
		return "g++ -std=c++20 -g " + q(path) + " -o " + q(exe) + join + call + q(exe) + end
	case ".rs":
		return "rustc " + q(path) + " -o " + q(exe) + join + call + q(exe) + end
	case ".java":
		// javac + java rather than "java File.java", which needs Java 11
		out := filepath.Join(os.TempDir(), "radgin-run", "java-"+base)
		os.MkdirAll(out, 0o755) // the JDK 8 javac does not make it
		return "javac -encoding " + javaSrcEncoding(path) + " -Xprefer:source -d " + q(out) + " -sourcepath " + q(core.JavaSourceRoot(path)) + " " + q(path) +
			join + "java -cp " + q(out) + " " + dap.JavaClass(path) + end
	case ".js", ".mjs", ".cjs":
		return "node " + q(path)
	case ".ts":
		return "npx --yes tsx " + q(path)
	case ".rb":
		return "ruby " + q(path)
	case ".php":
		return "php " + q(path)
	case ".lua":
		return "lua " + q(path)
	case ".pl":
		return "perl " + q(path)
	case ".r":
		return "Rscript " + q(path)
	case ".jl":
		return "julia " + q(path)
	case ".sh":
		return "bash " + q(path)
	case ".ps1":
		if cmd {
			return "powershell -ExecutionPolicy Bypass -File " + q(path)
		}
		return call + q(path)
	case ".bat", ".cmd":
		return call + q(path)
	}
	return ""
}

func (u *UI) runActiveFile() {
	t := u.curTab()
	if t == nil {
		return
	}
	if t.path == "" || t.dirty() {
		u.genSave(false)
		if t.path == "" || t.dirty() {
			return
		}
	}
	cmd := u.termIsCmd()
	if strings.EqualFold(filepath.Ext(t.path), ".ipynb") {
		return
	}
	if c, err := u.projectRunCommand(t.path, shellFor(cmd)); err != nil {
		u.status(err.Error(), msgBad)
		return
	} else if c != "" {
		u.runInTerminal(c)
		return
	}
	c := u.runCommandFor(t.path, cmd)
	if c == "" {
		u.status(trf("%s のファイルの実行方法がわかりません", filepath.Ext(t.path)), msgBad)
		return
	}
	u.runInTerminal(c)
}

// projectRunCommand is the command line for a file that belongs to a
// project (dotnet, Maven or Gradle), or a .cs file alone; "" when the file
// is neither and runCommandFor should have it.
func (u *UI) projectRunCommand(path string, sh shell) (string, error) {
	if c, err := u.solutionRunCommand(path, sh); err != nil || c != "" {
		return c, err
	}
	if p, ok := findProject(path); ok && p.takesPart(path) {
		return p.runCommand(path, sh)
	}
	if strings.EqualFold(filepath.Ext(path), ".cs") {
		return dotnetFileCommand(path, sh)
	}
	return "", nil
}

// pythonPath is the interpreter used to run and debug Python: the one
// chosen for notebooks, or the first found.
func (u *UI) pythonPath() string {
	if p := u.S.PyEnv; p != "" {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if envs := jupyter.FindPythons(u.gen.root); len(envs) > 0 {
		return envs[0].Path
	}
	return "python"
}

// javaSrcEncoding is what javac is told the file is in: UTF-8, or MS932
// (Shift_JIS) when it is not UTF-8.
func javaSrcEncoding(path string) string {
	if b, err := os.ReadFile(path); err == nil && !utf8.Valid(bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})) {
		return "MS932"
	}
	return "UTF-8"
}
