//go:build windows

package core

import (
	"os/exec"
	"strconv"
	"syscall"
)

// hideWindow keeps console programs (g++, gdb, the solution) from flashing a console window.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}

// killTree uses taskkill, which also ends the children (a shell's programs,
// the debuggee under an adapter...).
func killTree(pid int) {
	c := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid))
	hideWindow(c)
	c.Run()
}
