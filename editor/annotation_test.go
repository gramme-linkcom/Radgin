package editor

import (
	"strings"
	"testing"

	"gioui.org/io/key"
)

// typed sends s as the system does for typed text.
func typed(e *CodeEditor, s string) {
	e.onEdit(key.EditEvent{Range: key.Range{Start: e.caret, End: e.caret}, Text: s})
}

func TestJavaAnnotations(t *testing.T) {
	const class = "class Circle extends Shape {\n    $0\n    double area() { return 0; }\n}\n"
	e := newTestEditor(class)
	e.Lang = LangFor("Circle.java")
	e.composition.Start = -1
	typed(e, "@")
	if e.comp == nil || e.comp.items[0].Label != "Override" {
		t.Fatalf("after @: %+v", e.comp)
	}
	typed(e, "o") // the case does not matter
	if e.comp == nil || len(e.comp.items) != 1 || e.comp.items[0].Label != "Override" {
		t.Fatalf("after @o: %+v", e.comp)
	}
	e.acceptCompletion()
	if s := e.Buf.String(); !strings.Contains(s, "    @Override\n    double area()") || strings.Contains(s, "import") {
		t.Fatalf("accepted: %q", s)
	}
	// written out in full nothing is left to choose: Enter is a new line
	e = newTestEditor(class)
	e.Lang = LangFor("Circle.java")
	e.composition.Start = -1
	for _, c := range "@Override" {
		typed(e, string(c))
	}
	if e.comp != nil {
		t.Fatalf("after @Override: %+v", e.comp.items)
	}
	// not in comments and strings
	for _, src := range []string{"/**\n * $0\n */\nclass A {}", "class A { // $0\n}", "class A { String s = \"a$0\"; }"} {
		e = newTestEditor(src)
		e.Lang = LangFor("A.java")
		e.composition.Start = -1
		typed(e, "@")
		if e.comp != nil {
			t.Errorf("%q: %+v", src, e.comp.items)
		}
	}
	// the annotations of the file's libraries
	e = newTestEditor("import org.junit.Test;\nclass A {\n  @Test void a() {}\n  $0\n}")
	e.Lang = LangFor("A.java")
	e.composition.Start = -1
	typed(e, "@")
	typed(e, "T")
	if e.comp == nil || labelsOf(e.comp.items) == "" || e.comp.items[0].Label != "Test" {
		t.Fatalf("after @T: %+v", e.comp)
	}
}
