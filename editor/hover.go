package editor

import (
	"image"
	"image/color"
	"io"
	"radgin/i18n"
	"radgin/sense"
	"sort"
	"strings"
	"time"

	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/widget"

	"radgin/cxx"
	"radgin/theme"
)

// ---------------------------------------------------------------- hover info
//
// Resting the mouse on a name shows what it is: a variable's type and the
// members of its struct (and the memory an array takes), a function's
// signatures, or for the standard library its overloads and a short note on
// how to use it. Resting it on a wavy underline shows the problems of that
// line. The box stays while the mouse is on it; its problems can be selected
// and copied (or copied whole with the button), and a click in the box keeps
// it open until a click in the code.

const (
	hoverDelay = 450 * time.Millisecond
	// time to move the mouse from the word onto the box before it closes
	hoverGrace = 350 * time.Millisecond
)

type hoverState struct {
	on       bool // pointer is over the editor
	pt       image.Point
	moved    time.Time
	start    int // start of the word the info is for (-1: none)
	pstart   int // start of the underline the problems are for (-1: none)
	ver      int
	computed bool
	info     *cxx.Hover
	probs    []diagLine // the problems under the pointer
	seq      int        // the language server question being waited for

	box    image.Rectangle // where the box was drawn, in editor coordinates
	inBox  bool            // the pointer is on the box: keep it open
	pinned bool            // clicked in the box: open until a click in the code
	leftAt time.Time       // when the pointer left the word (zero: still on it)
	tag    int             // pointer target of the box

	sel    widget.Selectable // the problems' text
	copy   widget.Clickable
	copied time.Time
}

func (h *hoverState) reset() {
	h.start, h.pstart, h.info, h.probs, h.computed = -1, -1, nil, nil, false
	h.inBox, h.pinned, h.leftAt = false, false, time.Time{}
}

func (h *hoverState) shown() bool { return h.info != nil || len(h.probs) > 0 }

// wordUnder returns the offset of the identifier character under p.
func (e *CodeEditor) wordUnder(p image.Point) (int, bool) {
	l := e.lineAtY(p.Y)
	if l < 0 || l >= e.Buf.lineCount() || p.X < e.textX {
		return 0, false
	}
	line := e.Buf.line(l)
	col := e.colAtX(p.Y, p.X)
	c := 0
	for i, r := range line {
		w := runeCols(r, c)
		if float32(c+w) > col {
			if !isIdent(r) {
				return 0, false
			}
			return e.Buf.lineStart(l) + i, true
		}
		c += w
	}
	return 0, false
}

// problemsUnder returns the marks of the line under p when p is on its wavy
// underline: the one drawn first, then errors before warnings. The offset is
// where the underline starts.
func (e *CodeEditor) problemsUnder(p image.Point) ([]diagLine, int) {
	l := e.lineAtY(p.Y)
	if l < 0 || l >= e.Buf.lineCount() || p.X < e.textX {
		return nil, -1
	}
	var all []diagLine
	shown := -1
	for _, layer := range e.markLayers() {
		best := -1
		for _, ds := range layer {
			for _, d := range ds {
				if d.line != l {
					continue
				}
				all = append(all, d)
				if best < 0 || all[best].sev != "error" && d.sev == "error" {
					best = len(all) - 1
				}
			}
		}
		if shown < 0 {
			shown = best
		}
	}
	if shown < 0 {
		return nil, -1
	}
	// the underline as drawn: from the column to the end of the text
	line := e.Buf.line(l)
	from := min(all[shown].col, len(line))
	to := len([]rune(strings.TrimRight(string(line), " \t")))
	if to <= from {
		from, to = 0, len(line)
	}
	cf, ct, c := 0, 0, 0
	for i, r := range line {
		if i == from {
			cf = c
		}
		if i == to {
			ct = c
		}
		c += runeCols(r, c)
	}
	if to >= len(line) {
		ct = c
	}
	if from >= len(line) {
		cf = c
	}
	col := e.colAtX(p.Y, p.X)
	if col < float32(cf) || col >= float32(max(ct, cf+1)) {
		return nil, -1
	}
	first := all[shown]
	all = append(all[:shown], all[shown+1:]...)
	sort.SliceStable(all, func(i, j int) bool { return all[i].sev == "error" && all[j].sev != "error" })
	out := []diagLine{first}
	for _, d := range all {
		dup := false
		for _, o := range out {
			dup = dup || o.msg == d.msg
		}
		if !dup {
			out = append(out, d)
		}
	}
	return out, e.Buf.lineStart(l) + from
}

