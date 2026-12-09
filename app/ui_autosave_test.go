package main

import (
	"testing"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
)

func TestAutoSaveMarkWaitsForTheTextToSettle(t *testing.T) {
	var ops op.Ops
	t0 := time.Unix(1000, 0)
	at := func(d time.Duration) layout.Context { return layout.Context{Ops: &ops, Now: t0.Add(d)} }
	var m autoSaveMark
	if m.due(at(0), 5) {
		t.Fatal("saved at once")
	}
	if m.due(at(800*time.Millisecond), 6) { // typed again
		t.Fatal("saved while typing")
	}
	if m.due(at(1500*time.Millisecond), 6) {
		t.Fatal("saved 0.7 s after the last change")
	}
	if !m.due(at(1900*time.Millisecond), 6) {
		t.Fatal("not saved a second after the last change")
	}
	if m.due(at(3*time.Second), 6) {
		t.Fatal("the same version written twice (a failed write retried)")
	}
	m.due(at(4*time.Second), 7)
	if !m.due(at(5*time.Second), 7) {
		t.Fatal("a later change not saved")
	}
}
