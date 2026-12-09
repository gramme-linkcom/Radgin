package editor

import "testing"

func TestMemberCompletionAccept(t *testing.T) {
	e := newTestEditor("vector<int> v;\nv$0")
	e.typeChar(".")
	e.refreshCompletion(false)
	if e.comp == nil {
		t.Fatal("no list after v.")
	}
	idx := -1
	for i, it := range e.comp.items {
		if it.Label == "push_back" {
			idx = i
		}
	}
	if idx < 0 {
		t.Fatalf("push_back missing: %+v", e.comp.items)
	}
	e.comp.sel = idx
	e.acceptCompletion()
	if got := e.Text(); got != "vector<int> v;\nv.push_back(x)" {
		t.Fatalf("after accept: %q", got)
	}
	if e.SelectedText() != "x" {
		t.Fatalf("argument not selected: %q", e.SelectedText())
	}
}

func TestDeclaredNamesFirst(t *testing.T) {
	e := newTestEditor("map<int, string> memo;\nint main() { me$0")
	e.refreshCompletion(false)
	if e.comp == nil || e.comp.items[0].Label != "memo" || e.comp.items[0].Detail != "map<int, string>" {
		t.Fatalf("items: %+v", e.comp)
	}
}
