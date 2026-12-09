//go:build !windows

package core

import "os"

type procWatch struct{}

func watchProc(*os.Process) procWatch { return procWatch{} }
func (procWatch) peakKB() int64       { return 0 }
