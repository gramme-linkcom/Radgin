package editor

import "testing"

func kindsOf(L *LangDef, lines ...string) []map[string]tokKind {
	var out []map[string]tokKind
	st := lsNormal
	for _, l := range lines {
		r := []rune(l)
		var sp []span
		sp, st = lexLang(L, r, st, nil)
		m := map[string]tokKind{}
		for _, s := range sp {
			m[string(r[s.start:s.end])] = s.kind
		}
		out = append(out, m)
	}
	return out
}

func TestLexLang(t *testing.T) {
	check := func(name string, got map[string]tokKind, word string, want tokKind) {
		t.Helper()
		if k, ok := got[word]; !ok || k != want {
			t.Errorf("%s: %q = %v (ok %v), want %v; all %v", name, word, k, ok, want, got)
		}
	}
	g := kindsOf(LangGo, "func main() { // hi", "s := `a", "b` + \"x\"")
	check("go", g[0], "func", tkKeyword)
	check("go", g[0], "main", tkFunc)
	check("go", g[0], "// hi", tkComment)
	check("go", g[1], "`a", tkString)
	check("go", g[2], "b`", tkString)
	check("go", g[2], `"x"`, tkString)

	p := kindsOf(LangPy, "@dataclass", "def f(x): # c", `s = """doc`, `end"""`, "x = 3.5e-3")
	check("py", p[0], "@dataclass", tkPreproc)
	check("py", p[1], "def", tkKeyword)
	check("py", p[1], "# c", tkComment)
	check("py", p[2], `"""doc`, tkString)
	check("py", p[3], `end"""`, tkString)
	check("py", p[4], "3.5e-3", tkNumber)

	h := kindsOf(LangHTML, `<div class="a">text</div> <!-- c -->`)
	check("html", h[0], "div", tkKeyword)
	check("html", h[0], "class", tkType)
	check("html", h[0], `"a"`, tkString)
	check("html", h[0], "<!-- c -->", tkComment)

	c := kindsOf(LangCS, "#region X", "public class A { string s = \"x\"; }")
	check("cs", c[0], "#region X", tkPreproc)
	check("cs", c[1], "public", tkKeyword)
	check("cs", c[1], "string", tkType)

	m := kindsOf(LangMarkdown, "# Title", "```go", "x := 1", "```", "a `code` **b**")
	check("md", m[0], "# Title", tkKeyword)
	check("md", m[2], "x := 1", tkString)
	check("md", m[4], "`code`", tkString)
	check("md", m[4], "**b**", tkType)

	s := kindsOf(LangSQL, "SELECT * FROM t -- c")
	check("sql", s[0], "SELECT", tkKeyword)
	check("sql", s[0], "-- c", tkComment)

	sh := kindsOf(LangShell, `echo "$HOME" ${x} # c`)
	check("sh", sh[0], "echo", tkKeyword)
	check("sh", sh[0], "${x}", tkType)
	check("sh", sh[0], "# c", tkComment)

	j := kindsOf(LangJSON, `{"a": true, "u": "http://x"}`)
	check("json", j[0], "true", tkKeyword)
	check("json", j[0], `"http://x"`, tkString)

	if LangFor("a/b/main.go") != LangGo || LangFor("x.TSX") != LangTS || LangFor("README.md") != LangMarkdown || LangFor("Makefile") != LangShell || LangFor("a.cpp") != LangCpp {
		t.Errorf("langFor")
	}
}
