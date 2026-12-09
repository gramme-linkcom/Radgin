package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCopyPathAndNames(t *testing.T) {
	d := t.TempDir()
	src := filepath.Join(d, "src")
	os.MkdirAll(filepath.Join(src, "sub"), 0o755)
	os.WriteFile(filepath.Join(src, "a.txt"), []byte("A"), 0o644)
	os.WriteFile(filepath.Join(src, "sub", "b.go"), []byte("B"), 0o644)
	dst := filepath.Join(d, "dst")
	os.Mkdir(dst, 0o755)
	if err := copyPath(src, filepath.Join(dst, "src")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "src", "sub", "b.go")); string(b) != "B" {
		t.Fatal("folder not copied")
	}
	if p := freeName(filepath.Join(dst, "src")); p != filepath.Join(dst, "src (2)") {
		t.Fatal(p)
	}
	if p := freeName(filepath.Join(src, "a.txt")); p != filepath.Join(src, "a (2).txt") {
		t.Fatal(p)
	}
	if !inside(filepath.Join(src, "sub"), src) || inside(src+"x", src) || !inside(src, src) {
		t.Fatal("inside")
	}
}
