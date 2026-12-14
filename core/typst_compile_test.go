package core

import (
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
	ds, other := ParseTypstDiags(in, "")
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
	if ds, other := ParseTypstDiags("nothing to see\n", ""); ds != nil || other != "" {
		t.Errorf("no diagnostics expected, got %+v %q", ds, other)
	}
}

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
	r, err := TypstCompile(ctx, TypstJob{Exe: exe, Root: dir, Src: []byte("= こんにちは\n#include \"inc.typ\"\n"), Out: out})
	if err != nil || !r.OK || len(r.Diags) != 0 {
		t.Fatalf("good document: %+v, %v", r, err)
	}
	if b, _ := os.ReadFile(out); !strings.HasPrefix(string(b), "%PDF") {
		t.Errorf("not a PDF: %q", b[:min(len(b), 8)])
	}

	r, err = TypstCompile(ctx, TypstJob{Exe: exe, Root: dir, Src: []byte("abc #foo\n"), Out: filepath.Join(dir, "b.pdf")})
	if err != nil || r.OK || len(r.Diags) != 1 {
		t.Fatalf("bad document: %+v, %v", r, err)
	}
	if d := r.Diags[0]; d.Line != 1 || d.Col != 6 || d.Severity != "error" {
		t.Errorf("diagnostic = %+v", d)
	}

	// the files the document read are listed (also when it failed)
	r, err = TypstCompile(ctx, TypstJob{Exe: exe, Root: dir, Src: []byte("#include \"inc.typ\"\n#nope\n"), Out: filepath.Join(dir, "d.pdf")})
	found := false
	for _, d := range r.Deps {
		if strings.HasSuffix(d, "inc.typ") {
			found = true
		}
	}
	if err != nil || !found {
		t.Errorf("deps = %v, %v", r.Deps, err)
	}

	// an error inside an included file is reported as "other"
	os.WriteFile(filepath.Join(dir, "bad.typ"), []byte("#nope(1)\n"), 0o644)
	r, err = TypstCompile(ctx, TypstJob{Exe: exe, Root: dir, Src: []byte("#include \"bad.typ\"\n"), Out: filepath.Join(dir, "c.pdf")})
	if err != nil || r.OK || r.Other == "" || len(r.Diags) != 0 {
		t.Errorf("included error: %+v, %v", r, err)
	}
}

// TestTypstInstall downloads the real release (NET=1 go test ./core).

// a warning in another file does not stand for the error
func TestParseTypstDiagsOtherWarning(t *testing.T) {
	in := "C:\\p\\style.typ:11:17: warning: unknown font family: x\nC:\\p\\main.typ:3:0: error: boom\n"
	if _, other := ParseTypstDiags(in, "C:\\p\\doc.typ"); other != "main.typ:3: boom" {
		t.Errorf("other = %q", other)
	}
	if _, other := ParseTypstDiags("C:\\p\\style.typ:11:17: warning: x\n", ""); other != "" {
		t.Errorf("only a warning: %q", other)
	}
}

