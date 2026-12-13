package i18n

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"strings"
)

const (
	maxFile    = 4 << 20
	maxEntries = 50000
)

// Catalog is one language: source (Japanese) text -> translation.
type Catalog struct {
	M        map[string]string
	Name     string   // the language's own name (header X-Language-Name)
	Lang     string   // header Language
	Warnings []string // entries that were left out, and why
}

// ParseFile reads a .po file.
func ParseFile(path string) (*Catalog, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if fi.Size() > maxFile {
		return nil, fmt.Errorf("翻訳ファイルが大きすぎます（%d MB まで）", maxFile>>20)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(b)
}

// Parse reads gettext .po text: msgctxt, msgid, msgstr (and msgstr[0] of a
// plural, whose msgid_plural is ignored), multi-line strings, comments.
// Entries marked fuzzy or left empty are skipped. A translation whose
// printf verbs differ from the source's is left out (a community file must
// not be able to crash or garble a message), and is listed in Warnings.
func Parse(b []byte) (*Catalog, error) {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	c := &Catalog{M: map[string]string{}}
	var ctx, id, str string
	var field *string
	var have, fuzzy bool
	flush := func() {
		defer func() { ctx, id, str, have, fuzzy, field = "", "", "", false, false, nil }()
		if !have {
			return
		}
		if id == "" && ctx == "" { // the header
			for _, ln := range strings.Split(str, "\n") {
				k, v, ok := strings.Cut(ln, ":")
				if !ok {
					continue
				}
				switch strings.TrimSpace(k) {
				case "Language":
					c.Lang = strings.TrimSpace(v)
				case "X-Language-Name":
					c.Name = strings.TrimSpace(v)
				}
			}
			return
		}
		if fuzzy || str == "" {
			return
		}
		key := id
		if ctx != "" {
			key = ctx + "\x04" + id
		}
		if !sameVerbs(id, str) {
			c.Warnings = append(c.Warnings, fmt.Sprintf("書式（%%s など）が原文と違います: %q", id))
			return
		}
		if len(c.M) >= maxEntries {
			return
		}
		c.M[key] = str
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		ln := strings.TrimSpace(sc.Text())
		switch {
		case ln == "":
			flush()
		case strings.HasPrefix(ln, "#,"):
			if strings.Contains(ln, "fuzzy") {
				fuzzy = true
			}
		case strings.HasPrefix(ln, "#"):
		case strings.HasPrefix(ln, "msgctxt "):
			if have {
				flush()
			}
			field = &ctx
			*field = unquote(ln[len("msgctxt "):])
		case strings.HasPrefix(ln, "msgid_plural "):
			field = new(string) // ignored
		case strings.HasPrefix(ln, "msgid "):
			if have {
				flush()
			}
			field, have = &id, true
			*field = unquote(ln[len("msgid "):])
		case strings.HasPrefix(ln, "msgstr[0] "), strings.HasPrefix(ln, "msgstr "):
			field = &str
			*field = unquote(ln[strings.IndexByte(ln, ' ')+1:])
		case strings.HasPrefix(ln, "msgstr["):
			field = new(string) // the other plural forms
		case strings.HasPrefix(ln, "\""):
			if field != nil {
				*field += unquote(ln)
			}
		}
	}
	flush()
	return c, sc.Err()
}

func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return ""
	}
	s = s[1 : len(s)-1]
	if !strings.Contains(s, "\\") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case '"':
			b.WriteByte('"')
		case '\\':
			b.WriteByte('\\')
		default:
			b.WriteByte('\\')
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// Quote is unquote's reverse (for writing a .po or .pot).
func Quote(s string) string {
	r := strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", "\\n", "\t", "\\t", "\r", "\\r")
	return "\"" + r.Replace(s) + "\""
}

// verbs maps the argument number of each printf verb of s to the verb
// ("%d %s" -> {1:"d", 2:"s"}; "%[2]s %[1]d" -> {2:"s", 1:"d"}; "%%" is not
// one). A translation may reorder the arguments with %[n]s, but must use
// every argument with the same verb as the source.
func verbs(s string) map[int]string {
	out := map[int]string{}
	next := 1
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			continue
		}
		j := i + 1
		idx := 0
		for j < len(s) && strings.IndexByte("+-# 0123456789.*[]", s[j]) >= 0 {
			if s[j] == '[' {
				k := j + 1
				n := 0
				for k < len(s) && s[k] >= '0' && s[k] <= '9' {
					n = n*10 + int(s[k]-'0')
					k++
				}
				if k < len(s) && s[k] == ']' {
					idx = n
					j = k
				}
			}
			j++
		}
		if j >= len(s) {
			break
		}
		if s[j] != '%' && strings.IndexByte("vTtbcdoOqxXUeEfFgGsp", s[j]) >= 0 { // a bare "%" (as in "90% を") is text
			if idx == 0 {
				idx = next
			}
			out[idx] = string(s[j])
			next = idx + 1
		}
		i = j
	}
	return out
}

func sameVerbs(a, b string) bool {
	x, y := verbs(a), verbs(b)
	if len(x) != len(y) {
		return false
	}
	for k, v := range x {
		if y[k] != v {
			return false
		}
	}
	return true
}
