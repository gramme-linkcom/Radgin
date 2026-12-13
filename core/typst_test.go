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

func TestParseTypstDiags(t *testing.T) {
	in := `\\?\C:\work\proj\<stdin>:1:5: error: unknown variable: foo
\\?\C:\work\proj\<stdin>:3:0: warning: unknown font family: nosuchfont
\\?\C:\work\proj\sub\inc.typ:7:2: error: expected expression
  hint: something
`
	ds, other := ParseTypstDiags(in)
	if len(ds) != 2 {
		t.Fatalf("diags = %+v", ds)
	}
	// typst counts columns from 0; the editor takes them from 1
	if ds[0].Line != 1 || ds[0].Col != 6 || ds[0].Severity != "error" || ds[0].Message != "unknown variable: foo" {
		t.Errorf("first = %+v", ds[0])
	}
	if ds[1].Severity != "warning" || ds[1].Line != 3 || ds[1].Col != 1 {
		t.Errorf("second = %+v", ds[1])
	}
	if other != "inc.typ:7: expected expression" {
		t.Errorf("other = %q", other)
	}
	if ds, other := ParseTypstDiags("nothing to see\n"); ds != nil || other != "" {
		t.Errorf("no diagnostics expected, got %+v %q", ds, other)
	}
}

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
func TestTypstCompile(t *testing.T) {
	exe := os.Getenv("RADGIN_TYPST")
	if exe == "" {
		exe = TypstExe()
	}
	if exe == "" {
		t.Skip("typst is not installed")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "inc.typ"), []byte("included text\n"), 0o644)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	out := filepath.Join(dir, "a.pdf")
	r, err := TypstCompile(ctx, exe, dir, []byte("= こんにちは\n#include \"inc.typ\"\n"), out)
	if err != nil || !r.OK || len(r.Diags) != 0 {
		t.Fatalf("good document: %+v, %v", r, err)
	}
	if b, _ := os.ReadFile(out); !strings.HasPrefix(string(b), "%PDF") {
		t.Errorf("not a PDF: %q", b[:min(len(b), 8)])
	}

	r, err = TypstCompile(ctx, exe, dir, []byte("abc #foo\n"), filepath.Join(dir, "b.pdf"))
	if err != nil || r.OK || len(r.Diags) != 1 {
		t.Fatalf("bad document: %+v, %v", r, err)
	}
	if d := r.Diags[0]; d.Line != 1 || d.Col != 6 || d.Severity != "error" {
		t.Errorf("diagnostic = %+v", d)
	}

	// an error inside an included file is reported as "other"
	os.WriteFile(filepath.Join(dir, "bad.typ"), []byte("#nope(1)\n"), 0o644)
	r, err = TypstCompile(ctx, exe, dir, []byte("#include \"bad.typ\"\n"), filepath.Join(dir, "c.pdf"))
	if err != nil || r.OK || r.Other == "" || len(r.Diags) != 0 {
		t.Errorf("included error: %+v, %v", r, err)
	}
}

// TestTypstInstall downloads the real release (NET=1 go test ./core).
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
