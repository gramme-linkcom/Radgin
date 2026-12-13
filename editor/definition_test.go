package editor

import (
	"strings"
	"testing"
)

// F12 and Ctrl+click without a language server: the built-in analysis finds
// the definition and the app's hook shows it.
func TestBuiltInDefinition(t *testing.T) {
	src := "def helper(a):\n    return a\n\nx = helper(1)\n"
	e := newTestEditor(src)
	e.Lang = LangFor("a.py")
	if e.hasDefinition() {
		t.Fatal("no hook: nothing to go to")
	}
	var path string
	var line, col, calls int
	e.OpenDef = func(p string, l, c int) { path, line, col, calls = p, l, c, calls+1 }
	if !e.hasDefinition() {
		t.Fatal("a Python file with the hook goes to definitions")
	}
	e.caret = strings.Index(src, "helper(1)") + 2
	e.anchor = e.caret
	e.goDefinition()
	if calls != 1 || path != "" || line != 0 || col != 4 {
		t.Errorf("went to %q %d:%d (%d calls)", path, line, col, calls)
	}
	// the C++ analysis is the editor's own: no hook call
	e.Lang = LangCpp
	if e.hasDefinition() {
		t.Error("C++ has its own")
	}
	// a language server's Definition wins
	e.Lang = LangFor("a.py")
	asked := false
	e.Definition = func(string, int, int) { asked = true }
	e.goDefinition()
	if !asked || calls != 1 {
		t.Error("the server's Definition is used first")
	}
}
