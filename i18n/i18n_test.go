package i18n

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sample = `# comment
msgid ""
msgstr ""
"Language: fr\n"
"X-Language-Name: Français\n"

#: a.go:1
msgid "保存"
msgstr "Enregistrer"

msgid "長い"
msgstr ""
"ligne un\n"
"ligne \"deux\""

#, fuzzy
msgid "怪しい"
msgstr "douteux"

msgid "空"
msgstr ""

msgctxt "menu"
msgid "開く"
msgstr "Ouvrir (menu)"

#, c-format
msgid "%d 件"
msgstr "%d éléments"

#, c-format
msgid "%s が %d 個"
msgstr "%d pour %s"

msgid "複数"
msgid_plural "複数s"
msgstr[0] "un"
msgstr[1] "deux"
`

func TestParse(t *testing.T) {
	c, err := Parse([]byte("\xef\xbb\xbf" + sample))
	if err != nil {
		t.Fatal(err)
	}
	if c.Lang != "fr" || c.Name != "Français" {
		t.Errorf("header: %q %q", c.Lang, c.Name)
	}
	want := map[string]string{
		"保存": "Enregistrer", "長い": "ligne un\nligne \"deux\"", "menu\x04開く": "Ouvrir (menu)",
		"%d 件": "%d éléments", "複数": "un",
	}
	for k, v := range want {
		if c.M[k] != v {
			t.Errorf("%q = %q, want %q", k, c.M[k], v)
		}
	}
	for _, k := range []string{"怪しい", "空", "%s が %d 個"} {
		if _, ok := c.M[k]; ok {
			t.Errorf("%q should have been left out", k)
		}
	}
	if len(c.Warnings) != 1 || !strings.Contains(c.Warnings[0], "%s が %d 個") {
		t.Errorf("warnings: %v", c.Warnings)
	}
}

func TestFallbackAndSet(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RADGIN_LANG_DIR", dir)
	os.WriteFile(filepath.Join(dir, "fr.po"), []byte(sample), 0o644)
	os.WriteFile(filepath.Join(dir, "bad name.po"), []byte(sample), 0o644)
	os.WriteFile(filepath.Join(dir, "en.po"), []byte(sample), 0o644) // must not replace the built-in
	var codes []string
	for _, l := range List() {
		codes = append(codes, l.Code+":"+l.Name)
	}
	if strings.Join(codes, ",") != "ja:日本語,en:English,fr:Français" {
		t.Fatalf("list: %v", codes)
	}
	defer Set("ja")

	Set("ja")
	if T("保存") != "保存" {
		t.Error("Japanese changed the text")
	}
	Set("en")
	if T("保存") != "Save" || T("存在しない") != "存在しない" {
		t.Errorf("en: %q %q", T("保存"), T("存在しない"))
	}
	warns, err := Set("fr")
	if err != nil || len(warns) != 1 {
		t.Fatalf("fr: %v %v", warns, err)
	}
	if T("保存") != "Enregistrer" || TC("menu", "開く") != "Ouvrir (menu)" || TC("none", "開く") != "開く" {
		t.Errorf("fr: %q %q", T("保存"), TC("menu", "開く"))
	}
	// not in fr: English, then the source
	if T("キャンセル") != "Cancel" {
		t.Errorf("fallback to English: %q", T("キャンセル"))
	}
	if Current() != "fr" {
		t.Errorf("current %q", Current())
	}
}

func TestResolve(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RADGIN_LANG_DIR", dir)
	os.WriteFile(filepath.Join(dir, "pt-BR.po"), []byte(sample), 0o644)
	os.WriteFile(filepath.Join(dir, "fr.po"), []byte(sample), 0o644)
	for in, want := range map[string]string{"ja": "ja", "en": "en", "fr": "fr", "fr-CA": "fr", "pt_BR": "pt-BR", "pt-PT": "en", "de": "en", "xx": "en", "ja-JP": "ja"} {
		if got := Resolve(in); got != want {
			t.Errorf("Resolve(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestVerbs(t *testing.T) {
	for _, c := range []struct {
		a, b string
		ok   bool
	}{{"%d 件", "%d items", true}, {"90% を超えています", "over 90% (watch out)", true}, {"%d%%", "%d percent", true}, {"%s %d", "%d %s", false}, {"%d %s", "%[2]s %[1]d", true}, {"%d %s", "%[2]d %[1]s", false}, {"%d %s", "%[1]d", false}, {"%s", "plain", false}, {"100%", "100 %", true}, {"%-5.2f x", "%-5.2f y", true}} {
		if sameVerbs(c.a, c.b) != c.ok {
			t.Errorf("%q vs %q: want %v", c.a, c.b, c.ok)
		}
	}
}

func TestBuiltinEnglishParses(t *testing.T) {
	c := builtinEN()
	if c == nil || len(c.M) < 50 || len(c.Warnings) != 0 || c.Name != "English" {
		t.Fatalf("en.po: %+v", c)
	}
}

func TestHugeFileRefused(t *testing.T) {
	p := filepath.Join(t.TempDir(), "big.po")
	os.WriteFile(p, make([]byte, maxFile+1), 0o644)
	if _, err := ParseFile(p); err == nil {
		t.Error("a huge file was read")
	}
}
