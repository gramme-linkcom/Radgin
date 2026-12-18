package sense

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"radgin/core"
	"radgin/i18n"
)

// ---------------------------------------------------------------- the other files of the project
//
// A name the file does not define (a class imported from another package, a
// method of it, a function of another module) is looked for in the files
// around it: the hover shows its declaration there and F12 opens it. The
// files are read when asked (the mouse rests on a name), only those that
// contain the name are analysed, and a few analyses are kept.

// Ref is a name the file uses but does not define.
type Ref struct {
	Name   string // a name on its own ("Person")
	Type   string // the class a member belongs to ("Person" for p.show)
	Module string // the module a member belongs to (Python "util" for util.f)
	Member string
}

func (f Ref) word() string {
	if f.Member != "" {
		return f.Member
	}
	return f.Name
}

// Unresolved tells what the name at pos refers to when the file does not
// define it (an import line counts as not defining it).
func (r *Result) Unresolved(src []rune, pos int) (ref Ref, ok bool) {
	if guard {
		defer func() {
			if recover() != nil {
				ref, ok = Ref{}, false
			}
		}()
	}
	r.useNow()
	s, e := pos, pos
	for s > 0 && s <= len(src) && isIdent(src[s-1]) {
		s--
	}
	for e < len(src) && isIdent(src[e]) {
		e++
	}
	if s == e || s >= len(src) || !isIdentStart(src[s]) {
		return Ref{}, false
	}
	name := string(src[s:e])
	if r.sp.keywords[name] {
		return Ref{}, false
	}
	if s > 0 && src[s-1] == '.' {
		ls := s - 1
		for ls > 0 && src[ls-1] != '\n' {
			ls--
		}
		t := lex(r.sp, src[ls:s-1], false).toks
		for len(t) > 0 && t[len(t)-1].k == tNL {
			t = t[:len(t)-1]
		}
		k := primaryStart(t)
		if k >= len(t) {
			return Ref{}, false
		}
		typ, cls := r.infer(t[k:], r.scopeAt(s), 0)
		if cls != nil {
			if r.findMember(cls, name) != nil {
				return Ref{}, false
			}
			return Ref{}, false // a class of this file: its bases are not followed here
		}
		b := typBase(typ)
		switch {
		case strings.HasPrefix(b, "mod:"):
			m := b[4:]
			if i := strings.LastIndexByte(m, '.'); i >= 0 {
				m = m[i+1:]
			}
			return Ref{Module: m, Member: name}, true
		case strings.HasPrefix(b, "t:"), strings.HasPrefix(b, "s:"):
			c := b[2:]
			if i := strings.LastIndexByte(c, '.'); i >= 0 {
				c = c[i+1:]
			}
			return Ref{Type: c, Member: name}, true
		}
		// "Person.create()" / "util.f()" with a name the file only imports
		if k == len(t)-1 && t[k].k == tIdent {
			id := t[k].s
			if y := r.lookup(id, r.scopeAt(s)); y == nil || y.imp {
				return Ref{Type: id, Module: id, Member: name}, true
			}
		}
		return Ref{}, false
	}
	if y := r.lookup(name, r.scopeAt(s)); y != nil && !y.imp {
		return Ref{}, false
	}
	return Ref{Name: name}, true
}

// ProjDef is where another file of the project declares a name.
type ProjDef struct {
	Path      string
	Line, Col int // 0-based
	Info      HoverInfo
}

// FindInProject looks for ref in the files around path (the file being
// edited, which is not read). It reads files: call it off the UI thread.
func FindInProject(sp *Spec, path string, ref Ref) (ProjDef, bool) {
	if sp == nil || path == "" || ref.word() == "" {
		return ProjDef{}, false
	}
	key := sp.Name + "\x00" + filepath.Dir(path) + "\x00" + ref.Name + "\x00" + ref.Type + "\x00" + ref.Module + "\x00" + ref.Member
	xfMu.Lock()
	if m, ok := xfMiss[key]; ok && time.Since(m) < 10*time.Second {
		xfMu.Unlock()
		return ProjDef{}, false
	}
	xfMu.Unlock()
	needle := []byte(ref.word())
	for _, f := range projectFiles(sp, path, ref) {
		if sameFile(f, path) {
			continue
		}
		src, r := projAnalyze(sp, f, needle)
		if r == nil {
			continue
		}
		if y := projFind(r, ref, f); y != nil && y.Pos >= 0 && y.Pos < len(src) {
			l, c := r.lineCol(y.Pos)
			info := r.symInfo(src, y)
			code := ""
			if len(info.Lines) > 1 {
				code = info.Lines[1]
			}
			rel := f
			if rp, err := filepath.Rel(filepath.Dir(path), f); err == nil && len(rp) < len(f) {
				rel = rp
			}
			info.Lines = []string{i18n.Tf("宣言: %s（%d 行目）", filepath.ToSlash(rel), l+1)}
			if code != "" {
				info.Lines = append(info.Lines, code)
			}
			return ProjDef{Path: f, Line: l, Col: c, Info: info}, true
		}
	}
	xfMu.Lock()
	if len(xfMiss) > 200 {
		xfMiss = map[string]time.Time{}
	}
	xfMiss[key] = time.Now()
	xfMu.Unlock()
	return ProjDef{}, false
}

