package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fontForTest(t *testing.T) string {
	t.Helper()
	p := filepath.Join("..", "app", "assets", "seti.ttf") // a font no PC has installed
	if _, err := os.Stat(p); err != nil {
		t.Skip("no test font:", err)
	}
	return p
}

func TestTypstAddFonts(t *testing.T) {
	font := fontForTest(t)
	t.Setenv("RADGIN_TYPST_DIR", t.TempDir())
	junk := filepath.Join(t.TempDir(), "notes.txt")
	os.WriteFile(junk, []byte("x"), 0o644)

	added, err := TypstAddFonts([]string{font, junk})
	if len(added) != 1 || added[0] != "seti.ttf" {
		t.Fatalf("added = %v", added)
	}
	if err == nil || !strings.Contains(err.Error(), "notes.txt") {
		t.Errorf("the text file should be reported: %v", err)
	}
	if _, e := os.Stat(filepath.Join(TypstFontDir(), "seti.ttf")); e != nil {
		t.Error("not copied:", e)
	}
	// adding it again (and adding from the folder itself) is fine
	if added, err = TypstAddFonts([]string{font, filepath.Join(TypstFontDir(), "seti.ttf")}); err != nil || len(added) != 2 {
		t.Errorf("again: %v, %v", added, err)
	}
	if ents, _ := os.ReadDir(TypstFontDir()); len(ents) != 1 {
		t.Errorf("leftovers in the font folder: %v", ents)
	}

	// a folder: fonts a few levels down are taken, deeper ones are not
	src := t.TempDir()
	for _, rel := range []string{"a.otf", "x/b.ttc", "x/y/c.otc", "x/y/z/w/too-deep.ttf", "x/readme.md"} {
		p := filepath.Join(src, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("font"), 0o644)
	}
	added, err = TypstAddFontDir(src)
	if err != nil || len(added) != 3 {
		t.Errorf("from the folder: %v, %v", added, err)
	}
	if _, err = TypstAddFontDir(t.TempDir()); err == nil {
		t.Error("an empty folder should say so")
	}
}

func TestTypstFontPaths(t *testing.T) {
	t.Setenv("RADGIN_TYPST_DIR", t.TempDir())
	ws := t.TempDir()
	if p := TypstFontPaths(ws); len(p) != 0 {
		t.Errorf("nothing exists yet: %v", p)
	}
	if p := TypstFontPaths(""); len(p) != 0 {
		t.Errorf("no workspace: %v", p)
	}
	os.MkdirAll(TypstFontDir(), 0o755)
	os.MkdirAll(filepath.Join(ws, "fonts"), 0o755)
	if p := TypstFontPaths(ws); len(p) != 2 || p[0] != TypstFontDir() || p[1] != filepath.Join(ws, "fonts") {
		t.Errorf("both folders: %v", p)
	}
	if p := TypstFontPaths(""); len(p) != 1 {
		t.Errorf("only Radgin's: %v", p)
	}
}

// TestTypstUsesFonts: a font in the folder is seen by typst and used in a
// compile, and without the folder the same document warns about the font.
func TestTypstUsesFonts(t *testing.T) {
	exe := os.Getenv("RADGIN_TYPST")
	if exe == "" {
		exe = TypstExe()
	}
	if exe == "" {
		t.Skip("typst is not installed")
	}
	font := fontForTest(t)
	t.Setenv("RADGIN_TYPST_DIR", t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	has := func(fonts []string) bool {
		fam, err := TypstFonts(ctx, exe, fonts)
		if err != nil || len(fam) == 0 {
			t.Fatalf("fonts: %v, %v", fam, err)
		}
		for _, f := range fam {
			if f == "seti" {
				return true
			}
		}
		return false
	}
	if has(nil) {
		t.Skip("this PC already has the test font")
	}
	if _, err := TypstAddFonts([]string{font}); err != nil {
		t.Fatal(err)
	}
	if !has(TypstFontPaths("")) {
		t.Error("typst does not see the added font")
	}

	dir := t.TempDir()
	doc := []byte("#set text(font: \"seti\")\nabc\n")
	job := TypstJob{Exe: exe, Root: dir, Src: doc, Out: filepath.Join(dir, "o.pdf")}
	r, err := TypstCompile(ctx, job)
	if err != nil || !r.OK || len(r.Diags) != 1 || !strings.Contains(r.Diags[0].Message, "unknown font family") {
		t.Fatalf("without the folder: %+v, %v", r, err)
	}
	job.Fonts = TypstFontPaths("")
	r, err = TypstCompile(ctx, job)
	if err != nil || !r.OK || len(r.Diags) != 0 {
		t.Fatalf("with the folder: %+v, %v", r, err)
	}
}
