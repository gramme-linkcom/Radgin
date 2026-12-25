package main

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"

	"radgin/core"
	"radgin/theme"
)

// dropTree: two folders (each may be opened) with folders and files
func dropTree(t *testing.T) (a, b string) {
	t.Helper()
	dir := t.TempDir()
	for _, p := range []string{"a/lib/deep/z.go", "a/lib/util.go", "a/src/m.go", "a/b.txt", "a/main.go", "a/zz.md", "b/docs/d.md", "b/k.go"} {
		p = filepath.Join(dir, filepath.FromSlash(p))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, nil, 0o644)
	}
	return filepath.Join(dir, "a"), filepath.Join(dir, "b")
}

type dropScene struct {
	u     *UI
	r     input.Router
	frame func()
}

func newDropScene(root string, extra ...string) *dropScene {
	s := &dropScene{u: &UI{mode: modeGen, f: loadFonts("", ""), cfg: core.Settings{FontSize: 15}, S: &State{}}}
	g := &s.u.gen
	g.root, g.extra = root, extra
	g.expanded, g.children = map[string]bool{root: true, filepath.Join(root, "lib"): true}, map[string][]fnode{}
	for _, x := range extra {
		g.expanded[x] = true
	}
	if g.rowBtns == nil {
		g.rowBtns = map[string]*widget.Clickable{}
	}
	g.treeList.Axis = layout.Vertical
	g.treeShown = 260
	now := time.Now()
	s.frame = func() {
		var ops op.Ops
		now = now.Add(16 * time.Millisecond)
		gtx := layout.Context{Ops: &ops, Source: s.r.Source(), Now: now, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(260, 500))}
		s.u.treePanel(gtx)
		s.r.Frame(gtx.Ops)
	}
	s.frame()
	s.frame()
	return s
}

func (s *dropScene) names() string {
	var out []string
	for _, n := range s.u.gen.shownRows {
		x := strings.Repeat(" ", n.depth) + n.name
		if n.unreal() {
			x = "(" + n.name + ")"
		}
		out = append(out, x)
	}
	return strings.Join(out, "|")
}

// rowY is the window y of the middle of the row of path.
func (s *dropScene) rowY(t *testing.T, path string) int {
	t.Helper()
	for i, n := range s.u.gen.shownRows {
		if n.path == path {
			return s.u.gen.listTop + i*s.u.gen.rowH + s.u.gen.rowH/2
		}
	}
	t.Fatalf("no row %s in %s", path, s.names())
	return 0
}

func (s *dropScene) event(k pointer.Kind, b pointer.Buttons, x, y int) {
	s.r.Queue(pointer.Event{Kind: k, Source: pointer.Mouse, Buttons: b, Position: f32.Pt(float32(x), float32(y))})
	s.frame()
	s.frame()
}

// Dragging inside the tree: a folder is the target, or the opened folder,
// where the file shows faintly among the others.
func TestTreeDragShowsTarget(t *testing.T) {
	a, _ := dropTree(t)
	s := newDropScene(a)
	const plain = "lib| deep| util.go|src|b.txt|main.go|zz.md"
	if s.names() != plain {
		t.Fatalf("rows: %s", s.names())
	}
	mark := &s.u.gen.menu.drop
	from := s.rowY(t, filepath.Join(a, "lib", "util.go"))
	s.event(pointer.Move, 0, 60, from)
	s.event(pointer.Press, pointer.ButtonPrimary, 60, from)
	s.event(pointer.Move, pointer.ButtonPrimary, 80, from) // still in its own folder: goes nowhere
	if mark.dir != "" {
		t.Errorf("over its own folder: %q", mark.dir)
	}
	s.event(pointer.Move, pointer.ButtonPrimary, 80, s.rowY(t, filepath.Join(a, "src")))
	if mark.dir != filepath.Join(a, "src") || s.names() != plain {
		t.Errorf("over src: %q, %s", mark.dir, s.names())
	}
	y := s.rowY(t, filepath.Join(a, "b.txt"))
	s.event(pointer.Move, pointer.ButtonPrimary, 80, y)
	const ghost = "lib| deep| util.go|src|b.txt|main.go|(util.go)|zz.md"
	for i := 0; i < 4; i++ { // it stays while the pointer moves about there
		if mark.dir != a || s.names() != ghost {
			t.Fatalf("over the opened folder: %q, %s", mark.dir, s.names())
		}
		s.event(pointer.Move, pointer.ButtonPrimary, 80+i, y)
	}
	s.event(pointer.Release, 0, 80, y)
	if mark.dir != "" || s.names() != plain {
		t.Errorf("after the release: %q, %s", mark.dir, s.names())
	}
	if c := s.u.confirm; c == nil || !strings.Contains(c.msg, "util.go") {
		t.Errorf("no question: %+v", c)
	}
}

