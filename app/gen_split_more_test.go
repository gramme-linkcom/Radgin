package main

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gioui.org/layout"

	"radgin/core"
)

func TestSplitCut(t *testing.T) {
	for _, c := range []struct {
		total int
		ratio float32
		want  int
	}{
		{1000, 0, 500}, {1000, 0.3, 300}, {1000, 0.01, 120}, {1000, 0.99, 880}, {200, 0.9, 100},
	} {
		if got := splitCut(c.total, c.ratio, 120); got != c.want {
			t.Errorf("splitCut(%d, %v) = %d, want %d", c.total, c.ratio, got, c.want)
		}
	}
}

func TestShotSplitVert(t *testing.T) {
	u := &UI{f: loadFonts("", ""), cfg: core.Settings{FontSize: 15}, S: &State{}}
	a := u.newTab("a.go")
	a.ed.SetText("package main\n\nfunc a() {}\n")
	b := u.newTab("b.py")
	b.ed.SetText("def b():\n    return 1\n")
	u.gen.tabs = []*genTab{a, b}
	u.mode = modeGen
	u.gen.cur = 1
	u.splitAs(true)
	if !u.splitEd.on || !u.S.SplitVert {
		t.Fatal("not split top and bottom")
	}
	u.S.SplitRatio = 0.35
	shot(t, "split_vert", image.Pt(700, 500), func(gtx layout.Context) { u.splitArea(gtx) })
	u.splitAs(false) // switches direction, stays split
	if !u.splitEd.on || u.S.SplitVert {
		t.Fatal("not split side by side")
	}
	u.splitAs(false) // the same again: off
	if u.splitEd.on {
		t.Fatal("still split")
	}
}

func TestLogPanel(t *testing.T) {
	u := &UI{f: loadFonts("", ""), cfg: core.Settings{FontSize: 15}, S: &State{}}
	u.appLog("Jupyter", "カーネルを起動できません: Python 3.12 (.venv)\nコマンド: python -m ipykernel_launcher\nModuleNotFoundError: No module named 'ipykernel'")
	u.appInfo("Python", "環境を追加しました")
	if len(u.logs.lines) != 4 || !u.logs.lines[0].first || u.logs.lines[1].first || u.logs.lines[3].bad {
		t.Fatalf("lines: %+v", u.logs.lines)
	}
	if !u.logs.unseen {
		t.Fatal("not marked unseen")
	}
	u.showLog()
	if !u.term.open || u.bottomTab != bottomLog || u.logs.unseen {
		t.Fatal("showLog")
	}
	shot(t, "log_panel", image.Pt(800, 160), func(gtx layout.Context) { u.logBody(gtx) })
	for i := 0; i < maxLogLines+10; i++ {
		u.appInfo("x", "y")
	}
	if len(u.logs.lines) != maxLogLines {
		t.Fatalf("kept %d lines", len(u.logs.lines))
	}
}

func TestPyPaths(t *testing.T) {
	u := &UI{S: &State{}}
	u.S.PyPaths = []string{`C:\a\python.exe`, `C:\b\python.exe`}
	u.addPyPath(`c:\B\python.exe`)
	if strings.Join(u.S.PyPaths, "|") != `c:\B\python.exe|C:\a\python.exe` {
		t.Fatalf("paths: %v", u.S.PyPaths)
	}
	cs := kernelKeys(u)
	if !strings.Contains(cs, "py-manual") {
		t.Fatalf("no manual entry in %s", cs)
	}
	missing := filepath.Join(t.TempDir(), "python.exe")
	if _, err := os.Stat(missing); err == nil {
		t.Fatal("temp file exists")
	}
}

func kernelKeys(u *UI) string {
	cs, _ := u.kernelChoices()
	var ks []string
	for _, c := range cs {
		ks = append(ks, c.key)
	}
	return strings.Join(ks, " ")
}
