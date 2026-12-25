package core

import (
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// ---------------------------------------------------------------- positions and paths

// fileURI turns a path into a file: URI.
func fileURI(p string) string {
	p = filepath.ToSlash(p)
	u := url.URL{Scheme: "file"}
	if rest, ok := strings.CutPrefix(p, "//"); ok { // \\server\share
		host, path, _ := strings.Cut(rest, "/")
		u.Host, u.Path = host, "/"+path
	} else {
		if !strings.HasPrefix(p, "/") {
			p = "/" + p
		}
		u.Path = p
	}
	return u.String()
}

// uriPath turns a file: URI back into a path ("" for any other kind).
func uriPath(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || !strings.EqualFold(u.Scheme, "file") {
		return ""
	}
	p := u.Path
	if u.Host != "" && u.Host != "localhost" {
		p = "//" + u.Host + p
	}
	if runtime.GOOS == "windows" && len(p) >= 3 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	return filepath.Clean(filepath.FromSlash(p))
}

// pathKey compares paths as the file system does.
func pathKey(p string) string {
	p = filepath.Clean(p)
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

// utf16Col converts a rune column on line to UTF-16 code units.
func utf16Col(text string, line, col int) int {
	n := 0
	for i, r := range []rune(lineOf(text, nil, line)) {
		if i >= col {
			break
		}
		n++
		if r >= 0x10000 {
			n++
		}
	}
	return n
}

// runeCol converts a UTF-16 column on line to runes.
func runeCol(line string, u16 int) int {
	n, k := 0, 0
	for _, r := range line {
		if n >= u16 {
			break
		}
		n++
		if r >= 0x10000 {
			n++
		}
		k++
	}
	return k
}

func lineStarts(text string) []int {
	ls := []int{0}
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			ls = append(ls, i+1)
		}
	}
	return ls
}

// lineOf returns line l of text (without its line break); starts, when
// given, are the line starts.
func lineOf(text string, starts []int, l int) string {
	if starts == nil {
		for ; l > 0; l-- {
			i := strings.IndexByte(text, '\n')
			if i < 0 {
				return ""
			}
			text = text[i+1:]
		}
	} else {
		if l < 0 || l >= len(starts) {
			return ""
		}
		text = text[starts[l]:]
	}
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		text = text[:i]
	}
	return strings.TrimSuffix(text, "\r")
}

// identBefore is the word that ends at rune column col of line.
func identBefore(line string, col int) string {
	rs := []rune(line)
	col = min(col, len(rs))
	i := col
	for i > 0 && isWordRune(rs[i-1]) {
		i--
	}
	return string(rs[i:col])
}

func isWordRune(r rune) bool {
	return r == '_' || r == '$' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= 0x80
}

// oneLine squeezes text onto one line of at most n runes.
func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if rs := []rune(s); len(rs) > n {
		s = string(rs[:n-1]) + "…"
	}
	return s
}

// tailBuf keeps the end of what is written to it (a server's stderr).
type tailBuf struct {
	mu  sync.Mutex
	b   []byte
	max int
}

func (t *tailBuf) Write(p []byte) (int, error) {
	t.mu.Lock()
	t.b = append(t.b, p...)
	if over := len(t.b) - t.max; over > 0 {
		t.b = t.b[:copy(t.b, t.b[over:])]
	}
	t.mu.Unlock()
	return len(p), nil
}

// last is its last line.
func (t *tailBuf) last() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := strings.TrimSpace(strings.ToValidUTF8(string(t.b), ""))
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	return oneLine(s, 200)
}
