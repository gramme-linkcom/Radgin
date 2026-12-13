package core

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExtractTypstZip(t *testing.T) {
	dir := t.TempDir()
	zp := filepath.Join(dir, "t.zip")
	f, _ := os.Create(zp)
	zw := zip.NewWriter(f)
	for name, body := range map[string]string{
		"typst-x/typst.exe":   "EXE",
		"typst-x/LICENSE":     "LIC",
		"typst-x/README.md":   "no",
		"../../evil.txt":      "evil",
		"typst-x/sub/NOTICE":  "NOT",
		"typst-x/../escape.x": "x",
	} {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	zw.Close()
	f.Close()

	out := filepath.Join(dir, "out")
	os.MkdirAll(out, 0o755)
	if err := extractTypstZip(zp, out); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"typst.exe": "EXE", "LICENSE": "LIC", "NOTICE": "NOT"} {
		b, err := os.ReadFile(filepath.Join(out, name))
		if err != nil || string(b) != want {
			t.Errorf("%s = %q, %v", name, b, err)
		}
	}
	ents, _ := os.ReadDir(out)
	if len(ents) != 3 {
		t.Errorf("only three files may be written, got %d", len(ents))
	}
	if _, err := os.Stat(filepath.Join(dir, "evil.txt")); err == nil {
		t.Error("a path outside the folder was written")
	}
	// a zip without typst.exe is refused
	zp2 := filepath.Join(dir, "t2.zip")
	f2, _ := os.Create(zp2)
	zw2 := zip.NewWriter(f2)
	w, _ := zw2.Create("README.md")
	w.Write([]byte("x"))
	zw2.Close()
	f2.Close()
	if err := extractTypstZip(zp2, t.TempDir()); err == nil {
		t.Error("a zip without typst.exe was accepted")
	}
}

// TestTypstCompile compiles with a real typst when one is installed.

func TestTypstInstall(t *testing.T) {
	if os.Getenv("NET") == "" {
		t.Skip("NET is not set")
	}
	dir := filepath.Join(t.TempDir(), "typst")
	t.Setenv("RADGIN_TYPST_DIR", dir)
	var last int64
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	tag, err := TypstInstall(ctx, func(done, total int64) { last = done })
	if err != nil {
		t.Fatal(err)
	}
	exe := TypstManagedExe()
	if exe == "" || last < 1<<20 {
		t.Fatalf("exe=%q downloaded=%d", exe, last)
	}
	if v := TypstVersion(exe); !strings.HasPrefix(v, "typst ") || !strings.Contains(v, strings.TrimPrefix(tag, "v")) {
		t.Errorf("version %q for tag %q", v, tag)
	}
	if _, err := os.Stat(filepath.Join(dir, "LICENSE")); err != nil {
		t.Error("LICENSE was not kept")
	}
	// installing again over the copy works
	if _, err := TypstInstall(ctx, nil); err != nil {
		t.Errorf("second install: %v", err)
	}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".new") || strings.HasSuffix(e.Name(), ".old") || strings.HasPrefix(e.Name(), "download-") {
			t.Errorf("left behind: %s", e.Name())
		}
	}
}
