package editor

import "testing"

// confirm picks the item with this label from the list and accepts it
func confirm(t *testing.T, e *CodeEditor, label string) {
	t.Helper()
	e.refreshCompletion(true)
	if e.comp == nil {
		t.Fatal("no list")
	}
	for i, it := range e.comp.items {
		if it.Label == label {
			e.comp.sel = i
			e.acceptCompletion()
			return
		}
	}
	t.Fatalf("%q is not in the list: %+v", label, e.comp.items)
}

func TestConfirmAddsInclude(t *testing.T) {
	const before = "int main() {\n    std::vec$0\n}\n"
	e := newTestEditor(before)
	confirm(t, e, "vector")
	want := "#include <vector>\n\nint main() {\n    std::vector\n}\n"
	if got := e.Text(); got != want {
		t.Fatalf("after confirm:\n got %q\nwant %q", got, want)
	}
	// the caret is still just after the word
	if a, b := e.Selection(); a != b || e.Buf.str(a-6, a) != "vector" {
		t.Fatalf("caret at %d, before it %q", a, e.Buf.str(max(a-6, 0), a))
	}
	// one undo takes back the word and the include together
	e.restore(&e.undo, &e.redo)
	if got := e.Text(); got != "int main() {\n    std::vec\n}\n" {
		t.Fatalf("after undo: %q", got)
	}
	e.restore(&e.redo, &e.undo)
	if got := e.Text(); got != want {
		t.Fatalf("after redo: %q", got)
	}
}

func TestConfirmWhenIncluded(t *testing.T) {
	e := newTestEditor("#include <vector>\nint main() {\n    std::vec$0\n}\n")
	confirm(t, e, "vector")
	if got := e.Text(); got != "#include <vector>\nint main() {\n    std::vector\n}\n" {
		t.Fatalf("%q", got)
	}
}

func TestConfirmOtherLanguages(t *testing.T) {
	cases := []struct {
		lang       *LangDef
		src, label string
		want       string
	}{
		{LangPy, "x = 1\ndeq$0\n", "deque", "from collections import deque\n\nx = 1\ndeque\n"},
		{LangPy, "import sys\nx = 1\ncol$0\n", "collections", "import sys\nimport collections\nx = 1\ncollections\n"},
		{LangJava, "public class A {\n    void f() { Sca$0 }\n}\n", "Scanner", "import java.util.Scanner;\n\npublic class A {\n    void f() { Scanner }\n}\n"},
		{LangGo, "package main\n\nfunc main() {\n\tstrc$0\n}\n", "strconv", "package main\n\nimport \"strconv\"\n\nfunc main() {\n\tstrconv\n}\n"},
		{LangRust, "fn main() {\n    let m = Hash$0\n}\n", "HashMap", "use std::collections::HashMap;\n\nfn main() {\n    let m = HashMap\n}\n"},
	}
	for _, c := range cases {
		e := newTestEditor(c.src)
		e.Lang = c.lang
		confirm(t, e, c.label)
		if got := e.Text(); got != c.want {
			t.Errorf("%s %s:\n got %q\nwant %q", c.lang.Name, c.label, got, c.want)
		}
	}
}

func TestNoAutoImport(t *testing.T) {
	e := newTestEditor("int main() {\n    std::vec$0\n}\n")
	e.NoAutoImport = true
	confirm(t, e, "vector")
	if got := e.Text(); got != "int main() {\n    std::vector\n}\n" {
		t.Fatalf("%q", got)
	}
}

func TestMemberNeedsNoImport(t *testing.T) {
	// a member after "." or a non-std "::" is not a library name of its own
	e := newTestEditor("import sys\nx = a.deq$0\n")
	e.Lang = LangPy
	if _, ok := e.importFor("deque", len("import sys\nx = a.")); ok {
		t.Error("a member was imported")
	}
	if _, ok := e.importFor("deque", len("import sys\nx = ")); !ok {
		t.Error("a plain name was not")
	}
}

func TestQuickFixAtCaret(t *testing.T) {
	e := newTestEditor("int main() {\n    std::vector<int> v;\n}\n")
	e.PlaceCaret(len("int main() {\n    std::vec")) // inside the word
	desc, ok := e.AddImportAtCaret()
	if !ok || desc != "#include <vector>" {
		t.Fatalf("got %q %v", desc, ok)
	}
	want := "#include <vector>\n\nint main() {\n    std::vector<int> v;\n}\n"
	if e.Text() != want {
		t.Fatalf("%q", e.Text())
	}
	// the caret stayed in the word, and it is one step of undo
	if a, _ := e.Selection(); e.Buf.str(a-3, a) != "vec" {
		t.Errorf("caret moved: before it %q", e.Buf.str(max(a-3, 0), a))
	}
	if _, ok := e.AddImportAtCaret(); ok {
		t.Error("added twice")
	}
	e.restore(&e.undo, &e.redo)
	if e.Text() != "int main() {\n    std::vector<int> v;\n}\n" {
		t.Errorf("undo: %q", e.Text())
	}
	// a name that needs nothing
	e2 := newTestEditor("int x;\n")
	if _, ok := e2.AddImportAtCaret(); ok {
		t.Error("an import for nothing")
	}
}
