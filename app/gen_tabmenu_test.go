package main

import (
	"image"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"radgin/core"
)

type splitScene struct {
	u       *UI
	a, b, c *genTab
	frame   func()
	click   func(x, y float32, b pointer.Buttons)
}

// three tabs, the tab row above the split area: b on the left (current),
// a on the right
func newSplitScene() splitScene {
	u := &UI{mode: modeGen, f: loadFonts("", ""), cfg: core.Settings{FontSize: 15}, S: &State{}}
	s := splitScene{u: u, a: u.newTab("a.go"), b: u.newTab("b.go"), c: u.newTab("c.go")}
	u.gen.tabs = []*genTab{s.a, s.b, s.c}
	u.selectTab(0)
	u.selectTab(1)
	u.toggleSplit()
	var r input.Router
	now := time.Now()
	s.frame = func() {
		var ops op.Ops
		now = now.Add(16 * time.Millisecond)
		gtx := layout.Context{Ops: &ops, Source: r.Source(), Now: now, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(1000, 600))}
		u.tabStrip(gtx)
		off := op.Offset(image.Pt(0, 35)).Push(gtx.Ops)
		gtx.Constraints = layout.Exact(image.Pt(1000, 565))
		u.splitArea(gtx)
		off.Pop()
		r.Frame(gtx.Ops)
	}
	s.click = func(x, y float32, b pointer.Buttons) {
		r.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: b, Position: f32.Pt(x, y)})
		s.frame()
		r.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(x, y)})
		s.frame()
		s.frame()
	}
	s.frame()
	s.frame()
	return s
}

const headY = 35 + 12 // the name above the right pane

func (s splitScene) check(t *testing.T, what string, on bool, cur *genTab) {
	t.Helper()
	if s.u.splitEd.on != on || s.u.curTab() != cur {
		t.Fatalf("%s: split %v, current %s", what, s.u.splitEd.on, s.u.curTab().name())
	}
}

func TestSplitCloseButton(t *testing.T) {
	s := newSplitScene()
	s.check(t, "start", true, s.b)
	s.click(1000-12, headY, pointer.ButtonPrimary)
	s.check(t, "after the ×", false, s.b)
	if len(s.u.gen.tabs) != 3 {
		t.Fatal("a file was closed with the split")
	}
}

func TestSplitNameMenu(t *testing.T) {
	for _, b := range []pointer.Buttons{pointer.ButtonPrimary, pointer.ButtonSecondary} {
		s := newSplitScene()
		s.click(600, headY, b)
		if s.u.tabMenu.t != s.a {
			t.Fatal("no menu")
		}
		s.check(t, "menu open", true, s.b) // the focus stays
		// a press elsewhere closes the menu only
		s.click(200, 400, pointer.ButtonPrimary)
		if s.u.tabMenu.t != nil {
			t.Fatal("the menu stays open")
		}
		s.check(t, "menu closed", true, s.b)
		s.click(600, headY, b)
		s.click(650, 35+24+4+4+15, pointer.ButtonPrimary) // the first row
		s.check(t, "after the menu", false, s.b)
		if len(s.u.gen.tabs) != 3 || s.u.tabMenu.t != nil {
			t.Fatal("tabs or menu")
		}
	}
	// the pane itself still takes the focus
	s := newSplitScene()
	s.click(700, 400, pointer.ButtonPrimary)
	s.check(t, "press in the pane", true, s.a)
}

func TestTabRowMenu(t *testing.T) {
	s := newSplitScene()
	x := float32(s.c.tabX + 20)
	s.click(x, 15, pointer.ButtonSecondary)
	if s.u.tabMenu.t != s.c {
		t.Fatal("no menu")
	}
	s.check(t, "right click", true, s.b) // it does not choose the tab
	s.click(x+20, 15+4+4+15, pointer.ButtonPrimary)
	s.check(t, "分割を閉じる", false, s.b)
	// without a split the menu makes one, with that tab beside the current one
	s.click(x, 15, pointer.ButtonSecondary)
	s.click(x+20, 15+4+4+15, pointer.ButtonPrimary)
	s.check(t, "split again", true, s.b)
	if s.u.splitEd.other != s.c {
		t.Fatalf("beside: %s", s.u.splitEd.other.name())
	}
	// closing the file in the other pane closes the pane
	s.u.closeTabNow(s.u.tabIndex(s.c))
	s.frame()
	s.check(t, "file closed", false, s.b)
}

func TestShotTabMenu(t *testing.T) {
	s := newSplitScene()
	s.a.ed.SetText("package main\n\nfunc a() {}\n")
	s.u.tabMenu.t, s.u.tabMenu.at = s.a, image.Pt(60, 36)
	shot(t, "tab_menu", image.Pt(1100, 420), func(gtx layout.Context) { s.u.splitArea(gtx) })
}