// probText is the problems as copied.
func probText(ps []diagLine) string {
	var b strings.Builder
	for i, p := range ps {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(p.msg)
	}
	return b.String()
}

func (e *CodeEditor) layoutHover(gtx layout.Context) {
	h := &e.hov
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &h.tag, Kinds: pointer.Enter | pointer.Leave | pointer.Move | pointer.Press | pointer.Scroll})
		if !ok {
			break
		}
		if pe, ok := ev.(pointer.Event); ok {
			switch pe.Kind {
			case pointer.Enter, pointer.Move:
				h.inBox = true
			case pointer.Leave:
				h.inBox = false
				h.leftAt = gtx.Now
			case pointer.Press:
				h.pinned = true
			}
		}
	}
	if h.copy.Clicked(gtx) && len(h.probs) > 0 {
		gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(probText(h.probs)))})
		h.copied, h.pinned = gtx.Now, true
	}
	if h.shown() && e.Buf.Version != h.ver || e.dragging || e.comp != nil {
		h.reset()
		return
	}
	if h.shown() && (h.inBox || h.pinned || h.sel.Focused()) {
		h.leftAt = time.Time{}
		e.drawHover(gtx)
		return
	}
	// what is under the pointer: a problem's underline, a word (when the
	// code analysis, a language server or the memory estimate can tell of it)
	probs, pstart := []diagLine(nil), -1
	off, ok := 0, false
	if h.on {
		probs, pstart = e.problemsUnder(h.pt)
		if e.analyze() || e.RemoteHover != nil || e.memSpec() != nil {
			off, ok = e.wordUnder(h.pt)
		}
	}
	start := -1
	if ok {
		start = off
		for start > 0 && isIdent(e.Buf.at(start-1)) {
			start--
		}
	}
	if start < 0 && pstart < 0 || start != h.start || pstart != h.pstart {
		// off the word: a shown box stays a moment, so the mouse can reach it
		if h.shown() {
			if h.leftAt.IsZero() {
				h.leftAt = gtx.Now
			}
			if due := h.leftAt.Add(hoverGrace); gtx.Now.Before(due) {
				gtx.Execute(op.InvalidateCmd{At: due})
				e.drawHover(gtx)
				return
			}
		}
		h.reset()
		if start < 0 && pstart < 0 {
			return
		}
		h.start, h.pstart, h.ver = start, pstart, e.Buf.Version
	}
	h.leftAt = time.Time{}
	if !h.computed {
		if due := h.moved.Add(hoverDelay); gtx.Now.Before(due) {
			gtx.Execute(op.InvalidateCmd{At: due})
			return
		}
		h.computed = true
		h.probs = probs
		if len(probs) > 0 {
			h.sel.SetText(probText(probs))
		}
		switch {
		case !ok:
		case e.RemoteHover != nil:
			e.askHover(off, start)
		default:
			h.info = e.localHover(off)
			if e.analyze() {
				if h.info == nil {
					e.cxxProjectHover(off, start)
				}
			} else {
				e.projectHover(off, start)
			}
		}
	}
	if h.shown() {
		e.drawHover(gtx)
	}
}

// localHover is what the editor itself knows of the word at off: the C/C++
// analysis, or for the other languages the memory an array takes.
func (e *CodeEditor) localHover(off int) *cxx.Hover {
	if e.analyze() {
		if hv, ok := cxx.HoverAt(e.Buf.runes(), off); ok {
			return &hv
		}
		return nil
	}
	return e.memHover(off)
}

