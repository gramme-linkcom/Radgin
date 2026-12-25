//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

// The test binary run again as a child process (see childProcess).
func TestExitChild(t *testing.T) {
	switch os.Getenv("RADGIN_TEST_CHILD") {
	case "exit":
		exitNow(7)
	case "sleep":
		time.Sleep(time.Minute)
	}
}

func childProcess(t *testing.T, what string, flags uint32) *exec.Cmd {
	t.Helper()
	c := exec.Command(os.Args[0], "-test.run=^TestExitChild$")
	c.Env = append(os.Environ(), "RADGIN_TEST_CHILD="+what)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: flags}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Process.Kill(); c.Wait() })
	return c
}

// ownedBy takes the lock under a name of its own and writes pid as the owner.
func ownedBy(t *testing.T, pid int) {
	t.Helper()
	t.Setenv("RADGIN_MULTI", "")
	old := instanceName
	instanceName = fmt.Sprintf(`Local\Radgin.Test.%d.%s`, os.Getpid(), t.Name())
	if !claimSingleInstance() {
		t.Fatal("the first claim was refused")
	}
	h, view := instanceMap, instanceView
	setInstanceOwner(view, uint32(pid))
	t.Cleanup(func() {
		releaseInstance()
		kernel32.NewProc("UnmapViewOfFile").Call(view)
		syscall.CloseHandle(syscall.Handle(h))
		instanceName = old
	})
}

func TestExitNow(t *testing.T) {
	c := childProcess(t, "exit", 0)
	c.Wait()
	if got := c.ProcessState.ExitCode(); got != 7 {
		t.Fatalf("exit code %d, want 7", got)
	}
}

// A Radgin stuck in ExitProcess has one thread and no window. The next
// launch ends it and starts.
func TestLaunchEndsStuckProcess(t *testing.T) {
	const createSuspended = 0x4 // one thread, like the stuck one
	c := childProcess(t, "sleep", createSuspended)
	ownedBy(t, c.Process.Pid)
	if !claimSingleInstance() {
		t.Fatal("the stuck process still blocks the launch")
	}
	if got := instanceOwner(instanceView); got != uint32(os.Getpid()) {
		t.Errorf("owner %d, want this process", got)
	}
	done := make(chan struct{})
	go func() { c.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("the stuck process is still there")
	}
}

// A Radgin that is still starting keeps the lock and is left alone.
func TestLaunchLeavesStartingProcess(t *testing.T) {
	c := childProcess(t, "sleep", 0)
	ownedBy(t, c.Process.Pid)
	if claimSingleInstance() {
		t.Error("a second Radgin started next to one that is starting")
	}
	if _, n := processInfo(uint32(c.Process.Pid)); n == 0 {
		t.Error("the starting process was ended")
	}
}

// After releaseInstance the lock is free although the process still runs.
func TestReleasedInstanceIsFree(t *testing.T) {
	ownedBy(t, 0)
	start := time.Now()
	if !claimSingleInstance() {
		t.Fatal("a released lock still blocks the launch")
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("took %v", d)
	}
}
