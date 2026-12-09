package main

import (
	"syscall"
	"unsafe"
)

// Files dropped from Explorer. Gio does not take drops from other programs,
// so the window procedure is wrapped to catch WM_DROPFILES.

var (
	shell32           = syscall.NewLazyDLL("shell32.dll")
	procSetWindowLong = user32.NewProc("SetWindowLongPtrW")
	procCallWndProc   = user32.NewProc("CallWindowProcW")
	procDragAccept    = shell32.NewProc("DragAcceptFiles")
	procDragQueryFile = shell32.NewProc("DragQueryFileW")
	procDragQueryPt   = shell32.NewProc("DragQueryPoint")
	procDragFinish    = shell32.NewProc("DragFinish")

	dropOldProc uintptr
	dropFunc    func(paths []string, x, y int)
	dropCB      uintptr
)

const (
	wmDropFiles = 0x0233
	gwlpWndProc = ^uintptr(3) // -4
)

// acceptDrops makes hwnd take dropped files; fn gets their paths and the
// point (client pixels) they were dropped at. Call on the window's thread.
func acceptDrops(hwnd uintptr, fn func(paths []string, x, y int)) {
	if hwnd == 0 || dropOldProc != 0 {
		return
	}
	dropFunc = fn
	dropCB = syscall.NewCallback(dropWndProc)
	old, _, _ := procSetWindowLong.Call(hwnd, gwlpWndProc, dropCB)
	if old == 0 {
		return
	}
	dropOldProc = old
	procDragAccept.Call(hwnd, 1)
}

func dropWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	if msg == wmDropFiles {
		h := wp
		n, _, _ := procDragQueryFile.Call(h, 0xFFFFFFFF, 0, 0)
		var paths []string
		for i := uintptr(0); i < n; i++ {
			l, _, _ := procDragQueryFile.Call(h, i, 0, 0)
			buf := make([]uint16, l+1)
			procDragQueryFile.Call(h, i, uintptr(unsafe.Pointer(&buf[0])), l+1)
			paths = append(paths, syscall.UTF16ToString(buf))
		}
		var pt struct{ X, Y int32 }
		procDragQueryPt.Call(h, uintptr(unsafe.Pointer(&pt)))
		procDragFinish.Call(h)
		if len(paths) > 0 && dropFunc != nil {
			go dropFunc(paths, int(pt.X), int(pt.Y)) // never block the window thread
		}
		return 0
	}
	r, _, _ := procCallWndProc.Call(dropOldProc, hwnd, msg, wp, lp)
	return r
}
