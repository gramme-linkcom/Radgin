//go:build windows

package main

import (
	"time"

	"golang.org/x/sys/windows"
)

// watchDirs calls changed (on its own goroutine) when files or folders are
// added, removed or renamed anywhere under dirs, at most every 300 ms. It
// uses Windows' change notifications: nothing is read or polled while
// nothing changes. stop ends it.
func watchDirs(dirs []string, changed func()) (stop func()) {
	quit, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return func() {}
	}
	hs := []windows.Handle{quit}
	for _, d := range dirs {
		h, err := windows.FindFirstChangeNotification(d, true,
			windows.FILE_NOTIFY_CHANGE_FILE_NAME|windows.FILE_NOTIFY_CHANGE_DIR_NAME)
		if err == nil {
			hs = append(hs, h)
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() {
			for _, h := range hs[1:] {
				windows.FindCloseChangeNotification(h)
			}
			windows.CloseHandle(quit)
		}()
		if len(hs) == 1 {
			windows.WaitForSingleObject(quit, windows.INFINITE)
			return
		}
		for {
			i, err := windows.WaitForMultipleObjects(hs, false, windows.INFINITE)
			if err != nil || i == windows.WAIT_OBJECT_0 || i >= windows.WAIT_OBJECT_0+uint32(len(hs)) {
				return
			}
			// a burst (an unzip, a build) is one change: wait it out a little
			if r, _ := windows.WaitForSingleObject(quit, 300); r == windows.WAIT_OBJECT_0 {
				return
			}
			for _, h := range hs[1:] {
				windows.FindNextChangeNotification(h)
			}
			changed()
		}
	}()
	return func() {
		windows.SetEvent(quit)
		select {
		case <-done:
		case <-time.After(time.Second):
		}
	}
}
