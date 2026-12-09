package main

import (
	"runtime"
	"runtime/debug"
	"syscall"
)

var (
	procGetCurrentProcess = syscall.NewLazyDLL("kernel32.dll").NewProc("GetCurrentProcess")
	procSetWSSize         = syscall.NewLazyDLL("kernel32.dll").NewProc("SetProcessWorkingSetSize")
)

// trimMemory gives unused memory back to Windows: the Go heap's free pages,
// then every page of the working set (they come back from the standby list
// on use, quickly, when the window is used again). Task Manager's
// "memory" column is the working set, so a window in the background
// shows a fraction of what it does in use.
func trimMemory() {
	runtime.GC()
	debug.FreeOSMemory()
	h, _, _ := procGetCurrentProcess.Call()
	neg := ^uintptr(0) // (SIZE_T)-1, -1: remove as many pages as possible
	procSetWSSize.Call(h, neg, neg)
}
