package core

import (
	"path/filepath"
	"regexp"
	"strings"
)

// ---------------------------------------------------------------- code clean-up
//
// What a "clean up" does to a file before it is formatted: takes out the
// imports nothing uses (only where that is plainly safe), strips blanks from
// the ends of lines and makes the file end in one newline.

// Cleanup returns text cleaned up, and the names of the imports it removed.
// path tells the language by its extension; other files only get the blanks
// trimmed.
func Cleanup(path, text string) (out string, removed []string) {
	ext := strings.ToLower(filepath.Ext(path))
	base := strings.ToLower(filepath.Base(path))
	switch {
	case ext == ".py" && base != "__init__.py":
		text, removed = cleanPyImports(text)
	case ext == ".go":
		text, removed = cleanGoImports(text)
	case ext == ".java":
		text, removed = cleanJavaImports(text)
	}
	if ext != ".md" && ext != ".markdown" { // two blanks at the end are a line break there
		text = trimLineEnds(text)
	}
	return text, removed
}

func trimLineEnds(text string) string {
	if text == "" {
		return text
	}
	crlf := strings.Contains(text, "\r\n")
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t\r")
	}
	s := strings.TrimRight(strings.Join(lines, "\n"), "\n")
	if s == "" {
		return ""
	}
	s += "\n"
	if crlf {
		s = strings.ReplaceAll(s, "\n", "\r\n")
	}
	return s
}

// usedOutside tells whether name appears as a word in text outside the lines
// listed in skip.
func usedOutside(lines []string, skip map[int]bool, name string) bool {
	re, err := regexp.Compile(`\b` + regexp.QuoteMeta(name) + `\b`)
	if err != nil {
		return true
	}
	for i, l := range lines {
		if !skip[i] && re.MatchString(l) {
			return true
		}
	}
	return false
}

var (
	pyImportRe = regexp.MustCompile(`^import\s+([A-Za-z_][\w.]*(?:\s+as\s+\w+)?(?:\s*,\s*[A-Za-z_][\w.]*(?:\s+as\s+\w+)?)*)\s*(#.*)?$`)
	pyFromRe   = regexp.MustCompile(`^from\s+([\w.]+)\s+import\s+(\w+(?:\s+as\s+\w+)?(?:\s*,\s*\w+(?:\s+as\s+\w+)?)*)\s*(#.*)?$`)
)

// pyName is what an import item binds: "a.b.c" binds a, "x as y" binds y.
func pyName(item string, from bool) (bound, text string) {
	item = strings.TrimSpace(item)
	if i := strings.Index(item, " as "); i >= 0 {
		return strings.TrimSpace(item[i+4:]), item
	}
	if !from {
		if i := strings.IndexByte(item, '.'); i >= 0 {
			return item[:i], item
		}
	}
	return item, item
}

