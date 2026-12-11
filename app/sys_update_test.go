package main

import "testing"

func TestNewerVersion(t *testing.T) {
	for _, c := range []struct {
		tag, cur string
		want     bool
	}{
		{"v0.3.0", "0.2.0", true},
		{"v0.3.0", "0.3.0", false},
		{"v0.2.9", "0.3.0", false},
		{"v0.10.0", "0.9.1", true},
		{"v1.0", "0.9.9", true},
		{"v0.3.1-beta", "0.3.0", true},
	} {
		if got := newerVersion(c.tag, c.cur); got != c.want {
			t.Errorf("%s vs %s: %v", c.tag, c.cur, got)
		}
	}
}
