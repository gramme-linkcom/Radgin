package main

import "testing"

func TestSearchRe(t *testing.T) {
	re, _ := searchRe("a.b", false, false)
	if !re.MatchString("xA.By") || re.MatchString("axb") {
		t.Fatal("literal")
	}
	re, _ = searchRe(`(\w+)\(`, true, true)
	if got := re.ReplaceAllString("foo(1)", "call_$1("); got != "call_foo(1)" {
		t.Fatal(got)
	}
	if _, err := searchRe("(", true, true); err == nil {
		t.Fatal("bad regex accepted")
	}
}
