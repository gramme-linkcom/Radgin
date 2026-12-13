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
	"strings"
	"sync"
	"time"
)

// Precompiled header for <bits/stdc++.h>.
//
// GCC looks for "<header>.gch" in each include directory before the header itself, so we
// build pch_<key>/bits/stdc++.h.gch and pass "-I pch_<key>". The .gch must be made with
// the same code-generation flags, hence one per flag set (release / debug). If it is
// stale or incompatible GCC silently falls back to the normal header.

type pchManager struct {
	mu       sync.Mutex
	building map[string]chan struct{}
}

var pch = &pchManager{building: map[string]chan struct{}{}}

// pchFlags drops link-only options, which don't affect the header.
func pchFlags(flags string) []string {
	var out []string
	for _, a := range splitArgs(flags) {
		if strings.HasPrefix(a, "-Wl,") || strings.HasPrefix(a, "-l") || strings.HasPrefix(a, "-L") ||
			a == "-static" || a == "-s" {
			continue
		}
		out = append(out, a)
	}
	return out
}

func (a *Engine) pchPaths(flags string) (key, dir, gch string) {
	h := sha256.Sum256([]byte(a.cfg().Compiler + "\x00" + strings.Join(pchFlags(flags), "\x00")))
	key = hex.EncodeToString(h[:])[:12]
	dir = filepath.Join(workDir(), "pch_"+key)
	return key, dir, filepath.Join(dir, "bits", "stdc++.h.gch")
}

// pchInclude returns the include dir to use if the PCH for flags is ready;
// otherwise it starts building it in the background and returns "".
func (a *Engine) pchInclude(flags string) string {
	if !a.cfg().UsePCH {
		return ""
	}
	_, dir, gch := a.pchPaths(flags)
	if _, err := os.Stat(gch); err == nil {
		return dir
	}
	a.buildPCH(flags)
	return ""
}

// buildPCH starts building (if not already) and returns a channel closed when done.
func (a *Engine) buildPCH(flags string) <-chan struct{} {
	key, dir, gch := a.pchPaths(flags)
	compiler := a.cfg().Compiler
	pch.mu.Lock()
	defer pch.mu.Unlock()
	if ch, ok := pch.building[key]; ok {
		return ch
	}
	ch := make(chan struct{})
	if _, err := os.Stat(gch); err == nil {
		close(ch)
		return ch
	}
	pch.building[key] = ch
	go func() {
		defer func() {
			pch.mu.Lock()
			delete(pch.building, key)
			pch.mu.Unlock()
			close(ch)
		}()
		src := filepath.Join(dir, "src", "stdc++.h")
		os.MkdirAll(filepath.Dir(src), 0o755)
		os.MkdirAll(filepath.Dir(gch), 0o755)
		os.WriteFile(src, []byte("#include <bits/stdc++.h>\n"), 0o644)
		tmp := gch + ".tmp"
		args := append(pchFlags(flags), "-x", "c++-header", src, "-o", tmp)
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, compiler, args...)
		cmd.Dir = dir
		hideWindow(cmd)
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		start := time.Now()
		if err := cmd.Run(); err != nil {
			os.Remove(tmp)
			a.emit("pch:status", i18n.Tf("PCH生成失敗: %s", strings.TrimSpace(out.String()+" "+err.Error())))
			return
		}
		if err := os.Rename(tmp, gch); err != nil {
			os.Remove(tmp)
			return
		}
		a.emit("pch:status", i18n.Tf("プリコンパイル済みヘッダー準備完了 (%s)", time.Since(start).Round(100*time.Millisecond).String()))
	}()
	return ch
}

// WarmPCH prepares headers for both release and debug flags.
func (a *Engine) WarmPCH() {
	if !a.cfg().UsePCH {
		return
	}
	a.buildPCH(a.cfg().Flags)
	a.buildPCH(a.cfg().DebugFlags)
}
