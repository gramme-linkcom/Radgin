//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

// hideOwnConsole closes the console window when this process has one all to
// itself — e.g. the exe was built without -H windowsgui, or started from a
// shortcut that forces a console. A console shared with a shell that launched
// us (go run, a terminal) is left alone.
func hideOwnConsole() {
	k32 := syscall.NewLazyDLL("kernel32.dll")
	hwnd, _, _ := k32.NewProc("GetConsoleWindow").Call()
	if hwnd == 0 {
		return
	}
	var pids [2]uint32
	n, _, _ := k32.NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&pids[0])), 2)
	if n != 1 {
		return
	}
	syscall.NewLazyDLL("user32.dll").NewProc("ShowWindow").Call(hwnd, 0) // SW_HIDE
	k32.NewProc("FreeConsole").Call()
}
