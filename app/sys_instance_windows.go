//go:build windows

package main

import (
	"os"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const titleSuffix = " — Radgin"

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	// held for the life of the process: while it exists, this process is
	// the Radgin that later launches hand over to
	instanceMap uintptr
)

// claimSingleInstance reports whether this is the only running Radgin. When
// another one is running, its window is brought to the front instead.
// RADGIN_MULTI=1 allows several (for development).
//
// The lock is a named shared-memory block holding the owner's process id, so
// the second launch knows exactly which window to raise.
func claimSingleInstance() bool {
	if os.Getenv("RADGIN_MULTI") == "1" {
		return true
	}
	name, _ := syscall.UTF16PtrFromString(`Local\Radgin.SingleInstance`)
	const invalidHandle = ^uintptr(0)
	h, _, err := kernel32.NewProc("CreateFileMappingW").Call(
		invalidHandle, 0, 0x04 /* PAGE_READWRITE */, 0, 4, uintptr(unsafe.Pointer(name)))
	if h == 0 {
		return true // cannot tell; better to start than to refuse
	}
	view, _, _ := kernel32.NewProc("MapViewOfFile").Call(h, 0x2|0x4 /* write|read */, 0, 0, 4)
	if view == 0 {
		syscall.CloseHandle(syscall.Handle(h))
		return true
	}
	// copy through RtlMoveMemory rather than turning view into a Go pointer
	move := kernel32.NewProc("RtlMoveMemory")
	if err == syscall.Errno(183) { // ERROR_ALREADY_EXISTS
		var owner uint32
		move.Call(uintptr(unsafe.Pointer(&owner)), view, 4)
		kernel32.NewProc("UnmapViewOfFile").Call(view)
		syscall.CloseHandle(syscall.Handle(h))
		focusInstance(owner)
		return false
	}
	self := uint32(os.Getpid())
	move.Call(view, uintptr(unsafe.Pointer(&self)), 4)
	instanceMap = h
	return true
}

// focusInstance restores and raises the window of process pid. That process
// may still be starting, so it looks for a few seconds.
func focusInstance(pid uint32) {
	for i := 0; i < 50; i++ {
		if w := findWindowOf(pid); w != 0 {
			if r, _, _ := user32.NewProc("IsIconic").Call(w); r != 0 {
				user32.NewProc("ShowWindow").Call(w, 9) // SW_RESTORE
			}
			raiseWindow(w)
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func findWindowOf(owner uint32) uintptr {
	var found uintptr
	cb := syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		var pid uint32
		user32.NewProc("GetWindowThreadProcessId").Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid != owner {
			return 1
		}
		var buf [256]uint16
		n, _, _ := user32.NewProc("GetWindowTextW").Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if t := syscall.UTF16ToString(buf[:n]); t == "Radgin" || strings.HasSuffix(t, titleSuffix) {
			found = hwnd
			return 0 // stop
		}
		return 1
	})
	user32.NewProc("EnumWindows").Call(cb, 0)
	return found
}

// raiseWindow brings w to the front. Windows refuses SetForegroundWindow
// from a process that is not in front itself, so the input of the current
// foreground thread is borrowed for the call.
func raiseWindow(w uintptr) {
	fg, _, _ := user32.NewProc("GetForegroundWindow").Call()
	if fg == w {
		return
	}
	self, _, _ := kernel32.NewProc("GetCurrentThreadId").Call()
	other, _, _ := user32.NewProc("GetWindowThreadProcessId").Call(fg, 0)
	attach := user32.NewProc("AttachThreadInput")
	if other != 0 && other != self {
		attach.Call(self, other, 1)
		defer attach.Call(self, other, 0)
	}
	user32.NewProc("ShowWindow").Call(w, 5) // SW_SHOW
	user32.NewProc("BringWindowToTop").Call(w)
	user32.NewProc("SetForegroundWindow").Call(w)
}
