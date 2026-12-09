//go:build !windows

package core

import "os"

func MapFile(path string) ([]byte, error) { return os.ReadFile(path) }

func UnmapFile(b []byte) {}

func MapFileRO(path string) ([]byte, error) { return os.ReadFile(path) }
