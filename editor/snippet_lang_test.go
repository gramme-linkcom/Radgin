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
		return core.WithLibrary([]core.Snippet{{"all", "", "${v}.begin(), ${v}.end()", "cpp", ""}})
	}
	for _, it := range e.wordItems("al") {
		if it.Kind == CompSnippet {
			t.Errorf("a C++ snippet in Java: %+v", it)
		}
	}
}

// In a Java class body "main" is only the method; outside any class it is
// the whole class with the method, and inside a method it is not offered.
func TestSnippetsByScope(t *testing.T) {
	all := func() []core.Snippet { return core.WithLibrary(core.Settings{}.Snippets) }
	cases := []struct {
		name, src string
		want      string // a piece of main's body; "" for no main at all
	}{
		{"file", "ma", "public class Main"},
		{"class", "public class A {\n    ma", "public static void main(String[] args) {\n"},
		{"method", "public class A {\n    void f() {\n        ma", ""},
	}
	for _, c := range cases {
		e := newTestEditor(c.src)
		e.Lang = LangJava
		e.Snippets = all
		e.moveTo(len([]rune(c.src)), false)
		var mains []CompItem
		for _, it := range e.wordItems("ma") {
			if it.Kind == CompSnippet && it.Label == "main" {
				mains = append(mains, it)
			}
		}
		switch {
		case c.want == "" && len(mains) != 0:
			t.Errorf("%s: main offered in a method: %+v", c.name, mains)
		case c.want != "" && (len(mains) != 1 || !strings.Contains(mains[0].Body, c.want)):
			t.Errorf("%s: main snippets %+v", c.name, mains)
		case c.name == "class" && strings.Contains(mains[0].Body, "public class"):
			t.Errorf("class: main brings a class along: %q", mains[0].Body)
		}
	}
}
