package core

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// ---------------------------------------------------------------- Typst
//
// Radgin does not contain Typst. It runs typst.exe for a moment (compile a
// document, then the process is gone), so nothing stays in memory between
// compiles. typst.exe is the one on PATH when there is one; otherwise the
// copy Radgin downloaded from Typst's own GitHub releases (with the owner's
// consent) into the user's cache folder.

const typstReleaseAPI = "https://api.github.com/repos/typst/typst/releases/latest"

// typstMaxZip is the largest download taken (the real one is about 22 MB).
const typstMaxZip = 120 << 20

// TypstDir is where the downloaded copy lives (RADGIN_TYPST_DIR moves it,
// for the tests).
func TypstDir() string {
	if d := os.Getenv("RADGIN_TYPST_DIR"); d != "" {
		return d
	}
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, "radgin", "typst")
}

// TypstExe returns the typst program to run, or "" when there is none.
func TypstExe() string {
	if p, err := exec.LookPath("typst"); err == nil {
		return p
	}
	return TypstManagedExe()
}

// TypstManagedExe is the downloaded copy ("" when it is not there).
func TypstManagedExe() string {
	p := filepath.Join(TypstDir(), "typst.exe")
	if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
		return p
	}
	return ""
}

// TypstVersion asks a typst program for its version ("typst 0.15.1 (…)").
func TypstVersion(exe string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "--version")
	HideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// ---------------------------------------------------------------- download

type typstAsset struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"` // "sha256:…"
	URL    string `json:"browser_download_url"`
}

// TypstAssetName is the release file for this PC ("" when there is none).
func TypstAssetName() string {
	if runtime.GOOS != "windows" {
		return ""
	}
	switch runtime.GOARCH {
	case "amd64":
		return "typst-x86_64-pc-windows-msvc.zip"
	case "arm64":
		return "typst-aarch64-pc-windows-msvc.zip"
	}
	return ""
}

// TypstLatest asks GitHub for the newest release's tag and file for this PC.
func TypstLatest(ctx context.Context) (tag string, a typstAsset, err error) {
	name := TypstAssetName()
	if name == "" {
		return "", a, errors.New("この環境用の Typst は用意されていません（Windows のみ）")
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", typstReleaseAPI, nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Radgin")
	res, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return "", a, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", a, fmt.Errorf("GitHub: %s", res.Status)
	}
	var r struct {
		Tag    string       `json:"tag_name"`
		Assets []typstAsset `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&r); err != nil {
		return "", a, err
	}
	for _, x := range r.Assets {
		if x.Name == name {
			return r.Tag, x, nil
		}
	}
	return "", a, errors.New("リリースに " + name + " がありません")
}

// TypstInstall downloads Typst into TypstDir. progress is told the bytes
// read so far and the total. The file's checksum must match the one GitHub
// lists for it, or nothing is installed. It returns the version tag.
func TypstInstall(ctx context.Context, progress func(done, total int64)) (string, error) {
	tag, a, err := TypstLatest(ctx)
	if err != nil {
		return "", err
	}
	want, ok := strings.CutPrefix(a.Digest, "sha256:")
	if !ok || len(want) != 64 {
		return "", errors.New("チェックサムを確認できないため、入れません")
	}
	if a.Size <= 0 || a.Size > typstMaxZip {
		return "", fmt.Errorf("ファイルの大きさが想定外です（%d バイト）", a.Size)
	}
	dir := TypstDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, "download-*.zip")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()

	req, _ := http.NewRequestWithContext(ctx, "GET", a.URL, nil)
	req.Header.Set("User-Agent", "Radgin")
	res, err := (&http.Client{Timeout: 10 * time.Minute}).Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("ダウンロードできません: %s", res.Status)
	}
	h := sha256.New()
	body := io.LimitReader(res.Body, typstMaxZip+1)
	var done int64
	buf := make([]byte, 64<<10)
	for {
		n, rerr := body.Read(buf)
		if n > 0 {
			h.Write(buf[:n])
			if _, err := tmp.Write(buf[:n]); err != nil {
				return "", err
			}
			done += int64(n)
			if done > typstMaxZip {
				return "", errors.New("ダウンロードが大きすぎます")
			}
			if progress != nil {
				progress(done, a.Size)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return "", rerr
		}
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return "", errors.New("チェックサムが合いません。入れませんでした")
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := extractTypstZip(tmp.Name(), dir); err != nil {
		return "", err
	}
	os.WriteFile(filepath.Join(dir, "version.txt"), []byte(tag), 0o644)
	return tag, nil
}

// extractTypstZip takes typst.exe (and its LICENSE and NOTICE) out of the
// release zip into dir. Only those three names are written, whatever the
// zip holds, so a crafted path cannot land elsewhere.
func extractTypstZip(zipPath, dir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	found := false
	for _, f := range zr.File {
		name := filepath.Base(filepath.FromSlash(f.Name))
		if f.FileInfo().IsDir() || (name != "typst.exe" && name != "LICENSE" && name != "NOTICE") {
			continue
		}
		if f.UncompressedSize64 > typstMaxZip*2 {
			return errors.New("zip の中身が大きすぎます")
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		tmp := filepath.Join(dir, name+".new")
		out, err := os.Create(tmp)
		if err == nil {
			_, err = io.Copy(out, io.LimitReader(rc, typstMaxZip*2))
			if cerr := out.Close(); err == nil {
				err = cerr
			}
		}
		rc.Close()
		if err != nil {
			os.Remove(tmp)
			return err
		}
		dst := filepath.Join(dir, name)
		os.Remove(dst + ".old")
		os.Rename(dst, dst+".old") // a running copy can be renamed, not overwritten
		if err := os.Rename(tmp, dst); err != nil {
			os.Rename(dst+".old", dst)
			os.Remove(tmp)
			return err
		}
		os.Remove(dst + ".old")
		if name == "typst.exe" {
			found = true
		}
	}
	if !found {
		return errors.New("zip に typst.exe がありません")
	}
	return nil
}

// ---------------------------------------------------------------- compile

// TypstResult is what one compile said.
type TypstResult struct {
	OK    bool
	Diags []Diagnostic // in the document itself (columns are 1-based, as the editor takes them)
	Other string       // the first problem found in another file the document uses
}

// TypstCompile makes the PDF out. With entry empty, src (the text of one
// document) goes in through standard input, so what is on screen is compiled
// whether it is saved or not. With entry set, that file is compiled from
// disk: it is the main file of a project, and the file on screen is one it
// uses. root is what a path starting with "/" is relative to, and where
// includes and images are looked for. self is the file on screen: problems in
// it come back as marks, those in other files as Other.
func TypstCompile(ctx context.Context, exe, root, entry string, src []byte, out, self string) (TypstResult, error) {
	var r TypstResult
	in := "-"
	if entry != "" {
		in = entry
	}
	args := []string{"compile", in, out, "--diagnostic-format", "short"}
	if root != "" {
		args = append(args, "--root", root)
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = root
	if entry == "" {
		cmd.Stdin = bytes.NewReader(src)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	HideWindow(cmd)
	err := cmd.Run()
	r.Diags, r.Other = ParseTypstDiags(stderr.String(), self)
	if err == nil {
		r.OK = true
		return r, nil
	}
	if ctx.Err() != nil {
		return r, ctx.Err()
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) { // it ran and found errors
		if len(r.Diags) == 0 && r.Other == "" {
			r.Other = firstLine(stderr.String())
		}
		return r, nil
	}
	return r, err
}

var typstDiagRe = regexp.MustCompile(`^(.+):(\d+):(\d+): (error|warning): (.*)$`)

// ParseTypstDiags reads typst's "--diagnostic-format short" lines
// ("file:line:column: error: message"). The column typst prints counts
// characters from 0. Lines about the document on screen (read from standard
// input, or the file self) are returned as marks; the first line about any
// other file is returned as other.
func ParseTypstDiags(stderr, self string) (ds []Diagnostic, other string) {
	sc := bufio.NewScanner(strings.NewReader(stderr))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		m := typstDiagRe.FindStringSubmatch(strings.TrimRight(sc.Text(), "\r"))
		if m == nil {
			continue
		}
		line, _ := strconv.Atoi(m[2])
		col, _ := strconv.Atoi(m[3])
		file := m[1]
		msg := strings.ReplaceAll(m[5], `\\?\`, "")
		if !strings.HasSuffix(file, "<stdin>") && !sameTypstPath(file, self) {
			if other == "" {
				other = fmt.Sprintf("%s:%d: %s", filepath.Base(file), line, msg)
			}
			continue
		}
		ds = append(ds, Diagnostic{Line: line, Col: col + 1, Severity: m[4], Message: msg})
	}
	return ds, other
}

// sameTypstPath: a and b name the same file (typst writes paths as
// \\?\C:\…; Windows ignores case).
func sameTypstPath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	norm := func(p string) string {
		return strings.ToLower(filepath.Clean(strings.TrimPrefix(p, `\\?\`)))
	}
	return norm(a) == norm(b)
}

var typstRefRe = regexp.MustCompile(`\b(?:import|include)\s+"([^"\n]+)"`)

