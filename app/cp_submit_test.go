package main

import (
	"testing"
	"time"

	"radgin/core"
)

func TestSubmitURL(t *testing.T) {
	if got := submitURL("https://atcoder.jp/contests/abc300/tasks/abc300_a"); got != "https://atcoder.jp/contests/abc300/submit?taskScreenName=abc300_a" {
		t.Fatal(got)
	}
	if got := submitURL("https://example.com/x"); got != "" {
		t.Fatal(got)
	}
}

func TestParseContestTimes(t *testing.T) {
	page := `<script>var startTime = moment("2026-12-12T21:00:00+09:00");
var endTime = moment("2026-12-12T22:40:00+09:00");</script>`
	s, e, err := core.ParseContestTimes(page, "abc488")
	if err != nil || e.Sub(s) != 100*time.Minute {
		t.Fatal(s, e, err)
	}
}
