//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
