package core

import "testing"

func TestBPSpec(t *testing.T) {
	if !(BPSpec{}).Plain() || (BPSpec{Cond: "i"}).Plain() {
		t.Error("Plain")
	}
	if got := (BPSpec{Cond: `s == "a"`}).MIInsert("a.cpp:3"); got != `-break-insert -f -c "s == \"a\"" a.cpp:3` {
		t.Errorf("MIInsert: %s", got)
	}
	if got := (BPSpec{}).MIInsert("main"); got != "-break-insert -f main" {
		t.Errorf("plain: %s", got)
	}
	for hit, want := range map[string]int{"5": 4, ">=5": 4, "==5": 4, ">5": 5, " 2 ": 1} {
		if n, ok := (BPSpec{Hit: hit}).HitSkip(); !ok || n != want {
			t.Errorf("HitSkip(%q) = %d,%v want %d", hit, n, ok, want)
		}
	}
	for _, hit := range []string{"", "x", "0", "%3"} {
		if _, ok := (BPSpec{Hit: hit}).HitSkip(); ok {
			t.Errorf("HitSkip(%q) should be unusable", hit)
		}
	}
	if (BPSpec{Hit: "1"}).MIAfter("3") != "" || (BPSpec{Hit: "4"}).MIAfter("3") != "-break-after 3 3" {
		t.Error("MIAfter")
	}
}

func TestRenderLog(t *testing.T) {
	ev := func(e string) string { return "<" + e + ">" }
	for in, want := range map[string]string{
		"x = {x}, y = {y + 1}": "x = <x>, y = <y + 1>",
		"{{literal}} {a}":      "{literal} <a>",
		"open {":               "open {",
		"{}":                   "",
		"日本語 {名前}":             "日本語 <名前>",
	} {
		if got := RenderLog(in, ev); got != want {
			t.Errorf("RenderLog(%q) = %q, want %q", in, got, want)
		}
	}
}
