package editor

import (
	"image"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"radgin/theme"
)

// osu! mode: a typed key fades in and calls OnOsuHit; Backspace throws the
// character off the line; both are gone after a moment. Off, nothing is kept.
func TestOsuEffects(t *testing.T) {
	e := NewCodeEditor(theme.LoadFonts("", ""))
	e.SetText("abc\n")
	var r input.Router
	now := time.Now()
	frame := func(d time.Duration) {
		now = now.Add(d)
		var ops op.Ops
		gtx := layout.Context{Ops: &ops, Source: r.Source(), Now: now, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(600, 300))}
		e.Layout(gtx)
		r.Frame(gtx.Ops)
	}
	e.Focus()
	frame(0)
	frame(0)
	e.PlaceCaret(3)
	frame(0)

	// off: nothing
	r.Queue(key.EditEvent{Range: key.Range{Start: 3, End: 3}, Text: "d"})
	frame(0)
	if len(e.osuIns) != 0 || e.Buf.String() != "abcd\n" {
		t.Fatalf("off: effects %d, text %q", len(e.osuIns), e.Buf.String())
	}

	var hits []string
	e.Osu, e.OnOsuHit = true, func(k string) { hits = append(hits, k) }
	r.Queue(key.EditEvent{Range: key.Range{Start: 4, End: 4}, Text: "e"})
	frame(0)
	if len(e.osuIns) != 1 || len(hits) != 1 || hits[0] != "type" {
		t.Fatalf("typed: fades %d, hits %v", len(e.osuIns), hits)
	}
	r.Queue(key.Event{Name: key.NameDeleteBackward, State: key.Press})
	frame(0)
	if len(e.osuDrops) != 1 || e.osuDrops[0].s != "e" || len(hits) != 2 || hits[1] != "delete" {
		t.Fatalf("deleted: drops %+v, hits %v", e.osuDrops, hits)
	}
	x0, y0 := e.osuDrops[0].x, e.osuDrops[0].y
	if x0 <= float32(e.textX) || y0 <= 0 {
		t.Errorf("the falling character starts at (%v, %v), not on the line", x0, y0)
	}
	frame(100 * time.Millisecond)
	frame(time.Second) // all over
	if len(e.osuIns) != 0 || len(e.osuDrops) != 0 {
		t.Errorf("effects left after a second: %d fades, %d drops", len(e.osuIns), len(e.osuDrops))
	}
	// a big cut throws at most osuMaxFx characters
	e.SetText(string(make([]rune, 0)) + "0123456789012345678901234567890123456789012345678901234567890123\n")
	e.edit(0, 60, "", "delete")
	if len(e.osuDrops) > osuMaxFx {
		t.Errorf("%d drops", len(e.osuDrops))
	}
}
