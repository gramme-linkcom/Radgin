package main

import (
	"runtime"
	"syscall"
	"unsafe"
)

// Dragging files from the tree out to other programs (Explorer, browsers,
// chat apps): the shell builds the data object, we only supply the drop
// source and run OLE's drag loop.

var (
	oleDLL              = syscall.NewLazyDLL("ole32.dll")
	procOleInitialize   = oleDLL.NewProc("OleInitialize")
	procDoDragDrop      = oleDLL.NewProc("DoDragDrop")
	procCoTaskMemFree   = oleDLL.NewProc("CoTaskMemFree")
	procSHParseName     = shell32.NewProc("SHParseDisplayName")
	procSHBindToParent  = shell32.NewProc("SHBindToParent")
	procGetCursorPos    = user32.NewProc("GetCursorPos")
	procWindowFromPoint = user32.NewProc("WindowFromPoint")
	procGetAncestor     = user32.NewProc("GetAncestor")

	dropSrc *comObj
	comKeep any // keeps what a COM call points to
)

type guid struct {
	a    uint32
	b, c uint16
	d    [8]byte
}

var (
	iidUnknown     = guid{0, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidDropSource  = guid{0x121, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidShellFolder = guid{0x214E6, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidDataObject  = guid{0x10E, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
)

type comObj struct{ vtbl *[5]uintptr }

func cursorOutside(hwnd uintptr) bool {
	var pt struct{ X, Y int32 }
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	w, _, _ := procWindowFromPoint.Call(uintptr(*(*int64)(unsafe.Pointer(&pt))))
	if w == 0 {
		return true
	}
	root, _, _ := procGetAncestor.Call(w, 2) // GA_ROOT
	return root != hwnd
}

func comCallU(obj uintptr, idx int, args ...uintptr) uintptr {
	vt := *(*uintptr)(unsafe.Pointer(obj))
	fn := *(*uintptr)(unsafe.Pointer(vt + uintptr(idx)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r
}

func newDropSource() *comObj {
	vt := new([5]uintptr)
	vt[0] = syscall.NewCallback(func(this, riid, ppv uintptr) uintptr {
		g := *(*guid)(unsafe.Pointer(riid))
		if g == iidUnknown || g == iidDropSource {
			*(*uintptr)(unsafe.Pointer(ppv)) = this
			return 0
		}
		*(*uintptr)(unsafe.Pointer(ppv)) = 0
		return 0x80004002 // E_NOINTERFACE
	})
	vt[1] = syscall.NewCallback(func(this uintptr) uintptr { return 1 })
	vt[2] = syscall.NewCallback(func(this uintptr) uintptr { return 1 })
	vt[3] = syscall.NewCallback(func(this, esc, keys uintptr) uintptr {
		switch {
		case uint32(esc) != 0:
			return 0x40101 // DRAGDROP_S_CANCEL
		case keys&1 == 0: // MK_LBUTTON released
			return 0x40100 // DRAGDROP_S_DROP
		}
		return 0
	})
	vt[4] = syscall.NewCallback(func(this, effect uintptr) uintptr {
		return 0x40102 // DRAGDROP_S_USEDEFAULTCURSORS
	})
	return &comObj{vt}
}

// fileDataObject is the shell's IDataObject for path (release it), 0 when
// there is none.
func fileDataObject(hwnd uintptr, path string) uintptr {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0
	}
	// on the heap: comCallU takes the addresses as plain numbers, which a
	// stack that grows (and moves) would leave behind
	v := &struct{ pidl, folder, child, data uintptr }{}
	comKeep = v
	if r, _, _ := procSHParseName.Call(uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&v.pidl)), 0, 0); r != 0 || v.pidl == 0 {
		return 0
	}
	defer procCoTaskMemFree.Call(v.pidl)
	if r, _, _ := procSHBindToParent.Call(v.pidl, uintptr(unsafe.Pointer(&iidShellFolder)), uintptr(unsafe.Pointer(&v.folder)), uintptr(unsafe.Pointer(&v.child))); r != 0 || v.folder == 0 {
		return 0
	}
	defer comCallU(v.folder, 2)
	// IShellFolder::GetUIObjectOf
	if r := comCallU(v.folder, 10, hwnd, 1, uintptr(unsafe.Pointer(&v.child)), uintptr(unsafe.Pointer(&iidDataObject)), 0, uintptr(unsafe.Pointer(&v.data))); r != 0 {
		return 0
	}
	return v.data
}

// dragFilesOut runs the drag of paths (all in one folder) out of the window.
// It must run on the window's thread and returns when the drop is done.
func dragFilesOut(hwnd uintptr, paths []string) {
	if len(paths) == 0 {
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	procOleInitialize.Call(0)
	if dropSrc == nil {
		dropSrc = newDropSource()
	}
	data := fileDataObject(hwnd, paths[0])
	if data == 0 {
		return
	}
	defer comCallU(data, 2)
	var effect uint32
	// copy only: a drop never removes the file from the project
	procDoDragDrop.Call(data, uintptr(unsafe.Pointer(dropSrc)), 1, uintptr(unsafe.Pointer(&effect)))
	// the drag loop ate the button release: tell the window, or it would
	// think the button is still held (stuck cursor, no clicks)
	var pt struct{ X, Y int32 }
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	user32.NewProc("ScreenToClient").Call(hwnd, uintptr(unsafe.Pointer(&pt)))
	user32.NewProc("PostMessageW").Call(hwnd, 0x0202, 0, uintptr(uint32(uint16(pt.X))|uint32(uint16(pt.Y))<<16)) // WM_LBUTTONUP
	runtime.KeepAlive(dropSrc)
}
