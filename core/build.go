package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"radgin/i18n"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Diagnostic struct {
	Line     int    `json:"line"`
	Col      int    `json:"col"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

type CompileResult struct {
	OK          bool         `json:"ok"`
	Output      string       `json:"output"`
	Diagnostics []Diagnostic `json:"diagnostics"`
	Cached      bool         `json:"cached"`
	TimeMs      int64        `json:"timeMs"`
	exe         string
}

func workDir() string {
	d, err := os.UserCacheDir()
	if err != nil {
		d = os.TempDir()
	}
	d = filepath.Join(d, "radgin", "work")
	os.MkdirAll(d, 0o755)
	return d
}

var diagRe = regexp.MustCompile(`(?m)^(?:.*[\\/])?main\.cpp:(\d+):(\d+): (fatal error|error|warning|note): (.*)$`)

// splitArgs splits a flag string on whitespace, honouring double quotes.
func splitArgs(s string) []string {
	var out []string
	var cur strings.Builder
	inQ, has := false, false
	for _, r := range s {
		switch {
		case r == '"':
			inQ, has = !inQ, true
		case (r == ' ' || r == '\t' || r == '\n') && !inQ:
			if has {
				out = append(out, cur.String())
				cur.Reset()
				has = false
			}
		default:
			cur.WriteRune(r)
			has = true
		}
	}
	if has {
		out = append(out, cur.String())
	}
	return out
}

// compile builds src (cached by content+flags). debug selects the -g build.
func (a *Engine) compile(src string, debug bool) CompileResult {
	flags, prefix := a.cfg().Flags, "prog_"
	if debug {
		flags, prefix = a.cfg().DebugFlags, "dbg_"
	}
	return a.compileFile(src, flags, prefix, "main.cpp")
}

// compileFile builds src saved as name in the work dir into <prefix><hash>.exe.
// Diagnostics are only collected for main.cpp.
func (a *Engine) compileFile(src, flags, prefix, name string) CompileResult {
	a.buildMu.Lock()
	defer a.buildMu.Unlock()

	h := sha256.Sum256([]byte(a.cfg().Compiler + "\x00" + flags + "\x00" + src))
	key := hex.EncodeToString(h[:])[:16]
	dir := workDir()
	exe := filepath.Join(dir, prefix+key+".exe")
	srcPath := filepath.Join(dir, name)

	if _, err := os.Stat(exe); err == nil {
		// Keep main.cpp in sync so gdb shows the right source.
		os.WriteFile(srcPath, []byte(src), 0o644)
		return CompileResult{OK: true, Cached: true, exe: exe}
	}
	if err := os.WriteFile(srcPath, []byte(src), 0o644); err != nil {
		return CompileResult{Output: err.Error()}
	}

	// Remove stale binaries of the same kind (ignore ones still running).
	if old, _ := filepath.Glob(filepath.Join(dir, prefix+"*.exe")); old != nil {
		for _, f := range old {
			os.Remove(f)
		}
	}

	args := append(splitArgs(flags), "-o", exe, name)
	if strings.Contains(src, "bits/stdc++.h") {
		if inc := a.pchInclude(flags); inc != "" {
			args = append([]string{"-I", inc}, args...)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, a.cfg().Compiler, args...)
	cmd.Dir = dir
	hideWindow(cmd)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	start := time.Now()
	err := cmd.Run()
	res := CompileResult{TimeMs: time.Since(start).Milliseconds(), exe: exe, Diagnostics: []Diagnostic{}}
	res.Output = out.String()
	if err != nil {
		if res.Output == "" {
			res.Output = err.Error()
		}
		if ctx.Err() != nil {
			res.Output += "\n" + i18n.T("コンパイルがタイムアウトしました")
		}
	} else {
		res.OK = true
	}
	if name != "main.cpp" {
		return res
	}
	for _, m := range diagRe.FindAllStringSubmatch(res.Output, -1) {
		line, _ := strconv.Atoi(m[1])
		col, _ := strconv.Atoi(m[2])
		sev := m[3]
		if sev == "fatal error" {
			sev = "error"
		}
		if sev == "note" {
			sev = "info"
		}
		res.Diagnostics = append(res.Diagnostics, Diagnostic{line, col, sev, m[4]})
	}
	return res
}

// Compile is exposed to the UI for the Build button.
func (a *Engine) Compile(src string) CompileResult {
	r := a.compile(src, false)
	if r.OK && r.Output == "" {
		if r.Cached {
			r.Output = i18n.T("ビルド済み（キャッシュ）")
		} else {
			r.Output = i18n.Tf("ビルド成功 (%d ms)", r.TimeMs)
		}
	}
	return r
}
