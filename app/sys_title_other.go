//go:build !windows

package main

import "gioui.org/io/event"

func nativeWindow(ev event.Event) (uintptr, bool) { return 0, false }

func setNativeTitle(hwnd uintptr, t string) bool { return false }
