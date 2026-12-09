//go:build windows

package core

import (
	"os"
	"syscall"
	"unsafe"
)

var (
	procCreateJob = syscall.NewLazyDLL("kernel32.dll").NewProc("CreateJobObjectW")
	procSetJob    = syscall.NewLazyDLL("kernel32.dll").NewProc("SetInformationJobObject")
	procAssignJob = syscall.NewLazyDLL("kernel32.dll").NewProc("AssignProcessToJobObject")
)

// jobHandle is a Windows job object that kills its processes when the last
// handle to it closes, which includes Radgin exiting or crashing.
type jobHandle syscall.Handle

func killWithUs(p *os.Process) jobHandle {
	h, _, _ := procCreateJob.Call(0, 0)
	if h == 0 {
		return 0
	}
	type basicLimit struct {
		PerProcessUserTimeLimit int64
		PerJobUserTimeLimit     int64
		LimitFlags              uint32
		MinimumWorkingSetSize   uintptr
		MaximumWorkingSetSize   uintptr
		ActiveProcessLimit      uint32
		Affinity                uintptr
		PriorityClass           uint32
		SchedulingClass         uint32
	}
	var info struct {
		Basic                 basicLimit
		IoInfo                [6]uint64
		ProcessMemoryLimit    uintptr
		JobMemoryLimit        uintptr
		PeakProcessMemoryUsed uintptr
		PeakJobMemoryUsed     uintptr
	}
	info.Basic.LimitFlags = 0x2000 // JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	const extendedLimitInformation = 9
	if r, _, _ := procSetJob.Call(h, extendedLimitInformation, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info)); r == 0 {
		syscall.CloseHandle(syscall.Handle(h))
		return 0
	}
	ph, err := syscall.OpenProcess(0x0100|0x0001, false, uint32(p.Pid)) // PROCESS_SET_QUOTA | PROCESS_TERMINATE
	if err != nil {
		syscall.CloseHandle(syscall.Handle(h))
		return 0
	}
	defer syscall.CloseHandle(ph)
	procAssignJob.Call(h, uintptr(ph))
	return jobHandle(h)
}

func (j jobHandle) close() {
	if j != 0 {
		syscall.CloseHandle(syscall.Handle(j))
	}
}
