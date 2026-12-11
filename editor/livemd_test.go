package editor

import (
	"testing"

	"radgin/theme"
)

func TestLiveSpans(t *testing.T) {
	e := NewCodeEditor(&theme.Fonts{})
	sp := e.liveSpans("a **b** `c` [d](u) ~~e~~ ![f](g)", 14, false, theme.Fg)
	var got []string
	for _, s := range sp {
		got = append(got, s.Content)
	}
	want := []string{"a ", "b", " ", "c", " ", "d", " e ", "画像: f"}
	if len(got) != len(want) {
		t.Fatalf("%q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%q", got)
		}
	}
	e.LiveMD = true
	if e.liveMD() {
		t.Fatal("live outside Markdown")
	}
	e.Lang = LangMarkdown
	if !e.liveMD() {
		t.Fatal("not live in Markdown")
	}
}
