package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"radgin/core"
)

// pump runs what the background work posted, as the frame loop does.
func pump(u *UI, until func() bool) bool {
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); { // long: the PC may be busy
		u.qmu.Lock()
		q := u.queue
		u.queue = nil
		u.qmu.Unlock()
		for _, f := range q {
			f()
		}
		if until() {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}

func TestFormatTab(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "a.go")
	os.WriteFile(p, []byte("package main\nfunc  main( ){\nx:=1\n_=x}\n"), 0o644)
	u := memUI()
	u.setRoot(root)
	u.openPath(p)
	tab := u.curTab()
	u.formatCmd()
	if !pump(u, func() bool { return strings.Contains(tab.ed.Text(), "\tx := 1") }) {
		t.Fatalf("not formatted: %q", tab.ed.Text())
	}
	if tab.ed.Buf.Version == tab.saved {
		t.Error("formatting should leave the tab changed")
	}
}

func TestFormatOnSave(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "a.json")
	os.WriteFile(p, []byte(`{"a":1}`), 0o644)
	u := memUI()
	u.cfg.FormatOnSave = true
	u.setRoot(root)
	u.openPath(p)
	u.genSave(false)
	ok := pump(u, func() bool {
		b, _ := os.ReadFile(p)
		return string(b) == "{\n  \"a\": 1\n}\n"
	})
	if !ok {
		b, _ := os.ReadFile(p)
		t.Fatalf("saved text: %q", b)
	}

	// the same file, with the setting off, is written as it is
	u2 := memUI()
	u2.setRoot(root)
	os.WriteFile(p, []byte(`{"b":2}`), 0o644)
	u2.openPath(p)
	u2.genSave(false)
	time.Sleep(50 * time.Millisecond)
	if b, _ := os.ReadFile(p); string(b) != `{"b":2}` {
		t.Errorf("written without being asked: %q", b)
	}
}

func TestFormatCpp(t *testing.T) {
	if !core.CanFormat("a.cpp") {
		t.Skip("no clang-format")
	}
	out, err := core.Format("a.cpp", "int main( ){int x=1;return x;}\n")
	if err != nil || !strings.Contains(out, "int x = 1;") {
		t.Fatalf("%q %v", out, err)
	}
}