func (e *CodeEditor) drawHover(gtx layout.Context) {
	h := &e.hov
	hv := h.info
	at := h.start
	if at < 0 {
		at = h.pstart
	}
	pad := gtx.Dp(10)
	maxW := min(gtx.Dp(680), e.viewW-gtx.Dp(16))
	if maxW < gtx.Dp(120) {
		return
	}
	mono := e.FontSize * 0.86
	m := op.Record(gtx.Ops)
	y := pad
	lw := 0
	put := func(d layout.Dimensions, gap int) {
		lw = max(lw, d.Size.X)
		y += d.Size.Y + gap
	}
	lg := gtx
	lg.Constraints = layout.Exact(image.Pt(maxW-2*pad, gtx.Constraints.Max.Y))
	lg.Constraints.Min = image.Point{}
	if len(h.probs) > 0 {
		// the problems: a coloured heading with the copy button, then the
		// messages as selectable text
		col, what := theme.WA, i18n.T("エラー")
		if h.probs[0].sev != "error" {
			col, what = theme.TLE, i18n.T("警告")
		}
		if n := len(h.probs); n > 1 {
			what += i18n.Tf("（ほか %d 件）", n-1)
		}
		head := theme.At(lg, pad, y, func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, e.f.Shaper, e.f.UIBold, e.FontSize*0.72, col, what)
		})
		label := i18n.T("コピー")
		if gtx.Now.Sub(h.copied) < 1500*time.Millisecond {
			label = i18n.T("コピーしました")
			gtx.Execute(op.InvalidateCmd{At: h.copied.Add(1500 * time.Millisecond)})
		}
		bd := theme.Measure(lg, func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, e.f.Shaper, e.f.UI, e.FontSize*0.72, theme.Fg3, label)
		})
		bx := head.Size.X + gtx.Dp(18)
		theme.At(lg, pad+bx, y-gtx.Dp(2), func(gtx layout.Context) layout.Dimensions {
			bs := image.Pt(bd.Size.X+gtx.Dp(12), bd.Size.Y+gtx.Dp(4))
			gtx.Constraints = layout.Exact(bs)
			return h.copy.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				bg := theme.Bg2
				if h.copy.Hovered() {
					bg = theme.RGB(0x3a3a40)
				}
				theme.FillRound(gtx, image.Rectangle{Max: bs}, gtx.Dp(3), bg)
				pointer.CursorPointer.Add(gtx.Ops)
				theme.At(gtx, gtx.Dp(6), gtx.Dp(2), func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, e.f.Shaper, e.f.UI, e.FontSize*0.72, theme.Fg2, label)
				})
				return layout.Dimensions{Size: bs}
			})
		})
		put(layout.Dimensions{Size: image.Pt(bx+bd.Size.X+gtx.Dp(12), head.Size.Y)}, gtx.Dp(4))
		put(theme.At(lg, pad, y, func(gtx layout.Context) layout.Dimensions {
			pointer.CursorText.Add(gtx.Ops)
			return h.sel.Layout(gtx, e.f.Shaper, e.f.Mono, e.FontSize*0.86, theme.Material(gtx, theme.Fg), theme.Material(gtx, theme.RGB(0x3b4a66)))
		}), gtx.Dp(4))
		if hv != nil {
			y += gtx.Dp(4)
			theme.Fill(lg, image.Rect(pad, y, maxW-pad, y+1), theme.Line2)
			y += gtx.Dp(8)
		}
	}
	if hv != nil {
		put(theme.At(lg, pad, y, func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, e.f.Shaper, e.f.UI, e.FontSize*0.72, theme.Fg4, i18n.T(hv.Kind))
		}), gtx.Dp(2))
		put(theme.At(lg, pad, y, func(gtx layout.Context) layout.Dimensions {
			return theme.WrapLabel(gtx, e.f.Shaper, e.f.Mono, e.FontSize*0.93, theme.Fg, hv.Title)
		}), gtx.Dp(6))
		if len(hv.Lines) > 0 {
			for _, l := range hv.Lines {
				put(theme.At(lg, pad+gtx.Dp(8), y, func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, e.f.Shaper, e.f.Mono, mono, theme.Fg2, l)
				}), gtx.Dp(1))
			}
			y += gtx.Dp(5)
		}
		if hv.Doc != "" {
			for _, para := range strings.Split(hv.Doc, "\n") {
				put(theme.At(lg, pad, y, func(gtx layout.Context) layout.Dimensions {
					return theme.WrapLabel(gtx, e.f.Shaper, e.f.UI, e.FontSize*0.84, theme.Fg3, para)
				}), gtx.Dp(3))
			}
		}
	}
	call := m.Stop()
	w := min(lw+2*pad+gtx.Dp(8), maxW)
	hgt := y + pad - gtx.Dp(3)

	// below the hovered line, or above it when there is no room
	row, col := e.visRow(at)
	lineTop := row*e.lineH + e.padTop() - int(e.scrollY)
	bx := e.textX + int(float32(col)*e.charW-e.scrollX) - gtx.Dp(12)
	by := lineTop + e.lineH + gtx.Dp(2)
	if by+hgt > e.viewH && lineTop-hgt-gtx.Dp(2) >= 0 {
		by = lineTop - hgt - gtx.Dp(2)
	}
	bx = max(0, min(bx, e.viewW-w))
	h.box = image.Rect(bx, by, bx+w, by+hgt)

	m = op.Record(gtx.Ops)
	o := op.Offset(image.Pt(bx, by)).Push(gtx.Ops)
	box := image.Rect(0, 0, w, hgt)
	theme.FillRound(gtx, box.Add(image.Pt(0, gtx.Dp(4))), gtx.Dp(6), color.NRGBA{A: 0x60})
	theme.FillRound(gtx, box, gtx.Dp(5), theme.Bg3)
	edge := theme.Line2
	if len(h.probs) > 0 && h.probs[0].sev == "error" {
		edge = theme.Alpha(theme.WA, 0x90)
	}
	theme.StrokeRound(gtx, box, gtx.Dp(5), 1, edge)
	cs := clip.Rect(box).Push(gtx.Ops)
	// the box takes the pointer: hovering keeps it open, clicks do not reach the code
	event.Op(gtx.Ops, &h.tag)
	pointer.CursorDefault.Add(gtx.Ops)
	call.Add(gtx.Ops)
	cs.Pop()
	o.Pop()
	op.Defer(gtx.Ops, m.Stop())
}

