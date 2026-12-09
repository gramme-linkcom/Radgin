//go:build !windows

package main

func cursorOutside(hwnd uintptr) bool           { return false }
func dragFilesOut(hwnd uintptr, paths []string) {}