// The faint rows push others down; wherever the pointer is, that must not
// change where the drop goes, or the marks would flicker.
func TestDropTargetHoldsStill(t *testing.T) {
	a, b := dropTree(t)
	out := t.TempDir()
	var many []string
	for i := 0; i < 7; i++ {
		many = append(many, filepath.Join(out, fmt.Sprintf("n%d.txt", i)))
		os.WriteFile(many[i], nil, 0o644)
	}
	folder := filepath.Join(out, "folder")
	os.Mkdir(folder, 0o755)
	for _, extra := range [][]string{nil, {b}} {
		for _, files := range [][]string{many[:1], many, {folder}, {folder, many[0]}} {
			s := newDropScene(a, extra...)
			seen := false
			for y := s.u.gen.listTop + 3; y < 480; y += 8 {
				s.u.markDragOver(files, 50, y)
				want := s.u.gen.menu.drop.dir
				if want == "" {
					t.Fatalf("no target at %d", y)
				}
				s.frame()
				rows := s.names()
				seen = seen || strings.Contains(rows, "(")
				for i := 0; i < 3; i++ {
					s.u.markDragOver(files, 50, y)
					s.frame()
					if got := s.u.gen.menu.drop.dir; got != want || s.names() != rows {
						t.Fatalf("y %d, extra %v, %d files: %s then %s\n%s\n%s", y, extra, len(files), want, got, rows, s.names())
					}
				}
				s.u.markDragOver(nil, 0, 0)
				s.frame()
				if strings.Contains(s.names(), "(") {
					t.Fatal("the faint rows stay after the drag left")
				}
			}
			if !seen {
				t.Error("no faint rows at all")
			}
		}
	}
}

// Dropped from another program onto a faint row: into the opened folder.
func TestDropOnFaintRow(t *testing.T) {
	a, _ := dropTree(t)
	s := newDropScene(a)
	f := filepath.Join(t.TempDir(), "c.txt")
	os.WriteFile(f, nil, 0o644)
	y := s.rowY(t, filepath.Join(a, "main.go"))
	s.u.markDragOver([]string{f}, 50, y)
	s.frame()
	if s.names() != "lib| deep| util.go|src|b.txt|(c.txt)|main.go|zz.md" {
		t.Fatalf("rows: %s", s.names())
	}
	s.u.handleDrop([]string{f}, 50, y)
	c := s.u.confirm
	if c == nil {
		t.Fatal("no question")
	}
	if s.u.gen.menu.drop.dir != "" {
		t.Error("the mark stays after the drop")
	}
	c.yes()
	for i := 0; i < 100; i++ {
		if _, err := os.Stat(filepath.Join(a, "c.txt")); err == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("not copied into the opened folder")
}

func TestShotDropMark(t *testing.T) {
	a, _ := dropTree(t)
	files := []string{filepath.Join(a, "lib", "util.go"), filepath.Join(a, "lib", "deep")}
	for i, at := range []string{"lib", "b.txt"} {
		s := newDropScene(a)
		s.u.markDragOver(files, 50, s.rowY(t, filepath.Join(a, at)))
		shot(t, fmt.Sprint("drop_mark", i), image.Pt(390, 420), func(gtx layout.Context) {
			theme.Fill(gtx, image.Rectangle{Max: gtx.Constraints.Max}, theme.Bg2)
			s.u.treePanel(gtx)
		})
	}
}
