//go:build windows

package core

import (
	"os"
	"syscall"
	"unsafe"
)

var procGetMem = syscall.NewLazyDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")

// procWatch holds its own handle on a child so its memory counters can still
// be read after it exits.
type procWatch struct{ h syscall.Handle }

func watchProc(p *os.Process) procWatch {
	const queryLimited = 0x1000 // PROCESS_QUERY_LIMITED_INFORMATION
	h, err := syscall.OpenProcess(queryLimited, false, uint32(p.Pid))
	if err != nil {
		return procWatch{}
	}
	return procWatch{h}
}

// peakKB returns the peak working set (≈ max RSS) in KiB and releases the handle.
func (w procWatch) peakKB() int64 {
	if w.h == 0 {
		return 0
	}
	defer syscall.CloseHandle(w.h)
	var c struct {
		cb, pageFaults                  uint32
		peakWorkingSet, workingSet      uintptr
		quotaPeakPaged, quotaPaged      uintptr
		quotaPeakNonPaged, quotaNonPage uintptr
		pagefile, peakPagefile          uintptr
	}
	c.cb = uint32(unsafe.Sizeof(c))
	if r, _, _ := procGetMem.Call(uintptr(w.h), uintptr(unsafe.Pointer(&c)), uintptr(c.cb)); r == 0 {
		return 0
	}
	return int64(c.peakWorkingSet / 1024)
}