// TypstProject says how to compile the file on screen. root is what a path
// starting with "/" is relative to: the folder opened in the editor (workspace)
// when the file is inside it, else the file's own folder. A file that belongs
// to a project (a main.typ, in its folder or above, reaches it through
// #import and #include) is previewed through that main.typ: entry is the
// main file. Any other file is its own document: entry is "".
func TypstProject(file, workspace string) (entry, root string) {
	file = filepath.Clean(file)
	own := filepath.Dir(file)
	root, top := own, ""
	if workspace != "" {
		ws := filepath.Clean(workspace)
		if rel, err := filepath.Rel(ws, file); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			root, top = ws, ws // the search for a main.typ stops at the opened folder
		}
	}
	dir := own
	for range 8 {
		r := root
		if top == "" { // no opened folder around it: the folder of the main file
			r = dir
		}
		cand := filepath.Join(dir, "main.typ")
		if sameTypstPath(cand, file) {
			return "", r
		}
		if fi, err := os.Stat(cand); err == nil && !fi.IsDir() && typstReaches(cand, r, file) {
			return cand, r
		}
		up := filepath.Dir(dir)
		if up == dir || (top != "" && sameTypstPath(dir, top)) {
			break
		}
		dir = up
	}
	return "", root
}

// typstReaches: starting from the file from, the #import and #include chain
// leads to target. root is what "/…" paths are relative to.
func typstReaches(from, root, target string) bool {
	seen := map[string]bool{}
	queue := []string{from}
	for len(queue) > 0 && len(seen) < 400 {
		f := queue[0]
		queue = queue[1:]
		key := strings.ToLower(filepath.Clean(f))
		if seen[key] {
			continue
		}
		seen[key] = true
		if sameTypstPath(f, target) {
			return true
		}
		fh, err := os.Open(f)
		if err != nil {
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(fh, 1<<20))
		fh.Close()
		for _, m := range typstRefRe.FindAllSubmatch(b, -1) {
			p := string(m[1])
			if strings.HasPrefix(p, "@") { // a package
				continue
			}
			if strings.HasPrefix(p, "/") {
				queue = append(queue, filepath.Join(root, filepath.FromSlash(p)))
			} else {
				queue = append(queue, filepath.Join(filepath.Dir(f), filepath.FromSlash(p)))
			}
		}
	}
	return false
}
