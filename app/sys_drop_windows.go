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
// point (client pixels) they were dropped at, over the same while they are
// dragged over the window (nil when they left). Call on the window's thread.
//
// WM_DROPFILES tells only of the drop itself. The OLE way (sys_droptarget)
// tells of the drag, too, and takes precedence; WM_DROPFILES is for when it
// cannot be had.
func acceptDrops(hwnd uintptr, fn, over func(paths []string, x, y int)) {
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
	registerDropTarget(hwnd, fn, over)
}

// hdropPaths reads the paths of an HDROP.
func hdropPaths(h uintptr) []string {
	n, _, _ := procDragQueryFile.Call(h, 0xFFFFFFFF, 0, 0)
	var paths []string
	for i := uintptr(0); i < n; i++ {
		l, _, _ := procDragQueryFile.Call(h, i, 0, 0)
		buf := make([]uint16, l+1)
		procDragQueryFile.Call(h, i, uintptr(unsafe.Pointer(&buf[0])), l+1)
		paths = append(paths, syscall.UTF16ToString(buf))
	}
	return paths
}

func dropWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	if msg == wmDropFiles {
		h := wp
		paths := hdropPaths(h)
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
