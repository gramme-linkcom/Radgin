package core

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Compiling a document, reading what typst says about it, and finding the
// project (main.typ) that a file belongs to.

// TypstResult is what one compile said.
type TypstResult struct {
	OK    bool
	Diags []Diagnostic // in the document itself (columns are 1-based, as the editor takes them)
	Other string       // the first problem found in another file the document uses
	Deps  []string     // the files the document read (includes, images, data), for noticing when one changes
}

// TypstJob is one compile.
type TypstJob struct {
	Exe    string   // the typst program
	Root   string   // what a path starting with "/" is relative to; includes and images are looked for under it
	Entry  string   // "": compile Src (standard input); else this file, compiled from disk: the main file of a project that the file on screen is a part of
	Src    []byte   // the text of the document on screen (used when Entry is "")
	Out    string   // the file to write (for "png", with {p} where the page number goes)
	Format string   // "" or "pdf", "png" (one picture a page) or "html" (typst still calls it experimental)
	PPI    int      // the pictures' resolution for "png" (0: typst's 144)
	Self   string   // the file on screen: problems in it come back as marks, those in other files as Other
	Fonts  []string // folders of extra fonts (see TypstFontPaths)
}

// typstSeq numbers the temporary files.
var typstSeq atomic.Int64

// typstBeside: standard input has no place of its own, so typst reads a
// relative path in it ("style/a.typ") from the root folder. When the root is
// not the document's own folder (the opened folder is the root, and the
// document is deeper), that is the wrong folder. Then the text is written to
// a temporary file beside the document and compiled as that file (Entry), so
// relative paths mean what they mean in the document. It returns the file,
// which the caller removes, or "" when standard input is fine.
func typstBeside(j *TypstJob) string {
	if j.Entry != "" || j.Self == "" || j.Root == "" {
		return ""
	}
	dir := filepath.Dir(j.Self)
	if sameTypstPath(dir, j.Root) {
		return ""
	}
	if rel, err := filepath.Rel(j.Root, dir); err != nil || strings.HasPrefix(rel, "..") {
		return "" // outside the root: typst would refuse the file
	}
	removeStaleTypstTemps(dir)
	tmp := filepath.Join(dir, fmt.Sprintf(".radgin-typst-%d-%d.typ", os.Getpid(), typstSeq.Add(1)))
	if err := os.WriteFile(tmp, j.Src, 0o600); err != nil { // a folder that cannot be written: standard input, as before
		return ""
	}
	j.Entry = tmp
	return tmp
}

// removeStaleTypstTemps deletes temporary files an earlier run left (it was
// stopped in the middle of a compile).
func removeStaleTypstTemps(dir string) {
	old, _ := filepath.Glob(filepath.Join(dir, ".radgin-typst-*.typ"))
	for _, f := range old {
		if fi, err := os.Stat(f); err == nil && time.Since(fi.ModTime()) > 10*time.Minute {
			os.Remove(f)
		}
	}
}

// TypstCompile makes the PDF. With Entry empty, Src (the text of one
// document) goes in through standard input, so what is on screen is compiled
// whether it is saved or not.
func TypstCompile(ctx context.Context, j TypstJob) (TypstResult, error) {
	var r TypstResult
	self := j.Self
	if tmp := typstBeside(&j); tmp != "" {
		defer os.Remove(tmp)
		self = tmp
	}
	in := "-"
	if j.Entry != "" {
		in = j.Entry
	}
	depsFile := j.Out + ".deps.json"
	args := []string{"compile", in, j.Out, "--diagnostic-format", "short", "--deps", depsFile, "--deps-format", "json"}
	switch j.Format {
	case "png":
		args = append(args, "--format", "png")
		if j.PPI > 0 {
			args = append(args, "--ppi", strconv.Itoa(j.PPI))
		}
	case "html":
		args = append(args, "--features", "html", "--format", "html")
	}
	if j.Root != "" {
		args = append(args, "--root", j.Root)
	}
	for _, f := range j.Fonts {
		args = append(args, "--font-path", f)
	}
	cmd := exec.CommandContext(ctx, j.Exe, args...)
	cmd.Dir = j.Root
	if j.Entry == "" {
		cmd.Stdin = bytes.NewReader(j.Src)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	HideWindow(cmd)
	err := cmd.Run()
	r.Diags, r.Other = ParseTypstDiags(stderr.String(), self)
	r.Deps = readTypstDeps(depsFile)
	os.Remove(depsFile)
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
			if other == "" && m[4] == "error" { // a warning in another file is not what failed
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

// readTypstDeps reads the list typst writes with --deps (JSON: {"inputs": [...]}).
// Temporary files of ours, and files that are gone, are left out.
func readTypstDeps(file string) []string {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var d struct {
		Inputs []string `json:"inputs"`
	}
	if json.Unmarshal(b, &d) != nil {
		return nil
	}
	var out []string
	for _, p := range d.Inputs {
		p = strings.TrimPrefix(p, `\\?\`)
		if strings.HasPrefix(filepath.Base(p), ".radgin-typst-") {
			continue
		}
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			out = append(out, p)
		}
	}
	return out
}
