package core

import (
	"os/exec"
	"strings"
	"sync"
)

// HideWindow keeps a console program from opening a window of its own.
func HideWindow(cmd *exec.Cmd) { hideWindow(cmd) }

// KillTree ends a process and everything it started.
func KillTree(pid int) { killTree(pid) }

// LimitBuffer keeps the first Max bytes written to it and drops the rest.
// It is safe to read while a process is still writing to it.
type LimitBuffer struct {
	Max int
	mu  sync.Mutex
	b   strings.Builder
}

func (l *LimitBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.b.Len() < l.Max {
		l.b.Write(p[:min(len(p), l.Max-l.b.Len())])
	}
	return len(p), nil
}

func (l *LimitBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}
