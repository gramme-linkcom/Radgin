package core

import (
	"os"
	"syscall"
	"unsafe"
)

// MapFile maps a file into memory, read-only for good: pages read from it
// belong to the file, so Windows does not count them in the process's
// private memory (Task Manager's "memory" column). Used for fonts.
func MapFile(path string) ([]byte, error) { return mapFileMode(path, false) }

// MapFileRO maps a file strictly read-only (a write would crash). Unlike
// copy-on-write it reserves no commit for the whole file, which matters for
// files of gigabytes. Used for huge files, which are only ever read.
func MapFileRO(path string) ([]byte, error) { return mapFileMode(path, true) }

func mapFileMode(path string, ro bool) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	n := fi.Size()
	if n == 0 {
		return nil, os.ErrInvalid
	}
	// copy-on-write by default: should anything write to it, the file stays untouched
	prot, access := uint32(syscall.PAGE_WRITECOPY), uint32(0x1) // FILE_MAP_COPY
	if ro {
		prot, access = syscall.PAGE_READONLY, syscall.FILE_MAP_READ
	}
	h, err := syscall.CreateFileMapping(syscall.Handle(f.Fd()), nil, prot, 0, 0, nil)
	if err != nil {
		return nil, err
	}
	defer syscall.CloseHandle(h)
	addr, err := syscall.MapViewOfFile(h, access, 0, 0, 0)
	if err != nil {
		return nil, err
	}
	p := *(*unsafe.Pointer)(unsafe.Pointer(&addr)) // the view stays mapped for good
	return unsafe.Slice((*byte)(p), n), nil
}

var procUnmapView = syscall.NewLazyDLL("kernel32.dll").NewProc("UnmapViewOfFile")

// unmapFile releases a mapping made by mapFile; b must not be used after.
func UnmapFile(b []byte) {
	if len(b) > 0 {
		procUnmapView.Call(uintptr(unsafe.Pointer(&b[0])))
	}
}
