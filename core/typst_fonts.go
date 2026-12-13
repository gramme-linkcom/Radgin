package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"radgin/i18n"
	"sort"
	"strings"
)

// Fonts for Typst only. Typst finds the fonts of the PC by itself; a font
// that should be used by Typst documents but not installed in Windows is put
// in Radgin's own folder (TypstFontDir) or in a "fonts" folder of the opened
// folder, and typst is told about them with --font-path for each compile.
// Nothing is installed in the system, and nothing is loaded in Radgin.

const (
	typstFontMax     = 400 << 20 // the largest font file taken (CJK collections are over 100 MB)
	typstFontFiles   = 300       // the most files taken from one folder
	typstFontDepth   = 3         // how deep a chosen folder is searched
	typstFontsSubdir = "fonts"
)

var typstFontExts = map[string]bool{".ttf": true, ".otf": true, ".ttc": true, ".otc": true}

// IsTypstFontFile: the name says it is a font file typst reads.
func IsTypstFontFile(name string) bool { return typstFontExts[strings.ToLower(filepath.Ext(name))] }

// TypstFontDir is Radgin's own folder of fonts for Typst (it may not exist yet).
func TypstFontDir() string { return filepath.Join(TypstDir(), typstFontsSubdir) }

// TypstFontPaths are the folders of extra fonts to give typst: Radgin's own
// folder, and "fonts" in the opened folder (workspace), where they exist.
func TypstFontPaths(workspace string) []string {
	var out []string
	for _, d := range []string{TypstFontDir(), filepath.Join(workspace, typstFontsSubdir)} {
		if d == typstFontsSubdir { // no workspace
			continue
		}
		if fi, err := os.Stat(d); err == nil && fi.IsDir() {
			out = append(out, d)
		}
	}
	return out
}

// TypstAddFonts copies font files into TypstFontDir and returns the names
// added. A file that is not a font (by its extension), is too big or cannot be
// read is reported in err, after the others were copied.
func TypstAddFonts(files []string) (added []string, err error) {
	dir := TypstFontDir()
	if e := os.MkdirAll(dir, 0o755); e != nil {
		return nil, e
	}
	var bad []string
	for _, f := range files {
		name, e := copyTypstFont(f, dir)
		if e != nil {
			bad = append(bad, fmt.Sprintf("%s（%v）", filepath.Base(f), e))
			continue
		}
		added = append(added, name)
	}
	if len(bad) > 0 {
		err = errors.New(i18n.T("入れられなかったファイル: ") + strings.Join(bad, "、"))
	}
	return added, err
}

// TypstAddFontDir copies the font files found in folder (a few levels down)
// into TypstFontDir.
func TypstAddFontDir(folder string) (added []string, err error) {
	var files []string
	base := filepath.Clean(folder)
	filepath.WalkDir(base, func(p string, d os.DirEntry, e error) error {
		if e != nil {
			return nil
		}
		if d.IsDir() {
			if rel, _ := filepath.Rel(base, p); rel != "." && strings.Count(rel, string(filepath.Separator)) >= typstFontDepth {
				return filepath.SkipDir
			}
			return nil
		}
		if IsTypstFontFile(d.Name()) && len(files) < typstFontFiles {
			files = append(files, p)
		}
		return nil
	})
	if len(files) == 0 {
		return nil, errors.New(i18n.T("フォントのファイル（.ttf .otf .ttc .otc）が見つかりません"))
	}
	return TypstAddFonts(files)
}

// copyTypstFont copies one font file into dir under its own name and returns
// that name. The copy is written aside and renamed, so a font typst is
// reading is never half replaced.
func copyTypstFont(src, dir string) (string, error) {
	name := filepath.Base(src)
	if !IsTypstFontFile(name) {
		return "", errors.New(i18n.T("フォントのファイルではありません"))
	}
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return "", err
	}
	if fi.IsDir() || fi.Size() > typstFontMax {
		return "", errors.New(i18n.T("大きすぎるか、ファイルではありません"))
	}
	dst := filepath.Join(dir, name)
	if same, _ := sameFile(src, dst); same {
		return name, nil
	}
	tmp := dst + ".new"
	out, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return "", err
	}
	os.Remove(dst)
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return name, nil
}

func sameFile(a, b string) (bool, error) {
	fa, err := os.Stat(a)
	if err != nil {
		return false, err
	}
	fb, err := os.Stat(b)
	if err != nil {
		return false, err
	}
	return os.SameFile(fa, fb), nil
}

// TypstFonts lists the font families typst can use (the PC's and fonts):
// typst's "fonts" command, sorted.
func TypstFonts(ctx context.Context, exe string, fonts []string) ([]string, error) {
	args := []string{"fonts"}
	for _, f := range fonts {
		args = append(args, "--font-path", f)
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	HideWindow(cmd)
	b, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var fam []string
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			fam = append(fam, l)
		}
	}
	sort.Strings(fam)
	return fam, nil
}
