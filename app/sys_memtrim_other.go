//go:build !windows

package main

import (
	"runtime"
	"runtime/debug"
)

func trimMemory() {
	runtime.GC()
	debug.FreeOSMemory()
}
