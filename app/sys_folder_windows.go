package main

import (
	"errors"
	"runtime"
	"syscall"
	"unsafe"
)

// pickFolder shows Windows' "Select Folder" dialog (IFileOpenDialog with
// FOS_PICKFOLDERS). It blocks, so call it from its own goroutine.
func pickFolder(owner uintptr, title string) (string, error) {
	return pickPath(owner, title, true, "", "")
}

// pickFile shows the "Open" dialog for one existing file; filter is a
// pattern such as "*.exe" (shown as filterName), or empty for any file.
func pickFile(owner uintptr, title, filterName, filter string) (string, error) {
	return pickPath(owner, title, false, filterName, filter)
}

func pickPath(owner uintptr, title string, folder bool, filterName, filter string) (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ole32 := syscall.NewLazyDLL("ole32.dll")
	ole32.NewProc("CoInitializeEx").Call(0, 2) // COINIT_APARTMENTTHREADED
	defer ole32.NewProc("CoUninitialize").Call()

	clsid := syscall.GUID{Data1: 0xDC1C5A9C, Data2: 0xE88A, Data3: 0x4DDE, Data4: [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iid := syscall.GUID{Data1: 0xD57C7288, Data2: 0xD4AD, Data3: 0x4768, Data4: [8]byte{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}}
	var dlg unsafe.Pointer
	hr, _, _ := ole32.NewProc("CoCreateInstance").Call(uintptr(unsafe.Pointer(&clsid)), 0, 1, // CLSCTX_INPROC_SERVER
		uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&dlg)))
	if hr != 0 || dlg == nil {
		return "", errors.New(tr("選択ダイアログを開けません"))
	}
	defer comCall(dlg, 2) // Release

	var opts uint32
	comCall(dlg, 10, uintptr(unsafe.Pointer(&opts))) // GetOptions
	if folder {
		comCall(dlg, 9, uintptr(opts|0x20|0x40)) // SetOptions: FOS_PICKFOLDERS | FOS_FORCEFILESYSTEM
	} else {
		comCall(dlg, 9, uintptr(opts|0x40|0x1000)) // FOS_FORCEFILESYSTEM | FOS_FILEMUSTEXIST
		if filter != "" {
			n, _ := syscall.UTF16PtrFromString(filterName)
			p, _ := syscall.UTF16PtrFromString(filter)
			spec := [2]*uint16{n, p}                           // COMDLG_FILTERSPEC
			comCall(dlg, 4, 1, uintptr(unsafe.Pointer(&spec))) // SetFileTypes
		}
	}
	if t, err := syscall.UTF16PtrFromString(title); err == nil {
		comCall(dlg, 17, uintptr(unsafe.Pointer(t))) // SetTitle
	}
	if hr := comCall(dlg, 3, owner); hr != 0 { // Show
		return "", errCancelled
	}
	var item unsafe.Pointer
	if comCall(dlg, 20, uintptr(unsafe.Pointer(&item))) != 0 || item == nil { // GetResult
		return "", errCancelled
	}
	defer comCall(item, 2)
	var str *uint16
	if comCall(item, 5, 0x80058000, uintptr(unsafe.Pointer(&str))) != 0 || str == nil { // GetDisplayName(SIGDN_FILESYSPATH)
		return "", errors.New(tr("パスを取得できません"))
	}
	path := syscall.UTF16ToString(unsafe.Slice(str, 32768))
	ole32.NewProc("CoTaskMemFree").Call(uintptr(unsafe.Pointer(str)))
	return path, nil
}

var errCancelled = errors.New("cancelled")

// comCall calls method i of a COM object's vtable.
func comCall(obj unsafe.Pointer, i int, args ...uintptr) uintptr {
	vtbl := *(*unsafe.Pointer)(obj)
	fn := *(*uintptr)(unsafe.Add(vtbl, uintptr(i)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(obj)}, args...)...)
	return r
}
