// Package i18n is Radgin's translation: the strings in the source are
// Japanese, and a language is a gettext .po file whose msgid is that
// Japanese text. Japanese is "no catalog"; English is built in; any other
// language is a .po file the user (or the community) puts in Dir().
//
// A missing translation falls back to English, then to the Japanese source,
// so a half-translated file never shows an empty label.
package i18n

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
)

//go:embed en.po
var builtin embed.FS

// Lang is a language that can be chosen.
type Lang struct {
	Code    string // "ja", "en", "fr", "pt-BR": the file name without .po
	Name    string // shown in the list, in the language itself ("English")
	Builtin bool
	Path    string // of a user file
}

// Dir is where translation files go: <UserConfigDir>/radgin/lang
// (RADGIN_LANG_DIR overrides, for tests).
func Dir() string {
	if d := os.Getenv("RADGIN_LANG_DIR"); d != "" {
		return d
	}
	c, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(c, "radgin", "lang")
}

type state struct {
	code string
	cur  *Catalog // the chosen language (nil: Japanese)
	en   *Catalog // the fallback
}

var st atomic.Pointer[state]

func init() { st.Store(&state{code: "ja"}) }

// T returns s in the chosen language.
func T(s string) string {
	x := st.Load()
	if x.cur != nil {
		if t, ok := x.cur.M[s]; ok {
			return t
		}
	}
	if x.en != nil && x.cur != x.en {
		if t, ok := x.en.M[s]; ok && x.code != "ja" {
			return t
		}
	}
	return s
}

// TC is T with a context (msgctxt), for a word that means two things.
func TC(ctx, s string) string {
	if t := T(ctx + "\x04" + s); t != ctx+"\x04"+s {
		return t
	}
	return s
}

// N marks a string to be translated later (where it is shown, T is called):
// it returns s as it is. The extractor reads N, T, Tf and TC.
func N(s string) string { return s }

// Current is the code of the language in use.
func Current() string { return st.Load().code }

func builtinEN() *Catalog {
	b, _ := builtin.ReadFile("en.po")
	c, _ := Parse(b)
	return c
}

// List is the languages that can be chosen: Japanese, English, then the
// files in Dir() (a file named en.po there replaces nothing: it is ignored).
func List() []Lang {
	out := []Lang{{Code: "ja", Name: "日本語", Builtin: true}, {Code: "en", Name: "English", Builtin: true}}
	ents, _ := os.ReadDir(Dir())
	for _, e := range ents {
		code := strings.TrimSuffix(e.Name(), ".po")
		if e.IsDir() || code == e.Name() || code == "ja" || code == "en" || !validCode(code) {
			continue
		}
		p := filepath.Join(Dir(), e.Name())
		l := Lang{Code: code, Name: code, Path: p}
		if c, err := ParseFile(p); err == nil && c.Name != "" {
			l.Name = c.Name
		}
		out = append(out, l)
	}
	sort.SliceStable(out[2:], func(i, j int) bool { return out[2+i].Code < out[2+j].Code })
	return out
}

func validCode(s string) bool {
	if s == "" || len(s) > 16 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// Resolve turns a setting ("" = the system's language) into a language
// code that exists: the system language when there is a file for it, else
// English (Japanese stays Japanese).
func Resolve(setting string) string {
	have := map[string]bool{}
	for _, l := range List() {
		have[strings.ToLower(l.Code)] = true
	}
	try := func(c string) string {
		c = strings.ReplaceAll(c, "_", "-")
		for c != "" {
			if have[strings.ToLower(c)] {
				return c
			}
			i := strings.LastIndexByte(c, '-')
			if i < 0 {
				break
			}
			c = c[:i]
		}
		return ""
	}
	if setting != "" {
		if r := try(setting); r != "" {
			return r
		}
		return "en"
	}
	if r := try(systemLocale()); r != "" {
		return r
	}
	return "en"
}

// Set switches to a language (a code from List). It returns what could not
// be used in its file (see Catalog.Warnings), and an error when the file
// cannot be read (then the language stays as it was).
func Set(code string) ([]string, error) {
	n := &state{code: code}
	switch {
	case code == "ja" || code == "":
		n.code = "ja"
	case code == "en":
		n.en = builtinEN()
		n.cur = n.en
	default:
		n.en = builtinEN()
		for _, l := range List() {
			if strings.EqualFold(l.Code, code) && l.Path != "" {
				c, err := ParseFile(l.Path)
				if err != nil {
					return nil, err
				}
				n.cur = c
				st.Store(n)
				return c.Warnings, nil
			}
		}
		n.code = "en"
		n.cur = n.en
	}
	st.Store(n)
	if n.cur != nil {
		return n.cur.Warnings, nil
	}
	return nil, nil
}

// Err is an error whose text is translated when it is read, so it can be
// declared at package level (before the language is chosen).
type Err string

func (e Err) Error() string { return T(string(e)) }

// Tf translates a format string and then formats it.
func Tf(format string, args ...any) string { return fmt.Sprintf(T(format), args...) }

// Errorf is fmt.Errorf with a translated format.
func Errorf(format string, args ...any) error { return fmt.Errorf(T(format), args...) }
