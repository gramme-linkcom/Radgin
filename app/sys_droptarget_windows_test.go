//go:build windows

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
	"unsafe"
)

// A drag over the window, as OLE calls it, with a real file object of the
// shell.
func TestOLEDropTarget(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if r, _, _ := procOleInitialize.Call(0); int32(r) < 0 {
		t.Skipf("OleInitialize: %x", r)
	}
	file := filepath.Join(t.TempDir(), "日本語 a.txt")
	os.WriteFile(file, nil, 0o644)
	data := fileDataObject(0, file)
	if data == 0 {
		t.Fatal("no data object")
	}
	defer comCallU(data, 2)
	got := make(chan string, 10)
	say := func(what string) func([]string, int, int) {
		return func(p []string, x, y int) {
			if len(p) == 1 && sameFileOnDisk(p[0], file) && x == 30 && y == -40 {
				got <- what + " file"
			} else if p == nil {
				got <- what + " nil"
			} else {
				got <- what + " wrong"
				t.Errorf("%s: %q %d %d", what, p, x, y)
			}
		}
	}
	want := func(s string) {
		t.Helper()
		select {
		case g := <-got:
			if g != s {
				t.Fatalf("got %q, want %q", g, s)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no %q", s)
		}
	}
	tg := newDropTarget(0, say("drop"), say("over")) // no window: the points stay as they are
	obj := uintptr(unsafe.Pointer(tg))
	x, y := int32(30), int32(-40)
	pt := uintptr(uint64(uint32(x)) | uint64(uint32(y))<<32)
	effect := new(uint32)
	comKeep = effect // on the heap: a growing stack would move it
	call := func(idx int, args ...uintptr) {
		t.Helper()
		if r := comCallU(obj, idx, args...); r != 0 {
			t.Fatalf("call %d: %x", idx, r)
		}
	}
	e := uintptr(unsafe.Pointer(effect))
	*effect = 7 // copy, move and link are offered
	call(3, data, 1, pt, e)
	want("over file")
	if *effect != dropEffectCopy {
		t.Errorf("effect %d", *effect)
	}
	*effect = 2 // only "move" is offered: refused, or the files would be deleted
	call(4, 1, pt, e)
	if *effect != 0 {
		t.Errorf("effect %d for move", *effect)
	}
	call(5)
	want("over nil")
	*effect = 7
	call(3, data, 1, pt, e)
	want("over file")
	*effect = 7
	call(6, data, 0, pt, e)
	want("drop file")
	runtime.KeepAlive(tg)
	runtime.KeepAlive(effect)
}

// sameFileOnDisk: the temp folder may be given by its short name (RUNNER~1),
// and the shell answers with the long one.
func sameFileOnDisk(a, b string) bool {
	x, err1 := os.Stat(a)
	y, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(x, y)
}
