package core

import (
	"os"
	"testing"
)

func TestTeX(t *testing.T) {
	cases := map[string]string{
		`1 \leq N \leq 2 \times 10^5`: "1 ≤ N ≤ 2 × 10^5",
		`A_{i, j}`:                    "A_i,j",
		`\frac{N(N+1)}{2}`:            "(N(N+1))/2",
		`\lbrace 1,\dots,N \rbrace`:   "{1,…,N}",
		`\mathrm{mod}\ 998244353`:     "mod 998244353",
		`\sqrt{x}`:                    "√x",
		`a \not= b`:                   "a ≠ b",
	}
	for in, want := range cases {
		if got := PlainText(TeX(in)); got != want {
			t.Errorf("TeX(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseStatement(t *testing.T) {
	page := `<div id="task-statement"><span class="lang"><span class="lang-ja">
<p>配点 : <var>100</var> 点</p>
<div class="part"><section><h3>問題文</h3><p>長さ <var>N</var> の<br />
列 <code>A</code> があります。</p>
<ul><li><var>1 \leq N</var><ul><li>内側</li></ul></li></ul></section></div>
<div class="part"><section><h3>出力例 2</h3><pre></pre></section></div>
</span><span class="lang-en"><p>English</p></span></span></div>`
	bl := ParseStatement(page)
	want := []string{"配点 : 100 点", "問題文", "長さ N の\n列 A があります。", "1 ≤ N", "内側", "出力例 2", ""}
	if len(bl) != len(want) {
		t.Fatalf("got %d blocks: %+v", len(bl), bl)
	}
	for i, w := range want {
		if got := PlainText(bl[i].Spans); got != w {
			t.Errorf("block %d = %q, want %q", i, got, w)
		}
	}
	if bl[3].Kind != BlItem || bl[3].Depth != 1 || bl[4].Depth != 2 || bl[6].Kind != BlPre {
		t.Errorf("structure: %+v", bl)
	}
}

func TestContestID(t *testing.T) {
	for in, want := range map[string]string{
		"abc001": "abc001", "ARC170": "arc170", "https://atcoder.jp/contests/abc400/tasks": "abc400",
		"https://atcoder.jp/contests/abc400": "abc400", "abc300a": "", "abc300_a": "",
		"https://atcoder.jp/contests/abc300/tasks/abc300_a": "",
	} {
		got, ok := ContestID(in)
		if got != want || ok != (want != "") {
			t.Errorf("ContestID(%q) = %q, %v", in, got, ok)
		}
	}
}

func TestParseTasks(t *testing.T) {
	page := `<table><tbody><tr><td><a href="/contests/abc001/tasks/abc001_1">A</a></td>
<td><a href="/contests/abc001/tasks/abc001_1">積雪深差</a></td><td>2 sec</td><td>64 MiB</td></tr></tbody></table>`
	ts := ParseTasks(page)
	if len(ts) != 1 || ts[0].Label != "A" || ts[0].Title != "積雪深差" || ts[0].URL != "https://atcoder.jp/contests/abc001/tasks/abc001_1" || ts[0].Memory != "64 MiB" {
		t.Errorf("%+v", ts)
	}
}

func TestNotStarted(t *testing.T) {
	e := &NotStartedError{Contest: "abc488"}
	var err error = e
	if err.Error() == "" {
		t.Fatal("empty message")
	}
}

func TestMigrateDir(t *testing.T) {
	base := t.TempDir()
	old, dst := base+"/cpeditor", base+"/radgin"
	os.MkdirAll(old+"/problems", 0o755)
	os.WriteFile(old+"/settings.json", []byte("{}"), 0o644)
	os.WriteFile(old+"/problems/abc400_a.json", []byte("{}"), 0o644)
	if !migrateDir(old, dst) {
		t.Fatal("migrateDir reported nothing done")
	}
	for _, f := range []string{"/settings.json", "/problems/abc400_a.json"} {
		if _, err := os.Stat(dst + f); err != nil {
			t.Errorf("%s not migrated", f)
		}
	}
	if migrateDir(base+"/none", base+"/fresh") {
		t.Error("no old folder should report false")
	}
}