// projFind: the symbol ref names in the file r is the analysis of.
func projFind(r *Result, ref Ref, file string) *Sym {
	top := func(n string) *Sym {
		if y := r.root.syms[n]; y != nil && !y.imp && y.Kind != KKeyword {
			return y
		}
		return nil
	}
	if ref.Member == "" {
		if y := top(ref.Name); y != nil {
			return y
		}
		if c := r.classNamed(ref.Name); c != nil { // a class inside a namespace or package block
			for _, s := range r.scopes {
				if y := s.syms[ref.Name]; y != nil && y.scope == c {
					return y
				}
			}
		}
		return nil
	}
	if ref.Type != "" {
		if c := r.classNamed(ref.Type); c != nil {
			if y := r.findMember(c, ref.Member); y != nil {
				return y
			}
		}
	}
	if ref.Module != "" && strings.EqualFold(strings.TrimSuffix(filepath.Base(file), filepath.Ext(file)), ref.Module) {
		return top(ref.Member)
	}
	return nil
}

// ---- the files

var (
	xfMu    sync.Mutex
	xfMiss  = map[string]time.Time{} // lookups that found nothing, not repeated for a while
	xfCache []xfEntry                // the last analyses (most recent last)
)

type xfEntry struct {
	path string
	mod  time.Time
	size int64
	sp   *Spec
	src  []rune
	r    *Result
}

const (
	projKeep     = 12
	projMaxFiles = 400
	projMaxSize  = 512 << 10
)

// projAnalyze reads and analyses f when it contains needle (kept for later).
func projAnalyze(sp *Spec, f string, needle []byte) ([]rune, *Result) {
	st, err := os.Stat(f)
	if err != nil || st.IsDir() || st.Size() > projMaxSize {
		return nil, nil
	}
	xfMu.Lock()
	for i, c := range xfCache {
		if c.path == f && c.sp == sp && c.mod.Equal(st.ModTime()) && c.size == st.Size() {
			xfCache = append(append(xfCache[:i:i], xfCache[i+1:]...), c)
			xfMu.Unlock()
			if !strings.Contains(string(c.src), string(needle)) {
				return nil, nil
			}
			return c.src, c.r
		}
	}
	xfMu.Unlock()
	b, err := os.ReadFile(f)
	if err != nil || !bytes.Contains(b, needle) {
		return nil, nil
	}
	src := []rune(string(b))
	r := Analyze(sp, src)
	if r == nil {
		return nil, nil
	}
	xfMu.Lock()
	for i, c := range xfCache {
		if c.path == f {
			xfCache = append(xfCache[:i:i], xfCache[i+1:]...)
			break
		}
	}
	xfCache = append(xfCache, xfEntry{f, st.ModTime(), st.Size(), sp, src, r})
	if len(xfCache) > projKeep {
		xfCache = xfCache[1:]
	}
	xfMu.Unlock()
	return src, r
}

var projSkip = map[string]bool{"node_modules": true, ".git": true, "target": true, "bin": true, "obj": true, "build": true,
	"dist": true, "out": true, "__pycache__": true, ".venv": true, "venv": true, ".idea": true, ".vs": true, ".vscode": true}

// projectFiles: the files of the same language around path, the likeliest
// first (named after what is looked for, then in the same folder).
func projectFiles(sp *Spec, path string, ref Ref) []string {
	exts := map[string]bool{strings.ToLower(filepath.Ext(path)): true}
	if sp.fam == famJS {
		for _, x := range []string{".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx", ".mts", ".cts"} {
			exts[x] = true
		}
	}
	dir := filepath.Dir(path)
	type root struct {
		dir   string
		depth int
	}
	roots := []root{{dir, 4}}
	if sp.Name == "Java" {
		if jr := core.JavaSourceRoot(path); jr != dir {
			roots = append(roots, root{jr, 8})
		}
	}
	roots = append(roots, root{filepath.Dir(dir), 2})
	seen := map[string]bool{}
	var files []string
	var walk func(d string, depth int)
	walk = func(d string, depth int) {
		if depth < 0 || len(files) >= projMaxFiles {
			return
		}
		ents, err := os.ReadDir(d)
		if err != nil {
			return
		}
		for _, en := range ents {
			if len(files) >= projMaxFiles {
				return
			}
			n := en.Name()
			p := filepath.Join(d, n)
			if en.IsDir() {
				if !projSkip[n] && !strings.HasPrefix(n, ".") {
					walk(p, depth-1)
				}
				continue
			}
			if exts[strings.ToLower(filepath.Ext(n))] && !seen[strings.ToLower(p)] {
				seen[strings.ToLower(p)] = true
				files = append(files, p)
			}
		}
	}
	for _, r := range roots {
		walk(r.dir, r.depth)
	}
	named := func(f string) bool {
		b := strings.TrimSuffix(filepath.Base(f), filepath.Ext(f))
		for _, w := range []string{ref.Name, ref.Type, ref.Module} {
			if w != "" && strings.EqualFold(b, w) {
				return true
			}
		}
		return false
	}
	rank := func(f string) int {
		switch {
		case named(f):
			return 0
		case filepath.Dir(f) == dir:
			return 1
		}
		return 2
	}
	sort.SliceStable(files, func(i, j int) bool { return rank(files[i]) < rank(files[j]) })
	return files
}

func sameFile(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}
