//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"radgin/i18n"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// shortcut makes a .lnk through the shell's own IShellLinkW, so any path
// works (the Windows Script Host fails on characters outside the ANSI code
// page, such as Japanese on an English Windows).
func shortcut(lnk, target string) error {
	os.MkdirAll(filepath.Dir(lnk), 0o755)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil {
		if e, ok := err.(syscall.Errno); !ok || e != 1 /* S_FALSE: already initialized */ {
			return fmt.Errorf("CoInitializeEx: %w", err)
		}
	}
	defer windows.CoUninitialize()

	clsidShellLink := windows.GUID{Data1: 0x00021401, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidShellLinkW := windows.GUID{Data1: 0x000214F9, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidPersistFile := windows.GUID{Data1: 0x0000010B, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}

	var link uintptr
	r, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidShellLink)), 0, 1, /* CLSCTX_INPROC_SERVER */
		uintptr(unsafe.Pointer(&iidShellLinkW)), uintptr(unsafe.Pointer(&link)))
	if r != 0 {
		return fmt.Errorf("ShellLink: 0x%x", r)
	}
	defer comCall(link, 2) // Release
	str := func(s string) uintptr { p, _ := syscall.UTF16PtrFromString(s); return uintptr(unsafe.Pointer(p)) }
	for _, c := range []struct {
		slot uintptr
		args []uintptr
	}{
		{20, []uintptr{str(target)}},                       // SetPath
		{9, []uintptr{str(filepath.Dir(target))}},          // SetWorkingDirectory
		{17, []uintptr{str(target), 0}},                    // SetIconLocation
		{7, []uintptr{str(i18n.Tf("%s を起動します", appName))}}, // SetDescription
	} {
		if hr := comCall(link, c.slot, c.args...); hr != 0 {
			return fmt.Errorf("IShellLink(%d): 0x%x", c.slot, hr)
		}
	}
	var pf uintptr
	if hr := comCall(link, 0, uintptr(unsafe.Pointer(&iidPersistFile)), uintptr(unsafe.Pointer(&pf))); hr != 0 {
		return fmt.Errorf("IPersistFile: 0x%x", hr)
	}
	defer comCall(pf, 2)
	if hr := comCall(pf, 6, str(lnk), 1); hr != 0 { // Save
		return i18n.Errorf("保存できません (0x%x): %s", hr, lnk)
	}
	return nil
}

var procCoCreateInstance = windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")

// comCall calls method slot of a COM object's vtable.
func comCall(obj uintptr, slot uintptr, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(unsafe.Pointer(obj))
	fn := *(*uintptr)(unsafe.Pointer(vtbl + slot*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r
}
