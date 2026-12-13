package core

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"radgin/i18n"
	"runtime"
	"strings"
)

// ---------------------------------------------------------------- clangd for the contest editor
//
// With "use clangd" on, clangd checks the contest code as one file (main.cpp
// in the work folder) with the g++ flags from the settings.

// Clangd is the contest editor's clangd.
type Clangd struct {
	c    *LSPClient
	path string
	// OnDiagnostics receives clangd's errors and warnings for the code
	// (from a background goroutine).
	OnDiagnostics func([]Diagnostic)
}

// FindClangd returns the clangd to run: the configured path, then PATH,
// then the usual LLVM install folder. "" when there is none.
func FindClangd(configured string) string {
	if c := strings.TrimSpace(configured); c != "" {
		if p, err := exec.LookPath(c); err == nil {
			return p
		}
		return ""
	}
	if p, err := exec.LookPath("clangd"); err == nil {
		return p
	}
	if runtime.GOOS == "windows" {
		for _, env := range []string{"ProgramFiles", "ProgramW6432"} {
			p := filepath.Join(os.Getenv(env), "LLVM", "bin", "clangd.exe")
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	return ""
}

// clangdTarget makes clang use the MinGW (g++) headers on Windows.
func clangdTarget() []string {
	if runtime.GOOS == "windows" {
		return []string{"--target=x86_64-w64-mingw32"}
	}
	return nil
}

// clangdFlags keeps the parts of the g++ flags that matter for analysis.
func clangdFlags(flags string) []string {
	out := append([]string{"-xc++"}, clangdTarget()...)
	for _, f := range strings.Fields(flags) {
		switch {
		case strings.HasPrefix(f, "-std="), strings.HasPrefix(f, "-D"), strings.HasPrefix(f, "-I"),
			strings.HasPrefix(f, "-W") && !strings.HasPrefix(f, "-Wl,"):
			out = append(out, f)
		}
	}
	return out
}

// StartClangd launches clangd for the contest code using the compile flags
// from the settings.
func (a *Engine) StartClangd() (*Clangd, error) {
	cfg := a.cfg()
	bin := FindClangd(cfg.Clangd)
	if bin == "" {
		return nil, errors.New(i18n.T("clangd が見つかりません（LLVM をインストールするか、設定で clangd のパスを指定してください）"))
	}
	dir := filepath.Join(workDir(), "clangd")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "compile_flags.txt"), []byte(strings.Join(clangdFlags(cfg.Flags), "\n")+"\n"), 0o644)
	// By default clangd also indexes the whole standard library in the
	// background (~175 MB with bits/stdc++.h). Completion inside the file
	// does not need it: names from included headers come from the parse.
	os.WriteFile(filepath.Join(dir, ".clangd"), []byte("Index:\n  StandardLibrary: No\n"), 0o644)
	src := filepath.Join(dir, "main.cpp")
	if _, err := os.Stat(src); err != nil {
		os.WriteFile(src, nil, 0o644)
	}
	cd := &Clangd{path: src}
	c, err := startLSP(lspStart{name: "clangd", exe: bin, dir: dir, root: dir,
		args: []string{"--background-index=false", "--header-insertion=never", "--pch-storage=disk",
			"-j=1", "--limit-results=80", "--log=error", "--completion-parse=always"},
		onDiag: func(_ string, ds []Diagnostic) {
			if f := cd.OnDiagnostics; f != nil {
				f(ds)
			}
		}})
	if err != nil {
		return nil, err
	}
	cd.c = c
	return cd, nil
}

// Update sends the code (ver: the editor's version of it) to clangd.
func (cd *Clangd) Update(ver int, text string) error {
	return cd.c.Update(LSPDoc{Path: cd.path, Text: text, Ver: ver})
}

// Complete returns clangd's completions at the 0-based line and rune column.
func (cd *Clangd) Complete(ver int, text string, line, col int) ([]LSPItem, error) {
	return cd.c.Complete(LSPDoc{Path: cd.path, Text: text, Ver: ver}, line, col)
}

// Close stops clangd.
func (cd *Clangd) Close() { cd.c.Close() }
