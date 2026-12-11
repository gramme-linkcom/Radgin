package main

import (
	"image"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/layout"

	"radgin/core"
	"radgin/jupyter"
)

func dropUI() (*UI, *genTab, *genTab) {
	u := &UI{f: loadFonts("", ""), cfg: core.Settings{FontSize: 15}, S: &State{}}
	u.mode = modeGen
	a := u.newTab("a.go")
	a.ed.SetText("package main\n\nfunc a() {}\n")
	b := u.newTab("b.py")
	b.ed.SetText("def b():\n    return 1\n")
	u.gen.tabs = []*genTab{a, b}
	u.gen.cur = 0
	u.gen.tabStripH = 52
	u.splitEd.areaSz = image.Pt(900, 600)
	return u, a, b
}

// drag b (a was shown) to the point (x, y) of the editor area
func dragTo(u *UI, t *genTab, before *genTab, x, y float32) {
	u.gen.tabDrag = tabDrag{t: t, moved: true, before: before, at: f32.Pt(x, y+float32(u.gen.tabStripH))}
}

func TestTabDropZone(t *testing.T) {
	u, a, b := dropUI()
	for _, c := range []struct {
		x, y float32
		want int
	}{
		{50, 300, zoneLeft}, {850, 300, zoneRight}, {450, 40, zoneTop}, {450, 560, zoneBottom},
		{450, 300, zoneNone}, // the middle
	} {
		dragTo(u, b, a, c.x, c.y)
		if got := u.tabDropZone(); got != c.want {
			t.Errorf("(%v, %v): zone %d, want %d", c.x, c.y, got, c.want)
		}
	}
	u.gen.tabDrag = tabDrag{t: b, moved: true, at: f32.Pt(450, 10)} // over the strip
	if u.tabDropZone() != zoneNone {
		t.Error("a zone over the strip")
	}
	u.gen.tabs = []*genTab{a} // one tab: nothing to split with
	dragTo(u, a, a, 50, 300)
	if u.tabDropZone() != zoneNone {
		t.Error("a zone with one tab")
	}
}

func TestDropTabSplit(t *testing.T) {
	u, a, b := dropUI()
	dragTo(u, b, a, 850, 300)
	u.dropTabSplit(zoneRight)
	if !u.splitEd.on || u.curTab() != b || u.splitEd.other != a || u.splitEd.right || u.S.SplitVert {
		t.Fatalf("right: on=%v cur=%v other=%v right=%v vert=%v", u.splitEd.on, u.curTab().name(), u.splitEd.other.name(), u.splitEd.right, u.S.SplitVert)
	}
	dragTo(u, b, a, 450, 40)
	u.dropTabSplit(zoneTop)
	if !u.S.SplitVert || !u.splitEd.right || u.curTab() != b {
		t.Fatal("top")
	}
}

func TestShotTabDropHint(t *testing.T) {
	u, a, b := dropUI()
	dragTo(u, b, a, 850, 300)
	u.splitEd.hintZone, u.splitEd.hintAt = zoneRight, time.Now().Add(-time.Second)
	shot(t, "tab_drop_hint", image.Pt(900, 600), func(gtx layout.Context) { u.splitArea(gtx) })
}

func TestLogCopyEntry(t *testing.T) {
	u, _, _ := dropUI()
	u.appLog("Jupyter", "a\nb\nc")
	u.appInfo("Python", "d")
	if a, b := u.logs.entry(1); a != 0 || b != 3 {
		t.Fatalf("entry(1) = %d, %d", a, b)
	}
	if a, b := u.logs.entry(3); a != 3 || b != 4 {
		t.Fatalf("entry(3) = %d, %d", a, b)
	}
}

func TestMissingModule(t *testing.T) {
	for in, want := range map[string]string{
		"Traceback ...\nModuleNotFoundError: No module named 'psutil'": "psutil",
		"No module named 'zmq.backend'":                                "pyzmq",
		"OSError: something else":                                      "",
	} {
		if got := missingModule(in); got != want {
			t.Errorf("missingModule(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestShotANSIOutput(t *testing.T) {
	u, _, _ := dropUI()
	o := jupyter.DecodeOutput(map[string]any{"output_type": "stream", "name": "stderr", "text": "\x1b[1m\x1b[31merror\x1b[39m\x1b[0m: Failed to inspect Python interpreter from first executable in the search path at `C:\\Users\\yugo0\\.local\\bin\\python3.10.exe`\n  \x1b[1m\x1b[31mCaused by\x1b[39m\x1b[0m: Querying Python failed with exit status exit code: 1\n\n\x1b[31m[stderr]\x1b[39m\nPython path configuration:\n  \x1b[32mPYTHONHOME\x1b[0m = (not set)\n"})
	shot(t, "ansi_output", image.Pt(900, 200), func(gtx layout.Context) { u.nbOutputView(gtx, o) })
}
