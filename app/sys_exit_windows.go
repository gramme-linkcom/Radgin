//go:build windows

package main

import (
	"os"
	"syscall"
)

// exitNow ends the process at once. os.Exit is not used once a window has
// been open: it goes through ExitProcess, which first stops every other
// thread wherever it is and then lets each loaded DLL clean up. A thread
// stopped inside the heap leaves it half changed, and a DLL that allocates
// while cleaning up (apphelp.dll, seen on 2026-12-24) then spins forever: a
// Radgin without a window that uses a whole core and blocks the next launch.
// TerminateProcess skips those clean-ups; what must be kept is saved before.
func exitNow(code int) {
	if p, err := syscall.GetCurrentProcess(); err == nil {
		syscall.TerminateProcess(p, uint32(code))
	}
	os.Exit(code)
}
