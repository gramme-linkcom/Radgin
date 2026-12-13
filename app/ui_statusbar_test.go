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
	"radgin/editor"
)

// statusClick draws the status bar and clicks its right end (where the
// live-preview button stands).
func statusClick(t *testing.T, u *UI) {
	t.Helper()
	const width = 1400
	r := new(input.Router)
	now := time.Now()
	frame := func() {
		var ops op.Ops
		now = now.Add(16 * time.Millisecond)
		gtx := layout.Context{Ops: &ops, Source: r.Source(), Now: now, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(width, 24))}
		u.statusBar(gtx)
		r.Frame(gtx.Ops)
	}
	frame()
	for _, k := range []pointer.Kind{pointer.Press, pointer.Release} {
		r.Queue(pointer.Event{Kind: k, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(width-30, 12)})
		frame()
		frame()
	}
}

func TestStatusBarLivePreviewButton(t *testing.T) {
	// a Markdown tab: the button turns its preview on and off
	u := memUI()
	md := u.newTab("README.md")
	md.ed.Lang = editor.LangMarkdown
	u.gen.tabs, u.gen.cur = []*genTab{md}, 0
	statusClick(t, u)
	if !u.mdPrev.on {
		t.Fatal("the button did not turn the Markdown preview on")
	}
	statusClick(t, u)
	if u.mdPrev.on {
		t.Fatal("the button did not turn it off")
	}

	// a Go tab has no button
	u = memUI()
	g := u.newTab("a.go")
	g.ed.Lang = editor.LangGo
	u.gen.tabs, u.gen.cur = []*genTab{g}, 0
	statusClick(t, u)
	if u.mdPrev.on || g.typ != nil || u.confirm != nil {
		t.Fatal("a click at the right end did something in a Go tab")
	}

	// a Typst tab: it starts the preview, or asks first when typst is missing
	u = memUI()
	ty := u.newTab("doc.typ")
	ty.ed.Lang = editor.LangTypst
	u.gen.tabs, u.gen.cur = []*genTab{ty}, 0
	statusClick(t, u)
	if core.TypstExe() == "" {
		if u.confirm == nil {
			t.Fatal("without typst, the button should ask to install it")
		}
		return
	}
	if ty.typ == nil || !ty.typ.on {
		t.Fatal("the button did not start the Typst preview")
	}
	statusClick(t, u)
	if ty.typ.on {
		t.Fatal("the button did not stop it")
	}
}

// TestShotLivePreviewButton draws the status bar with the button off and on.
func TestShotLivePreviewButton(t *testing.T) {
	u := memUI()
	ty := u.newTab("doc.typ")
	ty.ed.Lang = editor.LangTypst
	u.gen.tabs, u.gen.cur = []*genTab{ty}, 0
	size := image.Pt(1500, 36)
	shot(t, "statusbar_typst_off", size, func(gtx layout.Context) { u.statusBar(gtx) })
	ty.typ = &typstTab{on: true}
	shot(t, "statusbar_typst_on", size, func(gtx layout.Context) { u.statusBar(gtx) })
}
