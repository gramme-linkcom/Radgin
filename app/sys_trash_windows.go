package main

import (
	"errors"
	"os/exec"
	"syscall"
	"unsafe"
)

var procSHFileOp = syscall.NewLazyDLL("shell32.dll").NewProc("SHFileOperationW")

type shFileOp struct {
	hwnd     uintptr
	fn       uint32
	from, to *uint16
	flags    uint16
	aborted  int32
	mappings uintptr
	title    *uint16
}

// moveToTrash moves a file or folder to the recycle bin.
var moveToTrash = trashPath // tests swap it, so nothing of theirs goes to the real recycle bin

func trashPath(path string) error {
	p, err := syscall.UTF16FromString(path)
	if err != nil {
		return err
	}
	p = append(p, 0) // the list ends with two NULs
	const foDelete, fofSilent, fofNoConfirm, fofAllowUndo, fofNoErrUI = 3, 0x4, 0x10, 0x40, 0x400
	op := shFileOp{fn: foDelete, from: &p[0], flags: fofSilent | fofNoConfirm | fofAllowUndo | fofNoErrUI}
	r, _, _ := procSHFileOp.Call(uintptr(unsafe.Pointer(&op)))
	if r != 0 {
		return errors.New(tr("ごみ箱に移せませんでした（使用中かもしれません）"))
	}
	if op.aborted != 0 {
		return errors.New(tr("取り消されました"))
	}
	return nil
}

// revealInExplorer opens Explorer with path selected.
func revealInExplorer(path string) {
	c := exec.Command("explorer.exe")
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	c.Start()
}

// openFolder opens dir in Explorer.
func openFolder(dir string) {
	c := exec.Command("explorer.exe")
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe "` + dir + `"`}
	c.Start()
}
