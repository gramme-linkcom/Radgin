//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
)

func moveToTrash(path string) error { return os.RemoveAll(path) }

func revealInExplorer(path string) { exec.Command("xdg-open", filepath.Dir(path)).Start() }
