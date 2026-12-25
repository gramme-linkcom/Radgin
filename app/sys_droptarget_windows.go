package main

import (
	"syscall"
	"unsafe"
)

// Files dragged over the window from other programs, by OLE: an IDropTarget
// that hands the paths and the pointer on while the drag goes on, so the tree
// can show where the files would go. The shell's helper keeps the picture of
// the files under the pointer.

var (
	procRegisterDragDrop = oleDLL.NewProc("RegisterDragDrop")
	procReleaseStgMedium = oleDLL.NewProc("ReleaseStgMedium")
	procCoCreateInstance = oleDLL.NewProc("CoCreateInstance")
	iidDropTarget        = guid{0x122, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	clsidDragDropHelper  = guid{0x4657278A, 0x411B, 0x11D2, [8]byte{0x83, 0x9A, 0, 0xC0, 0x4F, 0xD9, 0x18, 0xD0}}
	iidDropTargetHelper  = guid{0x4657278B, 0x411B, 0x11D2, [8]byte{0x83, 0x9A, 0, 0xC0, 0x4F, 0xD9, 0x18, 0xD0}}
	theDropTarget        *dropTargetObj
	dropEffectCopy       uint32 = 1
	dropEffectLink       uint32 = 4
)

type point32 struct{ X, Y int32 }

// dropTargetObj is the COM object: its table of functions first. Everything
// in it belongs to the window's thread. The structs the calls fill in are
// part of it, so that they lie on the heap (see fileDataObject).
type dropTargetObj struct {
	vtbl     *[7]uintptr
	hwnd     uintptr
	helper   uintptr // IDropTargetHelper, 0 when there is none
	events   chan func()
	fn, over func(paths []string, x, y int)

	paths []string // of the drag over the window
	last  point32
	pt    point32 // for the calls
	fmt   struct {
		format uint16
		device uintptr
		aspect uint32
		index  int32
		tymed  uint32
	}
	med struct {
		tymed  uint32
		handle uintptr
		unk    uintptr
	}
}

// registerDropTarget starts taking drags over hwnd; it reports whether that
// was possible. Call on the window's thread.
func registerDropTarget(hwnd uintptr, fn, over func(paths []string, x, y int)) bool {
	if r, _, _ := procOleInitialize.Call(0); int32(r) < 0 {
		return false
	}
	t := newDropTarget(hwnd, fn, over)
	if r, _, _ := procRegisterDragDrop.Call(hwnd, uintptr(unsafe.Pointer(t))); r != 0 {
		return false
	}
	theDropTarget = t // OLE holds it: keep it from the collector
	return true
}

func newDropTarget(hwnd uintptr, fn, over func(paths []string, x, y int)) *dropTargetObj {
	t := &dropTargetObj{hwnd: hwnd, fn: fn, over: over, events: make(chan func(), 256)}
	procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidDragDropHelper)), 0, 1, /* in process */
		uintptr(unsafe.Pointer(&iidDropTargetHelper)), uintptr(unsafe.Pointer(&t.helper)))
	// handed on in order, and never waiting for the UI on the window's thread
	go func() {
		for f := range t.events {
			f()
		}
	}()
	t.vtbl = &[7]uintptr{
		syscall.NewCallback(func(this, riid, ppv uintptr) uintptr {
			if g := *(*guid)(unsafe.Pointer(riid)); g == iidUnknown || g == iidDropTarget {
				*(*uintptr)(unsafe.Pointer(ppv)) = this
				return 0
			}
			*(*uintptr)(unsafe.Pointer(ppv)) = 0
			return 0x80004002 // E_NOINTERFACE
		}),
		syscall.NewCallback(func(this uintptr) uintptr { return 1 }),
		syscall.NewCallback(func(this uintptr) uintptr { return 1 }),
		syscall.NewCallback(func(this, data, keys, pt, effect uintptr) uintptr { // DragEnter
			t.paths = t.read(data)
			e := t.effect(effect)
			t.move(pt, true)
			if t.helper != 0 {
				t.pt = screenPoint(pt)
				comCallU(t.helper, 3, t.hwnd, data, uintptr(unsafe.Pointer(&t.pt)), e)
			}
			return 0
		}),
		syscall.NewCallback(func(this, keys, pt, effect uintptr) uintptr { // DragOver
			e := t.effect(effect)
			t.move(pt, false)
			if t.helper != 0 {
				t.pt = screenPoint(pt)
				comCallU(t.helper, 5, uintptr(unsafe.Pointer(&t.pt)), e)
			}
			return 0
		}),
		syscall.NewCallback(func(this uintptr) uintptr { // DragLeave
			t.paths = nil
			t.events <- func() { t.over(nil, 0, 0) }
			if t.helper != 0 {
				comCallU(t.helper, 4)
			}
			return 0
		}),
		syscall.NewCallback(func(this, data, keys, pt, effect uintptr) uintptr { // Drop
			e := t.effect(effect)
			if t.helper != 0 {
				t.pt = screenPoint(pt)
				comCallU(t.helper, 6, data, uintptr(unsafe.Pointer(&t.pt)), e)
			}
			paths, p := t.paths, t.client(pt)
			t.paths = nil
			if len(paths) > 0 && e != 0 {
				t.events <- func() { t.fn(paths, int(p.X), int(p.Y)) }
			} else {
				t.events <- func() { t.over(nil, 0, 0) }
			}
			return 0
		}),
	}
	return t
}

// screenPoint unpacks a POINTL passed by value.
func screenPoint(pt uintptr) point32 {
	return point32{int32(uint32(pt)), int32(uint32(uint64(pt) >> 32))}
}

func (t *dropTargetObj) client(pt uintptr) point32 {
	t.pt = screenPoint(pt)
	user32.NewProc("ScreenToClient").Call(t.hwnd, uintptr(unsafe.Pointer(&t.pt)))
	return t.pt
}

// effect answers what a drop would do. Never "move", even when that is all
// the other program offers: it would then delete its files, although the user
// has yet to choose between copying and moving here.
func (t *dropTargetObj) effect(p uintptr) uintptr {
	e := (*uint32)(unsafe.Pointer(p))
	switch allowed := *e; {
	case len(t.paths) == 0:
		*e = 0
	case allowed&dropEffectCopy != 0:
		*e = dropEffectCopy
	default:
		*e = allowed & dropEffectLink
	}
	return uintptr(*e)
}

// move hands the pointer's place on when it changed.
func (t *dropTargetObj) move(pt uintptr, enter bool) {
	p := t.client(pt)
	if len(t.paths) == 0 || p == t.last && !enter {
		return
	}
	t.last = p
	paths := t.paths
	select {
	case t.events <- func() { t.over(paths, int(p.X), int(p.Y)) }:
	default: // the UI is far behind; the next move will do
	}
}

// read returns the paths of the files in an IDataObject.
func (t *dropTargetObj) read(data uintptr) []string {
	t.fmt.format, t.fmt.device, t.fmt.aspect, t.fmt.index, t.fmt.tymed = 15 /* CF_HDROP */, 0, 1, -1, 1 /* HGLOBAL */
	t.med.tymed, t.med.handle, t.med.unk = 0, 0, 0
	if r := comCallU(data, 3, uintptr(unsafe.Pointer(&t.fmt)), uintptr(unsafe.Pointer(&t.med))); r != 0 || t.med.handle == 0 {
		return nil
	}
	defer procReleaseStgMedium.Call(uintptr(unsafe.Pointer(&t.med)))
	return hdropPaths(t.med.handle)
}
