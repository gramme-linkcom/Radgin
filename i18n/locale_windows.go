package i18n

import (
	"syscall"
	"unsafe"
)

// systemLocale is the language of Windows' display ("ja-JP", "en-US").
func systemLocale() string {
	p := syscall.NewLazyDLL("kernel32.dll").NewProc("GetUserDefaultLocaleName")
	var buf [85]uint16
	n, _, _ := p.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:])
}
