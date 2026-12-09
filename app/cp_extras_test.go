package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExpandACL(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "atcoder", "internal"), 0o755)
	os.WriteFile(filepath.Join(dir, "atcoder", "dsu"), []byte("#include \"atcoder/internal/x\"\nstruct dsu{};"), 0o644)
	os.WriteFile(filepath.Join(dir, "atcoder", "internal", "x"), []byte("int x;"), 0o644)
	out, n, err := expandACL("#include <atcoder/dsu>\n#include <atcoder/internal/x>\nint main(){}", dir)
	if err != nil || n != 2 || strings.Count(out, "int x;") != 1 || !strings.Contains(out, "struct dsu{};") {
		t.Fatalf("%d %v\n%s", n, err, out)
	}
}
