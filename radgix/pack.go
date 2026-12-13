package radgix

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"radgin/i18n"
	"strings"
)

// An extension pack (.rep, "Radgin Extension Pack") is a zip with
// extension.json at its top and the extension's files beside it.

const (
	// PackExt is the extension of a pack.
	PackExt = ".rep"

	maxPackSize  = 20 << 20 // the pack file
	maxPackTotal = 60 << 20 // all files, unpacked
	maxPackFiles = 500
	maxManifest  = 64 << 10
)

// PackInfo is what the install prompt shows, read without unpacking.
type PackInfo struct {
	File     string // the file's name
	Path     string
	Size     int64
	SHA256   string // of the whole file, lower-case hex
	Manifest Manifest
	Files    int
}

// IsPack: the name says it is a pack.
func IsPack(name string) bool { return strings.EqualFold(filepath.Ext(name), PackExt) }

// Inspect hashes the pack and reads its manifest. It unpacks nothing.
func Inspect(file string) (PackInfo, error) {
	var info PackInfo
	fi, err := os.Stat(file)
	if err != nil {
		return info, err
	}
	if fi.IsDir() || fi.Size() > maxPackSize {
		return info, i18n.Errorf("拡張パックは %d MB までのファイルです", maxPackSize>>20)
	}
	f, err := os.Open(file)
	if err != nil {
		return info, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return info, err
	}
	info = PackInfo{File: filepath.Base(file), Path: file, Size: fi.Size(), SHA256: hex.EncodeToString(h.Sum(nil))}

	zr, err := zip.OpenReader(file)
	if err != nil {
		return info, errors.New(i18n.T("zip として読めません（拡張パックではないかもしれません）"))
	}
	defer zr.Close()
	if err := checkEntries(zr.File); err != nil {
		return info, err
	}
	info.Files = len(zr.File)
	for _, zf := range zr.File {
		if zf.Name != "extension.json" {
			continue
		}
		if zf.UncompressedSize64 > maxManifest {
			return info, errors.New(i18n.T("extension.json が大きすぎます"))
		}
		rc, err := zf.Open()
		if err != nil {
			return info, err
		}
		b, err := io.ReadAll(io.LimitReader(rc, maxManifest))
		rc.Close()
		if err != nil {
			return info, err
		}
		if info.Manifest, err = ParseManifest(b); err != nil {
			return info, err
		}
		if !hasFile(zr.File, info.Manifest.Main) {
			return info, i18n.Errorf("main に指定された %s が、パックの中にありません", info.Manifest.Main)
		}
		return info, nil
	}
	return info, errors.New(i18n.T("パックの一番上に extension.json がありません"))
}

func hasFile(files []*zip.File, name string) bool {
	for _, f := range files {
		if f.Name == name && !f.FileInfo().IsDir() {
			return true
		}
	}
	return false
}

// checkEntries refuses names that leave the folder and packs that are too big.
func checkEntries(files []*zip.File) error {
	if len(files) > maxPackFiles {
		return i18n.Errorf("ファイルが %d 個を超えています", maxPackFiles)
	}
	var total uint64
	for _, f := range files {
		name := strings.TrimSuffix(f.Name, "/")
		if !safeRel(name) {
			return i18n.Errorf("安全でないパスが含まれています: %q", f.Name)
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return i18n.Errorf("リンクは使えません: %q", f.Name)
		}
		total += f.UncompressedSize64
		if total > maxPackTotal {
			return i18n.Errorf("展開すると %d MB を超えます", maxPackTotal>>20)
		}
	}
	return nil
}

// Install unpacks the pack into root/<id>, replacing an older copy, and
// returns its manifest. wantSum, when not empty, must equal the pack's
// SHA-256 (the user typed it): a different one stops the install before
// anything is written.
func Install(file, root, wantSum string) (Manifest, error) {
	info, err := Inspect(file)
	if err != nil {
		return Manifest{}, err
	}
	if w := normSum(wantSum); w != "" && w != info.SHA256 {
		return Manifest{}, errors.New(i18n.T("入力されたチェックサムと、ファイルのチェックサムが一致しません"))
	}
	zr, err := zip.OpenReader(file)
	if err != nil {
		return Manifest{}, err
	}
	defer zr.Close()
	if err := os.MkdirAll(root, 0o755); err != nil {
		return Manifest{}, err
	}
	dir := filepath.Join(root, info.Manifest.ID)
	tmp, err := os.MkdirTemp(root, ".install-")
	if err != nil {
		return Manifest{}, err
	}
	defer os.RemoveAll(tmp)
	for _, zf := range zr.File {
		name := strings.TrimSuffix(zf.Name, "/")
		dst := filepath.Join(tmp, filepath.FromSlash(path.Clean(name)))
		if zf.FileInfo().IsDir() {
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return Manifest{}, err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return Manifest{}, err
		}
		if err := extractOne(zf, dst); err != nil {
			return Manifest{}, err
		}
	}
	old := dir + ".old"
	os.RemoveAll(old)
	if _, err := os.Stat(dir); err == nil {
		if err := os.Rename(dir, old); err != nil {
			return Manifest{}, err
		}
	}
	if err := os.Rename(tmp, dir); err != nil {
		os.Rename(old, dir)
		return Manifest{}, err
	}
	os.RemoveAll(old)
	return info.Manifest, nil
}

func extractOne(zf *zip.File, dst string) error {
	rc, err := zf.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	// the declared size is not trusted: stop at what it said
	n, err := io.Copy(out, io.LimitReader(rc, int64(zf.UncompressedSize64)+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && uint64(n) > zf.UncompressedSize64 {
		err = errors.New(i18n.T("展開したサイズが、記録と合いません"))
	}
	return err
}

// normSum cleans what the user typed ("sha256:", spaces, upper case).
func normSum(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimPrefix(s, "sha256:")
	return strings.ReplaceAll(s, " ", "")
}

// SumMatches: what the user typed is the pack's checksum. Empty is "not asked".
func SumMatches(typed, actual string) bool { return normSum(typed) == strings.ToLower(actual) }

// Build zips the extension folder dir into a .rep file at out. What goes in
// is what Install accepts: the folder is checked first, and files over the
// limits (or links) are refused, so a pack that is made can be installed.
func Build(dir, out string) (Manifest, error) {
	b, err := os.ReadFile(filepath.Join(dir, "extension.json"))
	if err != nil {
		return Manifest{}, i18n.Errorf("extension.json がありません")
	}
	m, err := ParseManifest(b)
	if err != nil {
		return m, err
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(m.Main))); err != nil {
		return m, i18n.Errorf("main の %s がありません", m.Main)
	}
	f, err := os.Create(out)
	if err != nil {
		return m, err
	}
	zw := zip.NewWriter(f)
	n, total := 0, int64(0)
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if rel == "." {
			return nil
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || filepath.Clean(p) == filepath.Clean(out) || strings.HasSuffix(d.Name(), PackExt) {
			return nil // a link, or a pack
		}
		info, _ := d.Info()
		total += info.Size()
		if n++; n > maxPackFiles || total > maxPackTotal {
			return i18n.Errorf("ファイルが多すぎるか、大きすぎます")
		}
		w, err := zw.Create(filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		src, err := os.Open(p)
		if err != nil {
			return err
		}
		defer src.Close()
		_, err = io.Copy(w, src)
		return err
	})
	if err == nil {
		err = zw.Close()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(out)
		return m, err
	}
	return m, nil
}
