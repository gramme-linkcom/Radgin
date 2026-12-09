package jupyter

import (
	"os/exec"
	"strconv"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// setupInterrupt gives the kernel an event to watch (JPY_INTERRUPT_EVENT,
// as Jupyter does on Windows); setting it interrupts the running code.
func setupInterrupt(c *exec.Cmd) func() {
	sa := &windows.SecurityAttributes{InheritHandle: 1}
	sa.Length = uint32(unsafeSizeofSA())
	h, err := windows.CreateEvent(sa, 0, 0, nil)
	if err != nil {
		return nil
	}
	c.Env = append(c.Env, "JPY_INTERRUPT_EVENT="+strconv.FormatUint(uint64(h), 10))
	if c.SysProcAttr == nil {
		c.SysProcAttr = &syscall.SysProcAttr{}
	}
	c.SysProcAttr.AdditionalInheritedHandles = append(c.SysProcAttr.AdditionalInheritedHandles, syscall.Handle(h))
	return func() { windows.SetEvent(h) }
}

func unsafeSizeofSA() uintptr { return unsafe.Sizeof(windows.SecurityAttributes{}) }
