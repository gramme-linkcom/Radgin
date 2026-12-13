package editor

import (
	"reflect"
	"testing"
)

const stkSrc = "package main\n\nfunc main() {\n\tfor i := 0; i < 3; i++ {\n\t\tif i > 0 {\n\t\t\tx()\n\t\t}\n\t\t// note\n\t\ty()\n\t}\n}\n"

func TestHeadersOf(t *testing.T) {
	e := newTestEditor(stkSrc)
	e.Lang = LangGo
	for line, want := range map[int][]int{
		0: {}, 2: {}, 3: {2}, 5: {2, 3, 4}, 6: {2, 3}, 8: {2, 3}, 9: {2}, 10: {},
	} {
		got := e.headersOf(line)
		if len(got) == 0 && len(want) == 0 {
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("line %d: %v, want %v", line, got, want)
		}
	}
	// a blank line belongs to the block above it
	e2 := newTestEditor("def f():\n    a = 1\n\n    b = 2\n")
	e2.Lang = LangPy
	if got := e2.headersOf(2); !reflect.DeepEqual(got, []int{0}) {
		t.Errorf("blank line: %v", got)
	}
	// a comment at a lower indent is not a header
	e3 := newTestEditor("def f():\n    a = 1\n# note\n    b = 2\n")
	e3.Lang = LangPy
	if got := e3.headersOf(3); !reflect.DeepEqual(got, []int{0}) {
		t.Errorf("comment: %v", got)
	}
}

func TestPinned(t *testing.T) {
	e := newTestEditor(stkSrc)
	e.Lang = LangGo
	e.lineH = 20
	// row 8 is first in view: the line under one pinned row is the for loop's own
	// closing brace, so only main is still above it
	if got := e.pinned(8); !reflect.DeepEqual(got, []int{2}) {
		t.Errorf("pinned(8) = %v", got)
	}
	// row 5 is inside all three; the "}" under two pinned rows closes the if
	if got := e.pinned(5); !reflect.DeepEqual(got, []int{2, 3}) {
		t.Errorf("pinned(5) = %v", got)
	}
	// at the top nothing is pinned
	if got := e.pinned(0); len(got) != 0 {
		t.Errorf("pinned(0) = %v", got)
	}
	// at most three, the outer ones
	deep := newTestEditor("a {\n b {\n  c {\n   d {\n    e {\n     x\n     y\n     z\n    }\n   }\n  }\n }\n}\n")
	deep.Lang = LangGo
	deep.lineH = 20
	if got := deep.pinned(6); !reflect.DeepEqual(got, []int{0, 1, 2}) {
		t.Errorf("deep: %v", got)
	}
	// a folded block takes no row: the pinned lines follow the rows
	e.Fold(4)
	if got := e.pinned(5); !reflect.DeepEqual(got, []int{2, 3}) {
		t.Errorf("pinned with a fold = %v", got)
	}
}

func TestStickyOff(t *testing.T) {
	e := newTestEditor(stkSrc)
	e.lineH = 20
	e.Lang = LangMarkdown
	if e.stickyOn() {
		t.Error("markdown")
	}
	e.Lang = LangGo
	if !e.stickyOn() {
		t.Error("go")
	}
	e.NoSticky = true
	if e.stickyOn() {
		t.Error("switched off")
	}
}

func TestHeadersAllman(t *testing.T) {
	src := "namespace N\n{\n    class GridBuilder\n    {\n        void Build()\n        {\n            Foo();\n            Bar();\n        }\n    }\n}\n"
	e := newTestEditor(src)
	e.Lang = LangCS
	// inside Build: the namespace, the class and the method, never a lone "{"
	if got := e.headersOf(6); !reflect.DeepEqual(got, []int{0, 2, 4}) {
		t.Errorf("Allman: %v, want [0 2 4]", got)
	}
	// a member line sits under the namespace and the class
	if got := e.headersOf(4); !reflect.DeepEqual(got, []int{0, 2}) {
		t.Errorf("Allman member: %v, want [0 2]", got)
	}
}