func TestParseTypstDiagsSelfFile(t *testing.T) {
	in := `\\?\C:\work\proj\src\style\a.typ:137:11: error: file not found (searched at \\?\C:\work\proj\src\style\assets\x.png)
\\?\C:\work\proj\src\main.typ:3:0: error: boom
`
	ds, other := ParseTypstDiags(in, `c:\work\proj\src\style\a.typ`) // the case differs: Windows paths are the same
	if len(ds) != 1 || ds[0].Line != 137 || ds[0].Col != 12 {
		t.Fatalf("marks = %+v", ds)
	}
	if strings.Contains(ds[0].Message, `\\?\`) {
		t.Errorf("the path prefix stayed in %q", ds[0].Message)
	}
	if other != "main.typ:3: boom" {
		t.Errorf("other = %q", other)
	}
}

func TestTypstProject(t *testing.T) {
	root := t.TempDir()
	w := func(rel, body string) string {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
		return p
	}
	main := w("src/main.typ", "#import \"style/prelude.typ\": *\n#include \"style/arduino.typ\"\n")
	prelude := w("src/style/prelude.typ", "#import \"/style/deep.typ\"\n")
	w("src/style/deep.typ", "deep\n")
	ard := w("src/style/arduino.typ", "text\n")
	stray := w("src/style/stray.typ", "not used by main\n")
	other := w("notes/main.typ", "#include \"missing.typ\"\n")
	w("notes/a.typ", "alone\n")

	src := filepath.Join(root, "src")
	for _, c := range []struct {
		file, entry, root string
		what              string
	}{
		{ard, main, src, "included directly by main.typ"},
		{prelude, main, src, "imported by main.typ"},
		{filepath.Join(src, "style", "deep.typ"), main, src, "reached through a root-relative import"},
		{main, "", src, "main.typ itself is its own document"},
		{stray, "", filepath.Dir(stray), "a file main.typ never reaches stays on its own"},
		{filepath.Join(root, "notes", "a.typ"), "", filepath.Join(root, "notes"), "a main.typ that does not use it"},
		{other, "", filepath.Join(root, "notes"), "another main.typ"},
	} {
		e, r := TypstProject(c.file, "")
		if e != c.entry || r != c.root {
			t.Errorf("%s: got (%q, %q), want (%q, %q)", c.what, e, r, c.entry, c.root)
		}
	}
}

// TestTypstCompileProject compiles a part of a project through its main.typ,

// with a path that starts with "/" (relative to the project's root).

func TestTypstCompileProject(t *testing.T) {
	exe := os.Getenv("RADGIN_TYPST")
	if exe == "" {
		exe = TypstExe()
	}
	if exe == "" {
		t.Skip("typst is not installed")
	}
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "src", "style"), 0o755)
	os.MkdirAll(filepath.Join(root, "src", "assets"), 0o755)
	os.WriteFile(filepath.Join(root, "src", "assets", "note.txt"), []byte("from assets"), 0o644)
	part := filepath.Join(root, "src", "style", "part.typ")
	os.WriteFile(part, []byte("#read(\"/assets/note.txt\")\n"), 0o644)
	main := filepath.Join(root, "src", "main.typ")
	os.WriteFile(main, []byte("= 本文\n#include \"style/part.typ\"\n"), 0o644)

	entry, dir := TypstProject(part, "")
	if entry != main {
		t.Fatalf("entry = %q", entry)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out := filepath.Join(root, "o.pdf")

	r, err := TypstCompile(ctx, TypstJob{Exe: exe, Root: dir, Entry: entry, Out: out, Self: part})
	if err != nil || !r.OK || len(r.Diags) != 0 {
		t.Fatalf("through main.typ: %+v, %v", r, err)
	}
	// compiled by itself, the same file cannot find /assets: the old behaviour
	r, err = TypstCompile(ctx, TypstJob{Exe: exe, Root: filepath.Dir(part), Src: []byte("#read(\"/assets/note.txt\")\n"), Out: out, Self: part})
	if err != nil || r.OK || len(r.Diags) != 1 {
		t.Fatalf("alone should fail: %+v, %v", r, err)
	}
	// a mistake in the part is marked in the part, with the right line
	os.WriteFile(part, []byte("ok\n\n#nope(1)\n"), 0o644)
	r, err = TypstCompile(ctx, TypstJob{Exe: exe, Root: dir, Entry: entry, Out: out, Self: part})
	if err != nil || r.OK || len(r.Diags) != 1 || r.Diags[0].Line != 3 || r.Other != "" {
		t.Fatalf("mistake in the part: %+v, %v", r, err)
	}
	// a mistake in main.typ is "other" for the part's tab
	os.WriteFile(part, []byte("ok\n"), 0o644)
	os.WriteFile(main, []byte("#nope(2)\n#include \"style/part.typ\"\n"), 0o644)
	r, err = TypstCompile(ctx, TypstJob{Exe: exe, Root: dir, Entry: entry, Out: out, Self: part})
	if err != nil || r.OK || len(r.Diags) != 0 || !strings.HasPrefix(r.Other, "main.typ:1:") {
		t.Fatalf("mistake in main: %+v, %v", r, err)
	}
}

// TestTypstProjectWorkspace: with a folder opened, "/…" paths are relative to

// that folder, wherever main.typ is inside it; a file outside it keeps its own.

func TestTypstProjectWorkspace(t *testing.T) {
	exe := os.Getenv("RADGIN_TYPST")
	ws := t.TempDir()
	w := func(rel, body string) string {
		p := filepath.Join(ws, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
		return p
	}
	w("codes/a.c", "int x;")
	w("src/assets/p.txt", "pic")
	main := w("src/main.typ", "#include \"style/part.typ\"\n")
	part := w("src/style/part.typ", "#read(\"/src/assets/p.txt\") #read(\"/codes/a.c\") #read(\"../assets/p.txt\")\n")

	entry, root := TypstProject(part, ws)
	if entry != main || root != ws {
		t.Fatalf("got (%q, %q), want (%q, %q)", entry, root, main, ws)
	}
	if e, r := TypstProject(main, ws); e != "" || r != ws {
		t.Errorf("main.typ: (%q, %q)", e, r)
	}
	// a file outside the opened folder: its own folder
	other := t.TempDir()
	f := filepath.Join(other, "x.typ")
	os.WriteFile(f, []byte("x"), 0o644)
	if e, r := TypstProject(f, ws); e != "" || r != other {
		t.Errorf("outside: (%q, %q)", e, r)
	}
	// the search for main.typ stops at the opened folder
	os.WriteFile(filepath.Join(filepath.Dir(ws), "main.typ"), nil, 0o644) // would be above ws
	defer os.Remove(filepath.Join(filepath.Dir(ws), "main.typ"))
	if e, _ := TypstProject(w("lone.typ", "x"), ws); e != "" {
		t.Errorf("went above the opened folder: %q", e)
	}

	if exe == "" {
		exe = TypstExe()
	}
	if exe == "" {
		t.Skip("typst is not installed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r, err := TypstCompile(ctx, TypstJob{Exe: exe, Root: root, Entry: entry, Out: filepath.Join(ws, "o.pdf"), Self: part})
	if err != nil || !r.OK || len(r.Diags) != 0 {
		t.Fatalf("compile with the opened folder as root: %+v, %v", r, err)
	}
}

// TestTypstCompileTextBelowRoot: the text on screen of a document that is
// deeper than the root (main.typ in "src" with the opened folder as the root)
// finds its relative imports where the document is, not where the root is.
// This broke in 0.8.8.
func TestTypstCompileTextBelowRoot(t *testing.T) {
	exe := os.Getenv("RADGIN_TYPST")
	if exe == "" {
		exe = TypstExe()
	}
	if exe == "" {
		t.Skip("typst is not installed")
	}
	ws := t.TempDir()
	src := filepath.Join(ws, "src")
	os.MkdirAll(filepath.Join(src, "style"), 0o755)
	os.WriteFile(filepath.Join(src, "style", "p.typ"), []byte("#let hello = [hi]\n"), 0o644)
	main := filepath.Join(src, "main.typ")
	text := []byte("#import \"style/p.typ\": hello\n#hello\n")
	os.WriteFile(main, text, 0o644)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	job := TypstJob{Exe: exe, Root: ws, Src: text, Out: filepath.Join(ws, "o.pdf"), Self: main}

	r, err := TypstCompile(ctx, job)
	if err != nil || !r.OK || len(r.Diags) != 0 || r.Other != "" {
		t.Fatalf("relative import from the text: %+v, %v", r, err)
	}
	// unsaved text with a mistake: marked in this document, at the right line
	job.Src = []byte("#import \"style/p.typ\": hello\n\n#nope(1)\n")
	r, err = TypstCompile(ctx, job)
	if err != nil || r.OK || len(r.Diags) != 1 || r.Diags[0].Line != 3 || r.Other != "" {
		t.Fatalf("mistake in the text: %+v, %v", r, err)
	}
	// a missing import is reported against this document too
	job.Src = []byte("#import \"style/missing.typ\": x\n")
	r, err = TypstCompile(ctx, job)
	if err != nil || r.OK || len(r.Diags) != 1 || r.Diags[0].Line != 1 {
		t.Fatalf("missing import: %+v, %v", r, err)
	}
	// nothing is left beside the document, and a stale leftover is swept
	stale := filepath.Join(src, ".radgin-typst-1-1.typ")
	os.WriteFile(stale, nil, 0o600)
	old := time.Now().Add(-time.Hour)
	os.Chtimes(stale, old, old)
	job.Src = text
	if _, err = TypstCompile(ctx, job); err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(src, ".radgin-typst-*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
	// a document right in the root needs no temporary file (standard input)
	job.Self = filepath.Join(ws, "top.typ")
	job.Src = []byte("top\n")
	if _, err = TypstCompile(ctx, job); err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(ws, ".radgin-typst-*")); len(left) != 0 {
		t.Errorf("a temporary file for a document in the root: %v", left)
	}
}
