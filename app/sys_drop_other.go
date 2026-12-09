//go:build !windows

package main

func acceptDrops(hwnd uintptr, fn func(paths []string, x, y int)) {}
