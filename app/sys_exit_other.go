//go:build !windows

package main

import "os"

func exitNow(code int) { os.Exit(code) }
