package editor

import (
	"strings"
	"testing"

	"radgin/core"
)

// main in a .java file is Java's, in a .py file Python's, in C++ C++'s; the
// C++ "rep" is not offered in Java.
func TestSnippetsByLanguage(t *testing.T) {
	all := func() []core.Snippet { return core.WithLibrary(core.Settings{}.Snippets) }
	cases := []struct {
		lang *LangDef
		want string // a piece of main's body
	}{
		{LangJava, "public static void main"},
		{LangPy, "if __name__"},
		{LangCpp, "bits/stdc++.h"},
		{LangGo, "package main"},
		{LangRust, "fn main()"},
		{LangC, "stdio.h"},
	}
	for _, c := range cases {
		e := newTestEditor("ma")
		e.Lang = c.lang
		e.Snippets = all
		e.moveTo(2, false)
		var mains []CompItem
		for _, it := range e.wordItems("ma") {
			if it.Kind == CompSnippet && it.Label == "main" {
				mains = append(mains, it)
			}
		}
		if len(mains) != 1 || !strings.Contains(mains[0].Body, c.want) {
			t.Errorf("%s: main snippets %+v", c.lang.Name, mains)
		}
	}
	e := newTestEditor("all")
	e.Lang = LangJava
	e.Snippets = func() []core.Snippet {
		return core.WithLibrary([]core.Snippet{{"all", "", "${v}.begin(), ${v}.end()", "cpp"}})
	}
	for _, it := range e.wordItems("al") {
		if it.Kind == CompSnippet {
			t.Errorf("a C++ snippet in Java: %+v", it)
		}
	}
}
