package main

import (
	"testing"

	"radgin/core"
)

func TestTaskKey(t *testing.T) {
	for in, want := range map[string]string{
		"https://atcoder.jp/contests/abc400/tasks/abc400_c":     "abc400_c",
		"https://atcoder.jp/contests/abc400/tasks/abc400_c/":    "abc400_c",
		"https://atcoder.jp/contests/abc400/tasks/abc400_c?l=j": "abc400_c",
	} {
		if got := taskKey(in); got != want {
			t.Errorf("taskKey(%q) = %q", in, got)
		}
	}
	if problemKey(nil) != untitledKey {
		t.Error("nil problem should use the untitled slot")
	}
	if c := contestOf("https://atcoder.jp/contests/abc400/tasks/abc400_c"); c != "abc400" {
		t.Errorf("contestOf = %q", c)
	}
}

func TestMergeSamples(t *testing.T) {
	samples := []core.TestCase{{Input: "1 2\n", Expected: "3\n"}, {Input: "5 5\n", Expected: "10\n"}}
	saved := []core.TestCase{{Input: "1 2", Expected: "old"}, {Input: "7 3 2 4\n", Expected: "16\n"}}
	got := mergeSamples(samples, saved)
	if len(got) != 3 || got[0].Expected != "3\n" || got[2].Input != "7 3 2 4\n" {
		t.Errorf("%+v", got)
	}
}
