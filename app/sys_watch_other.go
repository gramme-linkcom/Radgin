//go:build !windows

package main

// watchDirs: no change notifications here; the refresh button still works.
func watchDirs(dirs []string, changed func()) (stop func()) { return func() {} }
