package main

import (
	"syscall"
	"unsafe"

	"gioui.org/app"
	"gioui.org/io/event"
)

// nativeWindow picks the window handle out of Gio's view event.
func nativeWindow(ev event.Event) (uintptr, bool) {
	if e, ok := ev.(app.Win32ViewEvent); ok {
		return e.HWND, true
	}
	return 0, false
}

var procSetWindowText = syscall.NewLazyDLL("user32.dll").NewProc("SetWindowTextW")

// setNativeTitle changes only the caption text. Going through
// app.Window.Option re-applies the whole window configuration, which
// ends in ShowWindow(SW_SHOWNORMAL) and pulls the window to the front
// every time the title changes (e.g. the unsaved mark after an autosave).
func setNativeTitle(hwnd uintptr, t string) bool {
	if hwnd == 0 {
		return false
	}
	p, err := syscall.UTF16PtrFromString(t)
	if err != nil {
		return false
	}
	r, _, _ := procSetWindowText.Call(hwnd, uintptr(unsafe.Pointer(p)))
	return r != 0
}
