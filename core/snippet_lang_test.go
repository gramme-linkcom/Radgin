package core

import "testing"

func TestSnippetForLang(t *testing.T) {
	s := Snippet{Lang: "javascript, typescript"}
	if !s.ForLang("typescript") || s.ForLang("java") {
		t.Fatal("list of languages")
	}
	if !(Snippet{}).ForLang("go") {
		t.Fatal("no language: everywhere")
	}
	// settings saved before languages: the default C++ snippets get "cpp" back,
	// a changed one stays for every language
	def := defaultSettings().Snippets
	old := []Snippet{{def[0].Prefix, def[0].Description, def[0].Body, "", ""}, {def[1].Prefix, "", "changed", "", ""}}
	tagOldSnippets(old)
	if old[0].Lang != "cpp" || old[1].Lang != "" {
		t.Fatalf("%+v", old)
	}
}
