//go:build !windows

package main

const titleSuffix = " — Radgin"

func claimSingleInstance() bool { return true }

func releaseInstance() {}
