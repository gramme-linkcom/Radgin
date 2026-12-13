package main

import "strings"

// pickOrType asks for a file (or, with folder, a folder) with the system
// dialog and hands the path to use on the UI thread. Where there is no
// dialog it asks for the path to be typed (hint). Cancelling does nothing.
func (u *UI) pickOrType(folder bool, title, filterName, filter, hint string, use func(path string)) {
	hwnd := u.hwnd
	go func() {
		var p string
		var err error
		if folder {
			p, err = pickFolder(hwnd, title)
		} else {
			p, err = pickFile(hwnd, title, filterName, filter)
		}
		if err == errCancelled {
			return
		}
		u.post(func() {
			if err == nil {
				use(p)
				return
			}
			u.askText(hint, "", func(s string) {
				if s = strings.Trim(strings.TrimSpace(s), `"`); s != "" {
					use(s)
				}
			})
		})
	}()
}
