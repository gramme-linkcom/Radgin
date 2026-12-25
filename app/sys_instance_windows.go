//go:build windows

package main

import (
	"os"
	"path/filepath"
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
	instanceMap, instanceView uintptr
)

// instanceName names the shared memory (a variable for the tests).
var instanceName = `Local\Radgin.SingleInstance`

// claimSingleInstance reports whether this is the only running Radgin. When
// another one is running, its window is brought to the front instead.
// RADGIN_MULTI=1 allows several (for development).
//
// The lock is a named shared-memory block holding the owner's process id, so
// the second launch knows exactly which window to raise. An owner that is
// only a leftover (see waitForOwner) loses the lock to this process.
func claimSingleInstance() bool {
	if os.Getenv("RADGIN_MULTI") == "1" {
		return true
	}
	name, _ := syscall.UTF16PtrFromString(instanceName)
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
	if err == syscall.Errno(183) { // ERROR_ALREADY_EXISTS
		for {
			owner := instanceOwner(view)
			if owner == 0 {
				// closing (releaseInstance), or created a moment ago and not
				// filled in yet
				time.Sleep(100 * time.Millisecond)
				owner = instanceOwner(view)
			}
			if owner != 0 && waitForOwner(owner) {
				kernel32.NewProc("UnmapViewOfFile").Call(view)
				syscall.CloseHandle(syscall.Handle(h))
				return false
			}
			if instanceOwner(view) == owner {
				break // no other launch took it over in the meantime
			}
		}
	}
	setInstanceOwner(view, uint32(os.Getpid()))
	instanceMap, instanceView = h, view
	return true
}

// releaseInstance gives the lock up while the process is still closing, so
// that the next launch starts right away.
func releaseInstance() {
	if instanceMap == 0 {
		return
	}
	setInstanceOwner(instanceView, 0)
	kernel32.NewProc("UnmapViewOfFile").Call(instanceView)
	syscall.CloseHandle(syscall.Handle(instanceMap))
	instanceMap, instanceView = 0, 0
}

// The block is copied through RtlMoveMemory rather than turning the view's
// address into a Go pointer.
func instanceOwner(view uintptr) uint32 {
	var pid uint32
	kernel32.NewProc("RtlMoveMemory").Call(uintptr(unsafe.Pointer(&pid)), view, 4)
	return pid
}

func setInstanceOwner(view uintptr, pid uint32) {
	kernel32.NewProc("RtlMoveMemory").Call(view, uintptr(unsafe.Pointer(&pid)), 4)
}

const (
	ownerPolls    = 50 // 100 ms apart
	stuckPolls    = 10 // this many in a row with one thread: stuck in ExitProcess
	ownerStarting = 30 * time.Second
)

// waitForOwner raises the window of process pid and reports true. That
// process may still be starting, so it looks for a few seconds. It reports
// false when the process is a leftover that will never show a window again:
// it is gone, it is stuck while exiting (then it is ended, too, as it would
// use a whole core forever), or it has been running for long without one.
func waitForOwner(pid uint32) bool {
	single := 0
	for i := 0; i < ownerPolls; i++ {
		if w := findWindowOf(pid); w != 0 {
			if r, _, _ := user32.NewProc("IsIconic").Call(w); r != 0 {
				user32.NewProc("ShowWindow").Call(w, 9) // SW_RESTORE
			}
			raiseWindow(w)
			return true
		}
		exe, threads := processInfo(pid)
		if threads == 0 {
			return false // ended
		}
		// A Go program always has several threads; only ExitProcess, which
		// stops all the others first, leaves one. Everything was saved
		// before that.
		if single++; threads != 1 {
			single = 0
		}
		if single >= stuckPolls {
			if self, err := os.Executable(); err == nil && strings.EqualFold(exe, filepath.Base(self)) {
				endProcess(pid)
			}
			return false
		}
		time.Sleep(100 * time.Millisecond)
	}
	return processAge(pid) < ownerStarting
}

// processInfo returns the file name and the number of threads of process
// pid; 0 threads when there is no such process.
func processInfo(pid uint32) (exe string, threads uint32) {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return "", 2 // cannot tell: take it for a running one
	}
	defer syscall.CloseHandle(snap)
	e := syscall.ProcessEntry32{}
	e.Size = uint32(unsafe.Sizeof(e))
	for err = syscall.Process32First(snap, &e); err == nil; err = syscall.Process32Next(snap, &e) {
		if e.ProcessID == pid {
			return syscall.UTF16ToString(e.ExeFile[:]), max(e.Threads, 1)
		}
	}
	return "", 0
}

// processAge returns how long process pid has been running, 0 when that
// cannot be told.
func processAge(pid uint32) time.Duration {
	h, err := syscall.OpenProcess(0x1000 /* PROCESS_QUERY_LIMITED_INFORMATION */, false, pid)
	if err != nil {
		return 0
	}
	defer syscall.CloseHandle(h)
	var created, exited, kernel, user syscall.Filetime
	if syscall.GetProcessTimes(h, &created, &exited, &kernel, &user) != nil {
		return 0
	}
	return time.Since(time.Unix(0, created.Nanoseconds()))
}

func endProcess(pid uint32) {
	h, err := syscall.OpenProcess(syscall.PROCESS_TERMINATE|syscall.SYNCHRONIZE, false, pid)
	if err != nil {
		return
	}
	defer syscall.CloseHandle(h)
	syscall.TerminateProcess(h, 0)
	syscall.WaitForSingleObject(h, 2000)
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
