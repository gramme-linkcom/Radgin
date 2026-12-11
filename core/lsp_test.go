package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestClangd(t *testing.T) {
	skipTimedOnCI(t)
	if FindClangd("") == "" {
		t.Skip("clangd not installed")
	}
	e := New()
	c, err := e.StartClangd()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	diags := make(chan []Diagnostic, 4)
	c.OnDiagnostics = func(ds []Diagnostic) { diags <- ds }
	src := "#include <bits/stdc++.h>\nusing namespace std;\nint main() {\n    vector<int> v;\n    v.\n    undefined_name = 1;\n}\n"
	items, err := c.Complete(1, src, 4, 6)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, it := range items {
		if it.Insert == "push_back" && strings.HasPrefix(it.Label, "push_back(") {
			found = true
		}
	}
	if !found {
		t.Fatalf("push_back not offered: %d items, first %+v", len(items), items[:min(3, len(items))])
	}
	select {
	case ds := <-diags:
		ok := false
		for _, d := range ds {
			if d.Line == 6 && d.Severity == "error" {
				ok = true
			}
		}
		if !ok {
			t.Fatalf("no error on line 6: %+v", ds)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("no diagnostics")
	}
}

func TestUTF16Col(t *testing.T) {
	if got := utf16Col("ab\nx😀y", 1, 2); got != 3 {
		t.Fatal(got)
	}
	if got := utf16Col("abc", 0, 2); got != 2 {
		t.Fatal(got)
	}
	if got := runeCol("x😀y", 3); got != 2 {
		t.Fatal(got)
	}
}

func TestFileURI(t *testing.T) {
	if runtime.GOOS != "windows" {
		if got := uriPath(fileURI("/tmp/a b/x.go")); got != "/tmp/a b/x.go" {
			t.Fatal(got)
		}
		return
	}
	for p, uri := range map[string]string{
		`C:\a b\日本\x.go`:   "file:///C:/a%20b/%E6%97%A5%E6%9C%AC/x.go",
		`\\srv\share\a.go`: "file://srv/share/a.go",
	} {
		if got := fileURI(p); got != uri {
			t.Errorf("fileURI(%s) = %s", p, got)
		}
		if got := uriPath(uri); got != p {
			t.Errorf("uriPath(%s) = %s", uri, got)
		}
	}
	if got := uriPath("file:///c%3A/x/y.go"); pathKey(got) != pathKey(`C:\X\Y.go`) {
		t.Error(got)
	}
	if got := uriPath("deno:/asset/lib.d.ts"); got != "" {
		t.Error(got)
	}
}

// The client against lsptest's server (the test binary plays it).
func TestLSPClient(t *testing.T) {
	t.Setenv("RADGIN_LSP_HELPER", "1")
	self, _ := os.Executable()
	dir := t.TempDir()
	path := filepath.Join(dir, "a b", "テスト.fk") // the URI needs escaping
	os.MkdirAll(filepath.Dir(path), 0o755)
	type pub struct {
		path string
		ds   []Diagnostic
	}
	pubs := make(chan pub, 16)
	srv := &LSPServer{Name: "fake", Cmd: self, Settings: json.RawMessage(`{"fake":{"answer":42}}`)}
	c, err := New().StartLSP(srv, dir, func(p string, ds []Diagnostic) { pubs <- pub{p, ds} })
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	next := func() pub {
		t.Helper()
		select {
		case p := <-pubs:
			return p
		case <-time.After(10 * time.Second):
			t.Fatal("no diagnostics")
		}
		return pub{}
	}

	text := "def alpha():\n  😀 bad = meh\n  hint\nalpha()\n"
	doc := LSPDoc{Path: path, Text: text, Ver: 5}
	if err := c.Update(doc); err != nil {
		t.Fatal(err)
	}
	p := next()
	want := []Diagnostic{
		{Line: 2, Col: 5, Severity: "error", Message: "bad here"}, // UTF-16 column 5, rune column 4
		{Line: 2, Col: 11, Severity: "warning", Message: "meh here"},
	}
	if p.path != path || !slices.Equal(p.ds, want) {
		t.Fatalf("%s %+v", p.path, p.ds)
	}
	// an older text is not sent
	c.Update(LSPDoc{Path: path, Text: "old", Ver: 4})
	if d := c.docs[pathKey(path)]; d.text != text || d.ver != 1 {
		t.Fatalf("went back: %q %d", d.text, d.ver)
	}

	items, err := c.Complete(doc, 3, 2) // "al|pha()"
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, it := range items {
		got = append(got, it.Insert)
	}
	if strings.Join(got, " ") != "alpha aloha Alphabet" {
		t.Fatalf("completions %q", got)
	}

	hv, err := c.Hover(doc, 3, 1)
	if err != nil || hv == nil {
		t.Fatal(hv, err)
	}
	if !slices.Equal(hv.Code, []string{"func alpha()"}) || hv.Doc != "About alpha: see the docs & more.\n\nconfig: [42]" {
		t.Fatalf("hover %q %q", hv.Code, hv.Doc)
	}

	locs, err := c.Definition(doc, 3, 0)
	if err != nil || len(locs) != 1 {
		t.Fatal(locs, err)
	}
	if l := locs[0]; pathKey(l.Path) != pathKey(path) || l.Line != 0 || l.Col != 4 {
		t.Fatalf("definition %+v", l)
	}

	c.CloseDoc(path)
	if len(c.docs) != 0 {
		t.Fatal("still open")
	}
	c.Close()
	if c.Alive() {
		t.Fatal("still running")
	}
}

func TestSplitHover(t *testing.T) {
	for _, c := range []struct {
		raw, code, doc string
	}{
		{`{"kind":"markdown","value":"` + "```go\\nfunc fmt.Println(a ...any) (n int, err error)\\n```\\n\\n---\\n\\nPrintln formats using the default formats.\\n\\n\\n---\\n\\n[`fmt.Println` on pkg.go.dev](https://pkg.go.dev/fmt#Println)" + `"}`,
			"func fmt.Println(a ...any) (n int, err error)", "Println formats using the default formats.\n\nfmt.Println on pkg.go.dev"},
		{`{"kind":"markdown","value":"` + "```python\\n(function) def print(\\n    *values: object\\n) -> None\\n```\\n---\\nPrints the values.\\n\\n&nbsp;&nbsp;sep\\\\_char: string" + `"}`,
			"(function) def print(|    *values: object|) -> None", "Prints the values.\n\n  sep_char: string"},
		{`{"kind":"plaintext","value":"int x\n\nThe x."}`, "int x", "The x."},
		{`[{"language":"go","value":"var x int"},"doc *here*"]`, "var x int", "doc *here*"},
	} {
		text, plain := hoverText(json.RawMessage(c.raw))
		hv := splitHover(text, plain)
		if code := strings.Join(hv.Code, "|"); code != c.code || hv.Doc != c.doc {
			t.Errorf("%s:\n got %q %q", c.raw, code, hv.Doc)
		}
	}
}

func TestLSPFor(t *testing.T) {
	self, _ := os.Executable()
	dir := t.TempDir()
	proj := filepath.Join(dir, "proj")
	os.MkdirAll(filepath.Join(proj, "sub"), 0o755)
	os.WriteFile(filepath.Join(proj, "go.mod"), []byte("module x\n"), 0o644)
	e := New()
	s := e.GetSettings()
	if srv, _ := e.LSPFor(filepath.Join(proj, "sub", "a.go")); srv != nil {
		t.Fatal("on by default")
	}
	// a user entry is on by itself, by extension (any case, dot or not)
	s.LSPServers = []LSPServer{{Ext: []string{".FK"}, Cmd: self, Root: []string{"go.mod"}}}
	e.UseSettings(s)
	srv, root := e.LSPFor(filepath.Join(proj, "sub", "a.fk"))
	if srv == nil || root != proj || srv.Name != strings.TrimSuffix(filepath.Base(self), filepath.Ext(self)) {
		t.Fatalf("%+v %s", srv, root)
	}
	// "cmd": "" turns a language off
	s.LSPOn = []string{"go"}
	s.LSPServers = []LSPServer{{Ext: []string{"go"}}}
	e.UseSettings(s)
	if srv, _ := e.LSPFor(filepath.Join(proj, "a.go")); srv != nil {
		t.Fatal("not turned off")
	}
	s.LSPServers = nil
	e.UseSettings(s)
	srv, root = e.LSPFor(filepath.Join(proj, "sub", "a.go"))
	if lookTool("gopls") == "" {
		if srv != nil {
			t.Fatal("no gopls, yet", srv.Name)
		}
		return
	}
	if srv == nil || srv.Name != "gopls" || root != proj {
		t.Fatalf("%+v %s", srv, root)
	}
	if _, root := e.LSPFor(filepath.Join(dir, "b.go")); root != dir {
		t.Fatal("outside a project:", root)
	}
}

// waitDiags waits for diagnostics of path that satisfy ok.
func waitDiags(t *testing.T, pubs chan map[string][]Diagnostic, ok func(map[string][]Diagnostic) bool) map[string][]Diagnostic {
	t.Helper()
	all := map[string][]Diagnostic{}
	end := time.After(60 * time.Second)
	for !ok(all) {
		select {
		case m := <-pubs:
			for k, v := range m {
				all[k] = v
			}
		case <-end:
			t.Fatalf("diagnostics so far: %+v", all)
		}
	}
	return all
}

func TestGopls(t *testing.T) {
	if lookTool("gopls") == "" {
		t.Skip("gopls not installed")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module m\n\ngo 1.21\n"), 0o644)
	path := filepath.Join(dir, "main.go")
	src := "package main\n\nimport \"fmt\"\n\nfunc helper() int { return 1 }\n\nfunc main() {\n\tfmt.Println(helper())\n\tfmt.Pri\n\tundefinedName()\n}\n"
	os.WriteFile(path, []byte(src), 0o644)
	e := New()
	s := e.GetSettings()
	s.LSPOn = []string{"go"}
	e.UseSettings(s)
	srv, root := e.LSPFor(path)
	pubs := make(chan map[string][]Diagnostic, 16)
	c, err := e.StartLSP(srv, root, func(p string, ds []Diagnostic) { pubs <- map[string][]Diagnostic{p: ds} })
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	d := LSPDoc{Path: path, Text: src, Ver: 1}
	locs, err := c.Definition(d, 7, 14) // fmt.Println(he|lper())
	if err != nil || len(locs) == 0 || locs[0].Line != 4 || locs[0].Col != 5 {
		t.Fatalf("definition %+v %v", locs, err)
	}
	items, err := c.Complete(d, 8, 8) // fmt.Pri|
	if err != nil || !slices.ContainsFunc(items, func(it LSPItem) bool { return it.Insert == "Println" }) {
		t.Fatalf("completion %+v %v", items, err)
	}
	if hv, err := c.Hover(d, 7, 14); err != nil || hv == nil || !strings.Contains(strings.Join(hv.Code, " "), "func helper() int") {
		t.Fatalf("hover %+v %v", hv, err)
	}
	waitDiags(t, pubs, func(m map[string][]Diagnostic) bool {
		return slices.ContainsFunc(m[path], func(d Diagnostic) bool { return d.Line == 10 && d.Severity == "error" })
	})
}

// clangd for files outside a project: C++ with the -std of the settings
// (std::ranges needs C++20), C with its own default.
func TestClangdLooseFiles(t *testing.T) {
	skipTimedOnCI(t)
	if FindClangd("") == "" {
		t.Skip("clangd not installed")
	}
	dir := t.TempDir()
	e := New()
	s := e.GetSettings()
	s.LSPOn = []string{"cpp"}
	e.UseSettings(s)
	cpp, cfile := filepath.Join(dir, "a.cpp"), filepath.Join(dir, "b.c")
	cppSrc := "#include <vector>\n#include <algorithm>\nint main() {\n    std::vector<int> v{3, 1, 2};\n    std::ranges::sort(v);\n    undefined_name = 1;\n}\n"
	cSrc := "#include <stdio.h>\nint main(void) {\n    printf(\"%d\\n\", 1);\n    undefined_c = 1;\n    return 0;\n}\n"
	srv, root := e.LSPFor(cpp)
	if srv == nil {
		t.Fatal("no clangd")
	}
	pubs := make(chan map[string][]Diagnostic, 16)
	c, err := e.StartLSP(srv, root, func(p string, ds []Diagnostic) { pubs <- map[string][]Diagnostic{p: ds} })
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Update(LSPDoc{Path: cpp, Text: cppSrc, Ver: 1})
	c.Update(LSPDoc{Path: cfile, Text: cSrc, Ver: 1})
	all := waitDiags(t, pubs, func(m map[string][]Diagnostic) bool { return len(m[cpp]) > 0 && len(m[cfile]) > 0 })
	for p, line := range map[string]int{cpp: 6, cfile: 4} {
		for _, d := range all[p] {
			if d.Severity == "error" && d.Line != line {
				t.Errorf("%s: %+v", filepath.Base(p), d)
			}
		}
	}
	c.Close()

	// the flags really come from the settings: with C++17, no std::ranges
	s.Flags = "-std=gnu++17"
	e.UseSettings(s)
	c, err = e.StartLSP(srv, root, func(p string, ds []Diagnostic) { pubs <- map[string][]Diagnostic{p: ds} })
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Update(LSPDoc{Path: cpp, Text: cppSrc, Ver: 1})
	waitDiags(t, pubs, func(m map[string][]Diagnostic) bool {
		return slices.ContainsFunc(m[cpp], func(d Diagnostic) bool { return d.Line == 5 && d.Severity == "error" })
	})
}

func TestDenoLSP(t *testing.T) {
	if lookTool("deno") == "" {
		t.Skip("deno not installed")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "main.ts")
	src := "function twice(n: number): number {\n  return n * 2;\n}\nconst s: number = \"x\";\nconsole.log(twice(s), Math.fl);\n"
	e := New()
	s := e.GetSettings()
	s.LSPOn = []string{"js"}
	e.UseSettings(s)
	srv, root := e.LSPFor(path)
	if srv == nil {
		t.Fatal("no server for .ts")
	}
	if lookTool("typescript-language-server") == "" && srv.Name != "deno lsp" {
		t.Fatal(srv.Name)
	}
	pubs := make(chan map[string][]Diagnostic, 16)
	c, err := e.StartLSP(srv, root, func(p string, ds []Diagnostic) { pubs <- map[string][]Diagnostic{p: ds} })
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	d := LSPDoc{Path: path, Text: src, Ver: 1}
	items, err := c.Complete(d, 4, 29) // Math.fl|
	if err != nil || !slices.ContainsFunc(items, func(it LSPItem) bool { return it.Insert == "floor" }) {
		t.Fatalf("completion %+v %v", items, err)
	}
	locs, err := c.Definition(d, 4, 13) // tw|ice(s)
	if err != nil || len(locs) == 0 || locs[0].Line != 0 || locs[0].Col != 9 {
		t.Fatalf("definition %+v %v", locs, err)
	}
	waitDiags(t, pubs, func(m map[string][]Diagnostic) bool {
		return slices.ContainsFunc(m[path], func(d Diagnostic) bool { return d.Line == 4 && d.Severity == "error" })
	})
}
