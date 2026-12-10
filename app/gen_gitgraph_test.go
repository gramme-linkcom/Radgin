package main

import (
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gioui.org/layout"

	"radgin/core"
)

func TestShotGitGraph(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		c := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "init.defaultBranch=main"}, args...)...)
		c.Dir = dir
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	commit := func(f, msg string) {
		os.WriteFile(filepath.Join(dir, f), []byte(msg), 0o644)
		git("add", ".")
		git("commit", "-m", msg)
	}
	git("init")
	commit("a.txt", "最初のコミット")
	commit("b.txt", "B を追加")
	git("checkout", "-b", "feature")
	commit("c.txt", "機能を作る")
	commit("c.txt", "機能を直す")
	git("checkout", "main")
	commit("d.txt", "main で修正")
	git("merge", "--no-ff", "feature", "-m", "feature をマージ")
	git("tag", "v1.0")
	rows := gitLog(dir)
	n := 0
	for _, r := range rows {
		if r.hash != "" {
			n++
		}
	}
	if n != 6 {
		t.Fatalf("commits: %d %+v", n, rows)
	}
	u := &UI{f: loadFonts("", ""), cfg: core.Settings{FontSize: 15}}
	gg := &gitGraph{rows: rows, sel: 1}
	shot(t, "gitgraph", image.Pt(380, 330), func(gtx layout.Context) { u.graphView(gtx, gg, 0) })
	os.WriteFile(filepath.Join(dir, "x.txt"), []byte("changed"), 0o644)
	u.gen.root = dir
	u.gitStatus()
	for i := 0; i < 300 && len(u.git.files) == 0; i++ {
		time.Sleep(20 * time.Millisecond)
		u.drain()
	}
	shot(t, "gitpanel", image.Pt(300, 520), func(gtx layout.Context) { u.gitPanel(gtx) })
}

func TestShotGitCommit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	run := func(a ...string) {
		c := exec.Command("git", a...)
		c.Dir = dir
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatal(a, string(out))
		}
	}
	run("init", "-q")
	run("config", "user.email", "t@t")
	run("config", "user.name", "t")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("1\n"), 0o644)
	run("add", "-A")
	run("commit", "-qm", "first")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("2\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "b.txt"), []byte("new\n"), 0o644)
	u := &UI{f: loadFonts("", ""), cfg: core.Settings{FontSize: 15}}
	u.gen.root = dir
	u.git.commit.msg.SetText("second")
	u.gitCommit() // nothing staged: stages everything
	for i := 0; i < 300 && u.git.commit.running; i++ {
		time.Sleep(20 * time.Millisecond)
		u.drain()
	}
	out, _ := exec.Command("git", "-C", dir, "log", "--oneline").Output()
	if !strings.Contains(string(out), "second") {
		t.Fatal(string(out))
	}
}
