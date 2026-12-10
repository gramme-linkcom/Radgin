package main

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"radgin/core"
)

// ---------------------------------------------------------------- files and folders given on the command line
//
// "Radgin で開く" in Explorer starts radgin.exe with a path. When Radgin is
// already running, the new process leaves the paths in a small file and
// exits; the running one picks them up (checked twice a second).

func cmdPaths() []string {
	var out []string
	for _, a := range os.Args[1:] {
		if a == "" || strings.HasPrefix(a, "-") {
			continue
		}
		if p, err := filepath.Abs(a); err == nil {
			out = append(out, p)
		}
	}
	return out
}

func openRequestFile() string { return filepath.Join(core.ConfigDir(), "open-request.txt") }

// passToRunning hands paths to the Radgin that is already running.
func passToRunning(paths []string) {
	f, err := os.OpenFile(openRequestFile(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	f.WriteString(strings.Join(paths, "\n") + "\n")
	f.Close()
}

// openPaths opens files and folders in the general mode.
func (u *UI) openPaths(paths []string) {
	if len(paths) == 0 {
		return
	}
	u.setMode(modeGen)
	u.dropOpen(paths)
}

func (u *UI) watchOpenRequests() {
	file := openRequestFile()
	os.Remove(file) // left from before
	for range time.Tick(500 * time.Millisecond) {
		if _, err := os.Stat(file); err != nil {
			continue
		}
		b, err := os.ReadFile(file)
		os.Remove(file)
		if err != nil {
			continue
		}
		var ps []string
		for _, l := range strings.Split(string(b), "\n") {
			if l = strings.TrimSpace(l); l != "" {
				ps = append(ps, l)
			}
		}
		u.post(func() { u.openPaths(ps) })
	}
}
