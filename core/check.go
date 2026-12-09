package core

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Check runs "g++ -fsyntax-only" on src for the errors and warnings shown
// while typing. With the precompiled <bits/stdc++.h> it takes under a
// second, and nothing stays running afterwards. Cancelling ctx kills it.
func (a *Engine) Check(ctx context.Context, src string) ([]Diagnostic, error) {
	cfg := a.cfg()
	dir := filepath.Join(workDir(), "check")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "main.cpp"), []byte(src), 0o644); err != nil {
		return nil, err
	}
	args := append(pchFlags(cfg.Flags), "-fsyntax-only", "-fdiagnostics-color=never", "-fno-diagnostics-show-caret")
	if strings.Contains(src, "bits/stdc++.h") {
		if inc := a.pchInclude(cfg.Flags); inc != "" {
			args = append([]string{"-I", inc}, args...)
		}
	}
	args = append(args, "main.cpp")
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, cfg.Compiler, args...)
	cmd.Dir = dir
	hideWindow(cmd)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	ds := []Diagnostic{}
	for _, m := range diagRe.FindAllStringSubmatch(out.String(), -1) {
		sev := m[3]
		switch sev {
		case "note":
			continue
		case "fatal error":
			sev = "error"
		}
		line, _ := strconv.Atoi(m[1])
		col, _ := strconv.Atoi(m[2])
		ds = append(ds, Diagnostic{line, col, sev, m[4]})
	}
	if err != nil && len(ds) == 0 {
		if _, ok := err.(*exec.ExitError); !ok {
			return nil, err // the compiler could not be started
		}
	}
	return ds, nil
}
