package main

import "testing"

func TestParseViz(t *testing.T) {
	cases := []struct {
		in   string
		kind vizKind
		tree bool
	}{
		{"4 4\n1 2\n2 3\n3 4\n4 1\n", vizGraph, false},
		{"5\n1 2\n1 3\n3 4\n3 5\n", vizGraph, true},
		{"5\n1 1 3 3\n", vizGraph, true},
		{"3 5\n#..#.\n..#..\n.S.G.\n", vizGrid, false},
		{"3 4\n1 2 3 4\n5 6 7 8\n9 10 11 12\n", vizGrid, false},
		{"3\n0 0\n10 -5\n3.5 2\n", vizPoints, false},
		{"3 2\n0 1\n1 2\n", vizGraph, true},
	}
	for _, c := range cases {
		d, msg := parseViz(c.in, vizAuto)
		if d.kind != c.kind || d.tree != c.tree {
			t.Errorf("%q: kind %d tree %v (%s)", c.in, d.kind, d.tree, msg)
		}
	}
	d, _ := parseViz("3 2\n0 1\n1 2\n", vizAuto)
	if d.base != 0 || d.edges[1].b != 2 {
		t.Errorf("0-indexed: %+v", d)
	}
	d, _ = parseViz("4 3\n1 2 5\n2 3 7\n3 4 1\n", vizAuto)
	if d.edges[0].w != "5" || d.edges[2].a != 2 {
		t.Errorf("weights: %+v", d)
	}
	if _, msg := parseViz("hello world", vizAuto); msg == "" {
		t.Errorf("garbage accepted")
	}
	if d, _ := parseViz("3\n1 2\n2 3\n3 1\n", vizPoints); d.kind != vizPoints {
		t.Errorf("forced points: %+v", d)
	}
}