// askHover asks the language server about the name at off (its word starts
// at start); the editor's own knowledge fills in: the C/C++ analysis when
// the server has nothing to say, and the memory an array takes.
func (e *CodeEditor) askHover(off, start int) {
	h := &e.hov
	h.seq++
	seq, ver := h.seq, e.Buf.Version
	l := e.Buf.lineOf(off)
	e.RemoteHover(e.Buf.String(), l, off-e.Buf.lineStart(l), func(hv *cxx.Hover) {
		if h.seq != seq || h.start != start || e.Buf.Version != ver {
			return
		}
		if hv == nil {
			hv = e.localHover(off)
		} else if note := e.memNote(off); note != "" {
			c := *hv
			c.Doc = strings.TrimSpace(note + "\n" + c.Doc)
			hv = &c
		}
		h.info = hv
	})
}

// projectHover looks for the word at off in the project's other files when
// the file only imports it (or does not define it): found, its declaration
// there takes the box.
func (e *CodeEditor) projectHover(off, start int) {
	if e.Post == nil || e.FilePath == nil || e.FilePath() == "" {
		return
	}
	r := e.senseResult()
	if r == nil {
		return
	}
	ref, ok := r.Unresolved(e.Buf.runes(), off)
	if !ok {
		return
	}
	h := &e.hov
	h.seq++
	seq, ver, sp, path := h.seq, e.Buf.Version, e.senseSpec(), e.FilePath()
	go func() {
		d, ok := sense.FindInProject(sp, path, ref)
		if !ok {
			return
		}
		e.Post(func() {
			if h.seq != seq || h.start != start || e.Buf.Version != ver {
				return
			}
			h.info = &cxx.Hover{Kind: d.Info.Kind, Title: d.Info.Title, Lines: d.Info.Lines, Doc: d.Info.Doc}
		})
	}()
}
