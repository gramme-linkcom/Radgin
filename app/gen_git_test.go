package main

import (
	"fmt"
	"testing"
)

func TestDiffMarks(t *testing.T) {
	old := "a\nb\nc\nd\n"
	cases := []struct{ cur, want string }{
		{"a\nb\nc\nd\n", "map[]"},
		{"a\nX\nb\nc\nd\n", "map[1:97]"},
		{"a\nB\nc\nd\n", "map[1:109]"},
		{"a\nc\nd\n", "map[0:100]"},
	}
	for _, c := range cases {
		if got := fmt.Sprint(diffMarks(old, c.cur)); got != c.want {
			t.Errorf("%q: got %s want %s", c.cur, got, c.want)
		}
	}
}

func TestFuzzy(t *testing.T) {
	a, ok1 := fuzzy("gen_search.go", "gs")
	b, ok2 := fuzzy("gen_search.go", "search")
	_, ok3 := fuzzy("main.go", "xyz")
	if !ok1 || !ok2 || ok3 || b <= a {
		t.Errorf("fuzzy: %d %v %d %v %v", a, ok1, b, ok2, ok3)
	}
}
