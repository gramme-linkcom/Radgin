package editor

import (
	"testing"

	"gioui.org/layout"
)

func TestBracketColors(t *testing.T) {
	e := newTestEditor("int f(int a) {\n  return g(a[0], (b));\n}\n)\n")
	e.BracketColors = true
	e.ensureLex(3)
	if !e.bracketsWanted() {
		t.Skip("plain text: nothing to colour") // the default language
	}
	for line, want := range []int{0, 1, 1, 0} {
		if d := e.depthAt(line); d != want {
			t.Errorf("depth at line %d is %d, want %d", line, d, want)
		}
	}
	text := e.Buf.line(1)
	depth := e.depthAt(1)
	spans, _ := e.lexAny(text, lsNormal)
	got := e.colorBrackets(depth, text, spans)
	var kinds []tokKind
	for _, sp := range got {
		if sp.kind >= tkBr0 {
			kinds = append(kinds, sp.kind)
		}
	}
	// g( a[ ] , ( b ) ) at depths 1 2 2 2 2 1
	want := []tokKind{tkBr1, tkBr2, tkBr2, tkBr2, tkBr2, tkBr1}
	if len(kinds) != len(want) {
		t.Fatalf("kinds %v", kinds)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Errorf("bracket %d: kind %d, want %d (all %v)", i, kinds[i], want[i], kinds)
		}
	}
	// the stray ) on the last line is flagged
	last := e.Buf.line(3)
	depth = e.depthAt(3)
	sp, _ := e.lexAny(last, lsNormal)
	if g := e.colorBrackets(depth, last, sp); len(g) != 1 || g[0].kind != tkBrBad {
		t.Errorf("stray bracket: %+v", g)
	}
	// an edit forgets what lies after it
	e.apply(0, 0, []rune("{\n"))
	if d := e.depthAt(3); d != 2 {
		t.Errorf("after adding an open brace the depth at line 3 is %d, want 2", d)
	}
}

func TestIndentGuides(t *testing.T) {
	e := newTestEditor("def f():\n  if x:\n    y = 1\n\n    z = 2\n  return 0\n")
	if u := e.guideUnit(); u != 2 {
		t.Errorf("unit %d, want 2 (the file indents by two)", u)
	}
	if c := e.indentCols(2, e.Buf.line(2)); c != 4 {
		t.Errorf("indent %d", c)
	}
	// the blank line between two lines indented by 4 keeps the guides
	if c := e.indentCols(3, e.Buf.line(3)); c != 4 {
		t.Errorf("blank line indent %d, want 4", c)
	}
	e4 := newTestEditor("a {\n    b {\n        c\n    }\n}\n")
	if u := e4.guideUnit(); u != 4 {
		t.Errorf("unit %d, want 4", u)
	}
}

func TestRefCounts(t *testing.T) {
	e := newTestEditor("package a\n\nfunc Alpha() {}\n\nfunc Beta() {\n\tAlpha()\n\tAlpha()\n}\n")
	e.Lang = LangGo
	syms := e.Symbols()
	if len(syms) != 2 {
		t.Fatalf("symbols %+v", syms)
	}
	c := e.refCounts(layout.Context{}, syms)
	if c["Alpha"] != 3 || c["Beta"] != 1 { // the definition counts once
		t.Errorf("counts %v", c)
	}
	if lensText(c["Alpha"]) != "  2 個の参照" || lensText(c["Beta"]) != "  0 個の参照" {
		t.Errorf("texts %q %q", lensText(c["Alpha"]), lensText(c["Beta"]))
	}
}
