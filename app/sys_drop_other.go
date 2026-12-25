//go:build !windows

package main

func acceptDrops(hwnd uintptr, fn, over func(paths []string, x, y int)) {}
