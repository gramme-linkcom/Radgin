package editor

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"radgin/cxx"
	"radgin/i18n"
)

// ---------------------------------------------------------------- C/C++: names from the project's headers
//
// The C/C++ analysis reads one file. A name it cannot explain may come from
// a header of the project (#include "person.h"): the headers are read (off
// the UI thread, a few hundred KB at most) and put before the text, so the
// analysis knows their types and functions.

var quotedInclude = regexp.MustCompile(`(?m)^[ \t]*#[ \t]*include[ \t]*"([^"]+)"`)

const (
	inclMaxFiles = 24
	inclMaxSize  = 256 << 10
)

type inclFile struct {
	path string
	text string
}

// projectHeaders: the headers src includes with "", and theirs, in the order
// a compiler would read them (each once).
func projectHeaders(path string, src string) []inclFile {
	var out []inclFile
	seen := map[string]bool{strings.ToLower(filepath.Clean(path)): true}
	var visit func(dir, text string, depth int)
	visit = func(dir, text string, depth int) {
		if depth > 4 {
			return
		}
		for _, m := range quotedInclude.FindAllStringSubmatch(text, -1) {
			if len(out) >= inclMaxFiles {
				return
			}
			p := filepath.Clean(filepath.Join(dir, filepath.FromSlash(m[1])))
			k := strings.ToLower(p)
			if seen[k] {
				continue
			}
			seen[k] = true
			st, err := os.Stat(p)
			if err != nil || st.IsDir() || st.Size() > inclMaxSize {
				continue
			}
			b, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			visit(filepath.Dir(p), string(b), depth+1) // what it includes comes first
			out = append(out, inclFile{p, string(b)})
		}
	}
	visit(filepath.Dir(path), src, 0)
	return out
}

// cxxProjectHover explains the word at off with the project's headers.
func (e *CodeEditor) cxxProjectHover(off, start int) {
	if e.Post == nil || e.FilePath == nil || e.FilePath() == "" {
		return
	}
	src := e.Buf.String()
	if !strings.Contains(src, "#include") {
		return
	}
	h := &e.hov
	h.seq++
	seq, ver, path := h.seq, e.Buf.Version, e.FilePath()
	word := e.wordAt(start)
	go func() {
		hs := projectHeaders(path, src)
		if len(hs) == 0 {
			return
		}
		var b strings.Builder
		for _, f := range hs {
			b.WriteString(f.text)
			b.WriteString("\n")
		}
		pre := len([]rune(b.String()))
		b.WriteString(src)
		hv, ok := cxx.HoverAt([]rune(b.String()), pre+off)
		if !ok {
			return
		}
		if f, line := declaredIn(hs, word); f != "" {
			rel := f
			if r, err := filepath.Rel(filepath.Dir(path), f); err == nil {
				rel = filepath.ToSlash(r)
			}
			hv.Lines = append(hv.Lines, i18n.Tf("宣言: %s（%d 行目）", rel, line))
		}
		e.Post(func() {
			if h.seq != seq || h.start != start || e.Buf.Version != ver {
				return
			}
			h.info = &hv
		})
	}()
}

// declaredIn: the header (and 1-based line) where word first appears as a
// whole word outside a comment line.
func declaredIn(hs []inclFile, word string) (string, int) {
	if word == "" {
		return "", 0
	}
	re := regexp.MustCompile(`\b` + regexp.QuoteMeta(word) + `\b`)
	for _, f := range hs {
		for i, l := range strings.Split(f.text, "\n") {
			t := strings.TrimSpace(l)
			if strings.HasPrefix(t, "//") || strings.HasPrefix(t, "*") || strings.HasPrefix(t, "#include") {
				continue
			}
			if re.MatchString(l) {
				return f.path, i + 1
			}
		}
	}
	return "", 0
}

// wordAt is the identifier starting at start.
func (e *CodeEditor) wordAt(start int) string {
	var b strings.Builder
	for i := start; i < e.Buf.Len() && isIdent(e.Buf.at(i)); i++ {
		b.WriteRune(e.Buf.at(i))
	}
	return b.String()
}
