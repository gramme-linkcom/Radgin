package main

import "testing"

func TestSearchRe(t *testing.T) {
	re, _ := searchRe("a.b", false, false, false)
	if !re.MatchString("xA.By") || re.MatchString("axb") {
		t.Fatal("literal")
	}
	re, _ = searchRe(`(\w+)\(`, true, true, false)
	if got := re.ReplaceAllString("foo(1)", "call_$1("); got != "call_foo(1)" {
		t.Fatal(got)
	}
	if _, err := searchRe("(", true, true, false); err == nil {
		t.Fatal("bad regex accepted")
	}
}

func TestSearchWholeWord(t *testing.T) {
	re, _ := searchRe("foo", true, false, true)
	for s, want := range map[string]bool{"foo(1)": true, "x.foo": true, "foobar": false, "a_foo": false, "foo_": false, "Foo": false} {
		if re.MatchString(s) != want {
			t.Errorf("%q: got %v", s, !want)
		}
	}
	// the dot is not a wildcard, and a regexp keeps working inside \b
	re, _ = searchRe("a.b", true, false, true)
	if re.MatchString("axb") || !re.MatchString("(a.b)") {
		t.Error("quoted search with word")
	}
	re, _ = searchRe("x|y", true, true, true)
	if re.MatchString("xy") || !re.MatchString("(y)") {
		t.Error("regexp alternation with word")
	}
}
