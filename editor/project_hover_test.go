package editor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"radgin/theme"
)

// The hover over a class of another package (and its method) shows its
// declaration in that file; F12 opens it there.
func TestProjectHoverJava(t *testing.T) {
	root := t.TempDir()
	write := func(rel, s string) string {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(s), 0o644)
		return p
	}
	main := write("week25/app/Main.java", "package week25.app;\n\nimport week25.model.Person;\n\nclass Main {\n    public static void main(String[] args) {\n        Person p = new Person(\"mikami\", 30);\n        p.show();\n    }\n}\n")
	write("week25/model/Person.java", "package week25.model;\n\npublic class Person {\n    public Person(String name, int age) {}\n\n    public void show() {}\n}\n")
	b, _ := os.ReadFile(main)
	e := NewCodeEditor(theme.LoadFonts("", ""))
	e.Lang = LangJava
	e.SetText(string(b))
	e.FilePath = func() string { return main }
	posted := make(chan func(), 4)
	e.Post = func(fn func()) { posted <- fn }
	run := func() {
		select {
		case fn := <-posted:
			fn()
		case <-time.After(5 * time.Second):
			t.Fatal("nothing came back")
		}
	}
	off := strings.Index(string(b), "show") + 1
	e.hov.start = off - 1
	e.projectHover(off, off-1)
	run()
	if e.hov.info == nil || !strings.Contains(e.hov.info.Title, "show") || !strings.Contains(strings.Join(e.hov.info.Lines, "\n"), "Person.java（6 行目）") {
		t.Fatalf("hover %+v", e.hov.info)
	}
	var opened string
	var line int
	e.OpenDef = func(p string, l, c int) { opened, line = p, l }
	e.PlaceCaret(len([]rune(string(b[:strings.Index(string(b), "Person p")]))) + 1)
	e.senseDefinition()
	run()
	if !strings.HasSuffix(opened, "Person.java") || line != 2 {
		t.Fatalf("F12 opened %q line %d", opened, line)
	}
}

// C++: a struct and a function of a header the file includes with "".
func TestProjectHoverCxx(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "lib"), 0o755)
	os.WriteFile(filepath.Join(root, "lib", "person.h"), []byte("#pragma once\n#include <string>\n\nstruct Person {\n    std::string name;\n    int age;\n    void show() const;\n};\n\nint twice(int x);\n"), 0o644)
	main := filepath.Join(root, "main.cpp")
	text := "#include \"lib/person.h\"\n\nint main() {\n    Person p{\"mikami\", 30};\n    p.show();\n    return twice(p.age);\n}\n"
	os.WriteFile(main, []byte(text), 0o644)
	e := NewCodeEditor(theme.LoadFonts("", ""))
	e.SetText(text)
	e.FilePath = func() string { return main }
	posted := make(chan func(), 4)
	e.Post = func(fn func()) { posted <- fn }
	for _, c := range []struct{ at, want string }{{"Person p", "Person"}, {"twice", "twice"}} {
		start := strings.Index(text, c.at)
		e.hov.start = start
		if hv := e.localHover(start + 1); hv != nil {
			t.Logf("%s: the file alone already explains it: %+v", c.at, hv)
		}
		e.cxxProjectHover(start+1, start)
		select {
		case fn := <-posted:
			fn()
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: nothing came back", c.at)
		}
		all := e.hov.info.Title + "\n" + strings.Join(e.hov.info.Lines, "\n")
		if !strings.Contains(all, c.want) || !strings.Contains(all, "lib/person.h") {
			t.Errorf("%s: %+v", c.at, e.hov.info)
		}
	}
}
