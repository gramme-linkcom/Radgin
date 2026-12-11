//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The desktop is asked of Windows, not guessed from %USERPROFILE%.
func TestDesktopLinkIsRealDesktop(t *testing.T) {
	if !strings.HasSuffix(desktopLink(), `\Radgin.lnk`) || !filepath.IsAbs(desktopLink()) {
		t.Fatalf("desktopLink = %q", desktopLink())
	}
	if _, err := os.Stat(filepath.Dir(desktopLink())); err != nil {
		t.Fatalf("desktop folder missing: %v", err)
	}
}

func TestShortcutIsMade(t *testing.T) {
	dir := t.TempDir()
	lnk := filepath.Join(dir, "日本語 フォルダ", "Radgin.lnk")
	target := filepath.Join(os.Getenv("WINDIR"), "notepad.exe")
	if err := shortcut(lnk, target); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(lnk); err != nil || st.Size() == 0 {
		t.Fatalf("no shortcut: %v", err)
	}
}

// A running exe can be renamed on Windows but not replaced: inUse must
// still see it (an update failed with "Access is denied" when it did not).
func TestInUseRunningExe(t *testing.T) {
	src := filepath.Join(os.Getenv("SystemRoot"), "System32", "ping.exe")
	b, err := os.ReadFile(src)
	if err != nil {
		t.Skip(err)
	}
	exe := filepath.Join(t.TempDir(), "radgin.exe")
	os.WriteFile(exe, b, 0o755)
	if inUse(exe) {
		t.Fatal("in use before it runs")
	}
	c := exec.Command(exe, "-n", "30", "127.0.0.1")
	if err := c.Start(); err != nil {
		t.Skip(err)
	}
	time.Sleep(300 * time.Millisecond)
	used := inUse(exe)
	c.Process.Kill()
	c.Wait()
	if !used {
		t.Fatal("a running exe was not seen as in use")
	}
	time.Sleep(300 * time.Millisecond)
	if inUse(exe) {
		t.Fatal("still in use after it ended")
	}
}
