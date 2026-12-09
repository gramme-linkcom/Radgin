//go:build !windows

package main

import "os/exec"

func flashWindow(hwnd uintptr) {}

func sysNotify(title, body string) { exec.Command("notify-send", title, body).Run() }
