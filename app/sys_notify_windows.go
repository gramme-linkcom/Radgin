package main

import (
	"os"
	"os/exec"
	"syscall"
	"unsafe"

	"radgin/core"
)

var procFlashWindowEx = syscall.NewLazyDLL("user32.dll").NewProc("FlashWindowEx")

type flashInfo struct {
	size    uint32
	hwnd    uintptr
	flags   uint32
	count   uint32
	timeout uint32
}

// flashWindow flashes the taskbar button until the window comes to front.
func flashWindow(hwnd uintptr) {
	const flashAll, flashTimerNoFG = 3, 12
	fi := flashInfo{hwnd: hwnd, flags: flashAll | flashTimerNoFG}
	fi.size = uint32(unsafe.Sizeof(fi))
	procFlashWindowEx.Call(uintptr(unsafe.Pointer(&fi)))
}

// The toast is shown by PowerShell (Windows' own notification API needs
// WinRT); the texts go in environment variables, never into the script.
const toastScript = `
$t=[Windows.UI.Notifications.ToastNotificationManager,Windows.UI.Notifications,ContentType=WindowsRuntime]
$x=[Windows.Data.Xml.Dom.XmlDocument,Windows.Data.Xml.Dom.XmlDocument,ContentType=WindowsRuntime]::new()
$x.LoadXml('<toast><visual><binding template="ToastGeneric"><text/><text/></binding></visual></toast>')
$n=$x.GetElementsByTagName('text')
$n.Item(0).InnerText=$env:RADGIN_TOAST_TITLE
$n.Item(1).InnerText=$env:RADGIN_TOAST_BODY
$a='{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\WindowsPowerShell\v1.0\powershell.exe'
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier($a).Show([Windows.UI.Notifications.ToastNotification]::new($x))
`

func sysNotify(title, body string) {
	c := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", toastScript)
	c.Env = append(os.Environ(), "RADGIN_TOAST_TITLE="+title, "RADGIN_TOAST_BODY="+body)
	core.HideWindow(c)
	c.Run()
}