// cleanPyImports drops the top-level "import x" and "from m import a" names
// that the rest of the file never mentions. A mention in a string or comment
// counts as a use (it only ever keeps more). __future__ imports, "*" imports,
// lines marked noqa and lines inside try/if blocks are left alone.
func cleanPyImports(text string) (string, []string) {
	lines := strings.Split(text, "\n")
	type imp struct {
		line  int
		head  string   // "import " or "from m import "
		items []string // what it brings in
		from  bool
	}
	var imps []imp
	skip := map[int]bool{}
	for i, l := range lines {
		t := strings.TrimRight(l, " \t\r")
		if strings.Contains(t, "noqa") || strings.HasPrefix(t, "from __future__") {
			continue
		}
		if m := pyImportRe.FindStringSubmatch(t); m != nil {
			imps = append(imps, imp{i, "import ", strings.Split(m[1], ","), false})
		} else if m := pyFromRe.FindStringSubmatch(t); m != nil {
			imps = append(imps, imp{i, "from " + m[1] + " import ", strings.Split(m[2], ","), true})
		} else {
			continue
		}
		skip[i] = true
	}
	var removed []string
	keep := map[int][]string{}
	for _, im := range imps {
		for _, it := range im.items {
			bound, txt := pyName(it, im.from)
			if usedOutside(lines, skip, bound) {
				keep[im.line] = append(keep[im.line], strings.TrimSpace(txt))
			} else {
				removed = append(removed, strings.TrimSpace(txt))
			}
		}
	}
	if len(removed) == 0 {
		return text, nil
	}
	var out []string
	next := 0
	for i, l := range lines {
		if next < len(imps) && imps[next].line == i {
			im := imps[next]
			next++
			if k := keep[i]; len(k) > 0 {
				out = append(out, im.head+strings.Join(k, ", "))
			}
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n"), removed
}

var (
	goImportLine = regexp.MustCompile(`^\s*(?:(\w+|\.)\s+)?"([^"]+)"\s*(//.*)?$`)
	goIdentRe    = regexp.MustCompile(`^[A-Za-z_]\w*$`)
)

// goPkgName guesses the name a Go import path binds: its last element
// (without a /vN version); "" when it cannot be told safely.
func goPkgName(path string) string {
	parts := strings.Split(path, "/")
	n := parts[len(parts)-1]
	if regexp.MustCompile(`^v\d+$`).MatchString(n) && len(parts) > 1 {
		n = parts[len(parts)-2]
	}
	if !goIdentRe.MatchString(n) {
		return "" // go-foo, foo.v3...: the package clause may say otherwise
	}
	return n
}

// cleanGoImports removes imports whose package name is never used as
// "name." in the file. Blank (_) and dot imports, and paths whose package
// name cannot be told from the path, stay.
func cleanGoImports(text string) (string, []string) {
	lines := strings.Split(text, "\n")
	skip := map[int]bool{}
	inBlock := false
	type imp struct {
		line int
		name string
		path string
	}
	var imps []imp
	for i, l := range lines {
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(t, "import ("):
			inBlock = true
			skip[i] = true
			continue
		case inBlock && t == ")":
			inBlock = false
			skip[i] = true
			continue
		case strings.HasPrefix(t, "import \"") || strings.HasPrefix(t, "import _ ") || regexp.MustCompile(`^import\s+\w+\s+"`).MatchString(t):
			if m := goImportLine.FindStringSubmatch(strings.TrimSpace(strings.TrimPrefix(t, "import"))); m != nil {
				skip[i] = true
				imps = append(imps, imp{i, m[1], m[2]})
			}
			continue
		}
		if inBlock {
			skip[i] = true
			if m := goImportLine.FindStringSubmatch(l); m != nil {
				imps = append(imps, imp{i, m[1], m[2]})
			}
		}
	}
	var removed []string
	drop := map[int]bool{}
	for _, im := range imps {
		name := im.name
		if name == "_" || name == "." {
			continue
		}
		if name == "" {
			name = goPkgName(im.path)
		}
		if name == "" {
			continue
		}
		re := regexp.MustCompile(`\b` + regexp.QuoteMeta(name) + `\.`)
		used := false
		for i, l := range lines {
			if !skip[i] && re.MatchString(l) {
				used = true
				break
			}
		}
		if !used {
			drop[im.line] = true
			removed = append(removed, im.path)
		}
	}
	if len(drop) == 0 {
		return text, nil
	}
	var out []string
	for i, l := range lines {
		if !drop[i] {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n"), removed
}

var javaImportRe = regexp.MustCompile(`^import\s+([\w.]+)\.(\w+)\s*;\s*(//.*)?$`)

// cleanJavaImports removes "import a.b.C;" when C is never used as a word.
// Static and wildcard imports stay.
func cleanJavaImports(text string) (string, []string) {
	lines := strings.Split(text, "\n")
	skip := map[int]bool{}
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "import ") {
			skip[i] = true
		}
	}
	var removed []string
	drop := map[int]bool{}
	for i, l := range lines {
		if m := javaImportRe.FindStringSubmatch(strings.TrimRight(l, " \t\r")); m != nil {
			if !usedOutside(lines, skip, m[2]) {
				drop[i] = true
				removed = append(removed, m[1]+"."+m[2])
			}
		}
	}
	if len(drop) == 0 {
		return text, nil
	}
	var out []string
	for i, l := range lines {
		if !drop[i] {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n"), removed
}
