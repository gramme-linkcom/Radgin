package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// A folder made outside Radgin (a terminal's mkdir) shows in the explorer
// by itself: the watch on the open folder drops the cached listings.
func TestTreeSeesOutsideChanges(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("change notifications are Windows only")
	}
	dir, err := os.MkdirTemp("", "radgin-watch")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	os.MkdirAll(filepath.Join(dir, "sub"), 0o755)
	u := memUI()
	u.initGen()
	u.gen.root = dir
	u.watchTree()
	defer func() {
		if u.gen.watchStop != nil {
			u.gen.watchStop()
		}
	}()
	before := len(u.listDir(dir))
	if before != 1 {
		t.Fatalf("listing has %d entries", before)
	}
	time.Sleep(100 * time.Millisecond)
	os.Mkdir(filepath.Join(dir, "made-outside"), 0o755)
	os.WriteFile(filepath.Join(dir, "sub", "deep.txt"), nil, 0o644) // under a subfolder too
	end := time.Now().Add(5 * time.Second)
	for time.Now().Before(end) {
		u.drain()
		if _, cached := u.gen.children[dir]; !cached {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if n := len(u.listDir(dir)); n != 2 {
		t.Fatalf("after mkdir the listing has %d entries, want 2", n)
	}
	// closing the folder stops the watch
	u.gen.root = ""
	u.watchTree()
	if u.gen.watchStop != nil {
		t.Error("still watching with no folder open")
	}
}
