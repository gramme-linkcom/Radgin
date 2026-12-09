//go:build !windows

package main

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
)

func dialDiscord() (io.ReadWriteCloser, error) {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = os.TempDir()
	}
	for i := 0; i < 10; i++ {
		if c, err := net.Dial("unix", filepath.Join(dir, fmt.Sprintf("discord-ipc-%d", i))); err == nil {
			return c, nil
		}
	}
	return nil, os.ErrNotExist
}
