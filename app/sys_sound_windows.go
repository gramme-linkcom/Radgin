//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

var procPlaySound = syscall.NewLazyDLL("winmm.dll").NewProc("PlaySoundW")

// playWAV plays a WAV held in memory, without waiting; a new sound cuts the
// one playing. b must stay alive (the caller keeps it).
func playWAV(b []byte) {
	const sndAsync, sndNoDefault, sndMemory = 0x0001, 0x0002, 0x0004
	procPlaySound.Call(uintptr(unsafe.Pointer(&b[0])), 0, sndAsync|sndNoDefault|sndMemory)
}

// stopWAV stops the sound playing (before its memory is let go).
func stopWAV() { procPlaySound.Call(0, 0, 0) }
