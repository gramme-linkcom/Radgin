package main

import (
	"image"
	"os"
	"path/filepath"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"radgin/core"
)

func TestHexEditor(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.bin")
	data := make([]byte, 100)
	for i := range data {
		data[i] = byte(i)
	}
	os.WriteFile(p, data, 0o644)
	if !looksBinary(p) {
		t.Fatal("not seen as binary")
	}
	u := &UI{f: loadFonts("", ""), cfg: core.Settings{FontSize: 15}}
	tab, err := u.openHexTab(p)
	if err != nil {
		t.Fatal(err)
	}
	h := tab.hex
	defer h.close()
	var r input.Router
	frame := func() {
		var ops op.Ops
		gtx := layout.Context{Ops: &ops, Source: r.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(900, 300))}
		u.hexView(gtx, tab)
		r.Frame(gtx.Ops)
	}
	frame()
	frame()
	// click the byte at row 1, column 2 (offset 18) in the hex column
	pad, hexX := 12, 12+10*h.charW
	_ = pad
	pt := f32.Pt(float32(hexX+(2*3)*h.charW+h.charW/2), float32(h.lineH+h.lineH/2))
	r.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: pt},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: pt})
	frame()
	if h.cur != 18 {
		t.Fatalf("caret at %d", h.cur)
	}
	r.Queue(key.EditEvent{Text: "ab"}, key.EditEvent{Text: "c"})
	frame()
	if h.at(18) != 0xab || h.cur != 19 || !h.low || h.at(19)>>4 != 0xc {
		t.Fatalf("typed: %x %x cur %d", h.at(18), h.at(19), h.cur)
	}
	r.Queue(key.Event{Name: "Z", Modifiers: key.ModShortcut, State: key.Press})
	frame()
	if h.at(19) != 19 || h.at(18) != 0xab {
		t.Fatalf("undo: %x %x", h.at(18), h.at(19))
	}
	if !tab.dirty() {
		t.Fatal("not dirty")
	}
	if err := h.save(); err != nil {
		t.Fatal(err)
	}
	h.close()
	got, _ := os.ReadFile(p)
	if len(got) != 100 || got[18] != 0xab || got[19] != 19 || got[17] != 17 || tab.dirty() {
		t.Fatalf("saved: %v dirty %v", got[16:21], tab.dirty())
	}
}

func TestShotHex(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.bin")
	b := []byte("\x7fELF\x02\x01\x01\x00\x00\x00\x00\x00\x00\x00\x00\x00Hello, binary world!\x00\x01\x02\x03\xff\xfe")
	for len(b) < 400 {
		b = append(b, byte(len(b)*7))
	}
	os.WriteFile(p, b, 0o644)
	u := &UI{f: loadFonts("", ""), cfg: core.Settings{FontSize: 15}}
	tab, _ := u.openHexTab(p)
	defer tab.hex.close()
	tab.hex.set(5, 0x42)
	tab.hex.moveTo(16, false)
	tab.hex.moveTo(22, true)
	shot(t, "hex", image.Pt(900, 330), func(gtx layout.Context) { u.hexView(gtx, tab) })
}
