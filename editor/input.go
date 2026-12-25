package editor

import (
	"image"
	"io"
	"sort"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/gesture"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/transfer"
	"gioui.org/layout"
)

// ---------------------------------------------------------------- events

func (e *CodeEditor) offsetAt(p image.Point) int {
	r := e.rowAtY(p.Y)
	if r < 0 {
		return 0
	}
	if r >= e.totalRows() {
		return e.Buf.Len()
	}
	return e.offsetAtRow(r, (float32(p.X-e.textX)+e.scrollX)/e.charW)
}

// rowAtY is the row at y (may be out of the text).
func (e *CodeEditor) rowAtY(y int) int {
	f := (float64(y) + e.scrollY - float64(e.padTop())) / float64(e.lineH)
	if f < 0 {
		return -1
	}
	return int(f)
}

// lineAtY is the line drawn at y: -1 above the text, lineCount() below it.
func (e *CodeEditor) lineAtY(y int) int {
	r := e.rowAtY(y)
	if r < 0 {
		return -1
	}
	if r >= e.totalRows() {
		return e.Buf.lineCount()
	}
	return e.lineOfRow(r)
}

// colAtX is the column of x within row r's line (wrapped rows start further in).
func (e *CodeEditor) colAtX(y, x int) float32 {
	col := (float32(x-e.textX) + e.scrollX) / e.charW
	if r := e.rowAtY(y); r >= 0 && e.wrapping() {
		l := e.lineOfRow(r)
		b := e.brks(e.Buf.line(l))
		col += float32(b[min(max(r-e.lineRow(l), 0), len(b)-1)])
	}
	return col
}

func (e *CodeEditor) padTop() int { return e.lineH / 2 }

// PointAt is the middle of the character at (line, col), 0-based, in the
// editor's coordinates as last drawn.
func (e *CodeEditor) PointAt(line, col int) (int, int) {
	r := e.lineRow(line)
	if line >= 0 && line < e.Buf.lineCount() && e.wrapping() {
		b := e.brks(e.Buf.line(line))
		k := sort.SearchInts(b, col+1) - 1
		r, col = r+k, col-b[k]
	}
	return e.textX + int((float32(col)+0.5)*e.charW-e.scrollX), r*e.lineH + e.padTop() - int(e.scrollY) + e.lineH/2
}

func (e *CodeEditor) update(gtx layout.Context) {
	if e.wantFocus {
		e.wantFocus = false
		gtx.Execute(key.FocusCmd{Tag: e})
	}
	for {
		ev, ok := e.click.Update(gtx.Source)
		if !ok {
			break
		}
		if ev.Kind != gesture.KindPress {
			continue
		}
		gtx.Execute(key.FocusCmd{Tag: e})
		e.closeComp()
		if e.clickSticky(int(ev.Position.Y)) {
			continue
		}
		if ev.Position.X < e.gutterW {
			if l := e.lineAtY(ev.Position.Y); l >= 0 && l < e.Buf.lineCount() {
				// the strip next to the text holds the fold arrow
				if int(ev.Position.X) >= e.gutterW-gtx.Dp(14) && (e.Unfold(l) || e.Fold(l)) {
					continue
				}
				e.toggleBP(l)
			}
			continue
		}
		if e.clickPill(image.Pt(int(ev.Position.X), int(ev.Position.Y))) || e.clickLens(image.Pt(int(ev.Position.X), int(ev.Position.Y))) {
			continue
		}
		off := e.offsetAt(ev.Position)
		switch {
		case ev.NumClicks == 2:
			e.selectWord(off)
		case ev.NumClicks >= 3:
			l := e.Buf.lineOf(off)
			e.anchor = e.Buf.lineStart(l)
			e.caret = min(e.Buf.lineEnd(l)+1, e.Buf.Len())
		case ev.Modifiers.Contain(key.ModShortcut) && e.hasDefinition(): // Ctrl+click, as in VS Code
			e.moveTo(off, false)
			e.snip = nil
			e.goDefinition()
		case ev.Modifiers.Contain(key.ModAlt):
			e.addCaret(off, off)
		default:
			e.moveTo(off, ev.Modifiers.Contain(key.ModShift))
			e.clearExtra()
			e.snip = nil
		}
		e.wantCol = -1
		e.blinkStart = gtx.Now
	}
	for {
		ev, ok := e.drag.Update(gtx.Metric, gtx.Source, gesture.Both)
		if !ok {
			break
		}
		switch ev.Kind {
		case pointer.Press:
			e.dragging = int(ev.Position.X) >= e.gutterW && ev.Buttons.Contain(pointer.ButtonPrimary)
		case pointer.Drag:
			if e.dragging {
				e.moveTo(e.offsetAt(image.Pt(int(ev.Position.X), int(ev.Position.Y))), true)
			}
		case pointer.Release, pointer.Cancel:
			e.dragging = false
		}
	}
	total := float64(e.totalRows()*e.lineH + e.padTop())
	maxScroll := max(0, total-float64(e.viewH)+float64(e.lineH)*4)
	if e.Fit {
		maxScroll, e.scrollY = 0, 0
	}
	d := e.scroll.Update(gtx.Metric, gtx.Source, gtx.Now, gesture.Vertical,
		pointer.ScrollRange{}, e.scrollRange(maxScroll))
	if d != 0 && e.scroll.Mods().Contain(key.ModShortcut) && e.OnZoom != nil {
		if d < 0 {
			e.OnZoom(1)
		} else {
			e.OnZoom(-1)
		}
	} else if d != 0 {
		e.scrollY = min(max(e.scrollY+float64(d), 0), maxScroll)
		e.closeComp()
		e.hov.reset()
	}

	sc := key.ModShortcut | key.ModShift
	filters := []event.Filter{
		key.FocusFilter{Target: e},
		transfer.TargetFilter{Target: e, Type: "application/text"},
		key.Filter{Focus: e, Name: key.NameReturn, Optional: key.ModShift | key.ModShortcut | key.ModAlt},
		key.Filter{Focus: e, Name: key.NameEnter, Optional: key.ModShift | key.ModShortcut | key.ModAlt},
		key.Filter{Focus: e, Name: key.NameTab, Optional: key.ModShift},
		key.Filter{Focus: e, Name: key.NameEscape},
		key.Filter{Focus: e, Name: key.NameDeleteBackward, Optional: sc},
		key.Filter{Focus: e, Name: key.NameDeleteForward, Optional: sc},
		key.Filter{Focus: e, Name: key.NameHome, Optional: sc},
		key.Filter{Focus: e, Name: key.NameEnd, Optional: sc},
		key.Filter{Focus: e, Name: key.NamePageUp, Optional: key.ModShift},
		key.Filter{Focus: e, Name: key.NamePageDown, Optional: key.ModShift},
		key.Filter{Focus: e, Name: key.NameLeftArrow, Optional: sc},
		key.Filter{Focus: e, Name: key.NameRightArrow, Optional: sc},
		key.Filter{Focus: e, Name: key.NameLeftArrow, Required: key.ModShift | key.ModAlt},
		key.Filter{Focus: e, Name: key.NameRightArrow, Required: key.ModShift | key.ModAlt},
		key.Filter{Focus: e, Name: key.NameUpArrow, Optional: sc | key.ModAlt},
		key.Filter{Focus: e, Name: key.NameDownArrow, Optional: sc | key.ModAlt},
		key.Filter{Focus: e, Name: "L", Required: key.ModShortcut | key.ModShift},
		key.Filter{Focus: e, Name: key.NameSpace, Required: key.ModShortcut},
		key.Filter{Focus: e, Name: key.NameF12},
		key.Filter{Focus: e, Name: "[", Required: key.ModShortcut | key.ModShift},
		key.Filter{Focus: e, Name: "]", Required: key.ModShortcut | key.ModShift},
	}
	for _, n := range []key.Name{"A", "C", "V", "X", "Y", "D", "/"} {
		filters = append(filters, key.Filter{Focus: e, Name: n, Required: key.ModShortcut})
	}
	filters = append(filters, key.Filter{Focus: e, Name: "Z", Required: key.ModShortcut, Optional: key.ModShift},
		pointer.Filter{Target: e, Kinds: pointer.Move | pointer.Enter | pointer.Leave | pointer.Press})

	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			break
		}
		switch ev := ev.(type) {
		case key.FocusEvent:
			e.focused = ev.Focus
			e.composition = key.Range{Start: -1, End: -1}
			e.imeSnip = key.Snippet{}
			// the router forgets the selection when another widget takes
			// the focus (a PDF, say): tell it again, or typed text goes
			// where it thinks the caret is — the start of the file
			e.imeSel, e.imeCaret = key.Range{Start: -1, End: -1}, key.Caret{}
			if !ev.Focus {
				e.closeComp()
				e.dragging = false
			}
		case key.Event:
			// while the IME is composing, its keys (Ctrl+Del, arrows,
			// Backspace...) belong to it, not to the text
			if ev.State == key.Press && e.composition.Start < 0 {
				e.command(gtx, ev)
			}
		case pointer.Event:
			switch ev.Kind {
			case pointer.Move, pointer.Enter:
				e.hov.on = true
				e.hov.pt = image.Pt(int(ev.Position.X), int(ev.Position.Y))
				e.hov.moved = gtx.Now
			case pointer.Leave:
				// no reset: the pointer may have moved onto the hover box,
				// which layoutHover keeps open (or closes after a moment)
				e.hov.on = false
			case pointer.Press:
				e.hov.reset()
				e.hov.moved = gtx.Now
				if ev.Buttons == pointer.ButtonSecondary {
					e.openMenu(gtx, ev.Position)
				}
			}
		case key.EditEvent:
			e.hov.reset()
			e.onEdit(ev)
		case key.SnippetEvent:
			e.sendSnippet(gtx, ev.Start, ev.End)
		case key.SelectionEvent:
			e.anchor, e.caret = e.Buf.clamp(ev.Start), e.Buf.clamp(ev.End)
			if f := e.primaryField(); f != nil && (e.caret < f.start || e.caret > f.end) {
				e.snip = nil // the caret was moved out of the field (the IME, say)
			}
		case key.CompositionEvent:
			e.composition = key.Range(ev)
		case transfer.DataEvent:
			r := ev.Open()
			b, err := io.ReadAll(r)
			r.Close()
			if err == nil {
				s := strings.ReplaceAll(string(b), "\r\n", "\n")
				a, bb := e.Selection()
				e.closeComp()
				e.edit(a, bb, s, "other")
			}
		}
	}
}

// MuteText drops the typed text of the next d: a key that was taken as a
// shortcut (the Z of Ctrl+K Z) still arrives as a letter from the system.
func (e *CodeEditor) MuteText(d time.Duration) { e.muteUntil = time.Now().Add(d) }

func (e *CodeEditor) onEdit(ev key.EditEvent) {
	if time.Now().Before(e.muteUntil) {
		return
	}
	if len(e.extra) > 0 && !e.inMulti && e.composition.Start < 0 {
		e.multiType(ev.Text)
		return
	}
	start, end := e.Buf.clamp(ev.Range.Start), e.Buf.clamp(ev.Range.End)
	a, b := e.Selection()
	if start == a && end == b && e.composition.Start < 0 {
		e.typeChar(ev.Text)
	} else {
		e.edit(start, end, ev.Text, "type")
	}
	rs := []rune(ev.Text)
	switch {
	case e.composition.Start >= 0 || len(rs) == 0:
		e.closeComp()
	case isIdent(rs[len(rs)-1]):
		e.refreshCompletion(false)
	case rs[len(rs)-1] == '.' || rs[len(rs)-1] == '>' && e.at(e.caret-2) == '-' || rs[len(rs)-1] == ':' && e.at(e.caret-2) == ':':
		e.refreshCompletion(false) // member access
	case rs[len(rs)-1] == '@' && e.Language().Name == "Java":
		e.refreshCompletion(false) // annotations
	default:
		e.closeComp()
	}
}

func (e *CodeEditor) copySel(gtx layout.Context, cut bool) {
	a, b := e.Selection()
	whole := a == b
	if whole { // no selection: whole line
		l := e.Buf.lineOf(e.caret)
		a, b = e.Buf.lineStart(l), min(e.Buf.lineEnd(l)+1, e.Buf.Len())
	}
	s := e.Buf.str(a, b)
	if whole && !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(s))})
	if cut {
		e.edit(a, b, "", "other")
	}
}

func (e *CodeEditor) command(gtx layout.Context, k key.Event) {
	if e.OnKey != nil && e.OnKey(gtx, k) {
		return
	}
	if len(e.extra) > 0 && !e.inMulti && e.comp == nil {
		if e.multiKey(gtx, k) {
			return
		}
		e.clearExtra()
	}
	if k.Modifiers.Contain(key.ModShortcut) && k.Modifiers.Contain(key.ModAlt) && (k.Name == key.NameUpArrow || k.Name == key.NameDownArrow) {
		if k.Name == key.NameUpArrow {
			e.addCaretLine(-1)
		} else {
			e.addCaretLine(1)
		}
		return
	}
	if k.Modifiers.Contain(key.ModAlt) && k.Modifiers.Contain(key.ModShift) && !k.Modifiers.Contain(key.ModShortcut) {
		switch k.Name {
		case key.NameRightArrow:
			e.ExpandSelection()
			return
		case key.NameLeftArrow:
			e.ShrinkSelection()
			return
		}
	}
	if k.Name == "L" {
		e.selectAllMatches()
		return
	}
	shift := k.Modifiers.Contain(key.ModShift)
	ctrl := k.Modifiers.Contain(key.ModShortcut)
	e.blinkStart = gtx.Now
	e.hov.reset()
	e.hov.moved = gtx.Now
	if e.comp != nil {
		n := len(e.comp.items)
		switch k.Name {
		case key.NameUpArrow:
			e.comp.sel = (e.comp.sel - 1 + n) % n
			return
		case key.NameDownArrow:
			e.comp.sel = (e.comp.sel + 1) % n
			return
		case key.NameReturn, key.NameEnter, key.NameTab:
			e.acceptCompletion()
			return
		case key.NameEscape:
			e.closeComp()
			return
		}
		e.closeComp()
	}
	vert := e.wantCol
	e.wantCol = -1
	switch k.Name {
	case key.NameF12:
		e.goDefinition()
	case key.NameReturn, key.NameEnter:
		// a new line ends a snippet: mirrored into its other fields it would
		// put a line break in each of them
		e.snip = nil
		e.newline()
	case key.NameTab:
		switch {
		case e.snip != nil:
			e.snipNext(shift)
		case shift:
			e.indentLines(true)
		case e.hasSel() && e.Buf.lineOf(e.anchor) != e.Buf.lineOf(e.caret):
			e.indentLines(false)
		default:
			l := e.Buf.lineOf(e.caret)
			col := colOf(e.Buf.line(l), e.caret-e.Buf.lineStart(l))
			e.insertTyped(strings.Repeat(" ", tabWidth-col%tabWidth))
		}
	case key.NameEscape:
		if e.sig != nil && !e.sigHidden {
			e.sigHidden = true
			return
		}
		if e.snip == nil && e.OnEscape != nil {
			e.OnEscape()
		}
		e.snip = nil
		e.anchor = e.caret
	case key.NameDeleteBackward:
		e.backspace(ctrl)
		if e.comp == nil && isIdent(e.at(e.caret-1)) && !ctrl {
			// keep completion fresh only if it was open; nothing to do
		}
	case key.NameDeleteForward:
		if e.hasSel() {
			a, b := e.Selection()
			e.edit(a, b, "", "delete")
		} else if ctrl {
			e.edit(e.caret, e.wordRight(e.caret), "", "delete")
		} else if e.caret < e.Buf.Len() {
			e.edit(e.caret, e.caret+1, "", "delete")
		}
	case key.NameLeftArrow:
		switch {
		case ctrl:
			e.moveTo(e.wordLeft(e.caret), shift)
		case e.hasSel() && !shift:
			a, _ := e.Selection()
			e.moveTo(a, false)
		default:
			e.moveTo(e.caret-1, shift)
		}
	case key.NameRightArrow:
		switch {
		case ctrl:
			e.moveTo(e.wordRight(e.caret), shift)
		case e.hasSel() && !shift:
			_, b := e.Selection()
			e.moveTo(b, false)
		default:
			e.moveTo(e.caret+1, shift)
		}
	case key.NameUpArrow, key.NameDownArrow, key.NamePageUp, key.NamePageDown:
		if ctrl && (k.Name == key.NameUpArrow || k.Name == key.NameDownArrow) {
			dy := float32(e.lineH)
			if k.Name == key.NameUpArrow {
				dy = -dy
			}
			e.scrollY = max(0, e.scrollY+float64(dy))
			return
		}
		// by rows, so a wrapped line is walked row by row
		row, col := e.visRow(e.caret)
		if vert >= 0 {
			col = vert
		}
		step := 1
		if k.Name == key.NamePageUp || k.Name == key.NamePageDown {
			step = max(1, e.viewH/e.lineH-2)
		}
		if k.Name == key.NameUpArrow || k.Name == key.NamePageUp {
			step = -step
		}
		nr := min(max(row+step, 0), e.totalRows()-1)
		if nr == row {
			if step < 0 {
				e.moveTo(0, shift)
			} else {
				e.moveTo(e.Buf.Len(), shift)
			}
		} else {
			e.moveTo(e.offsetAtRow(nr, float32(col)), shift)
		}
		e.wantCol = col
	case key.NameHome:
		if ctrl {
			e.moveTo(0, shift)
			break
		}
		l := e.Buf.lineOf(e.caret)
		ls := e.Buf.lineStart(l)
		first := ls + len(leadingWS(e.Buf.line(l)))
		if e.caret == first {
			e.moveTo(ls, shift)
		} else {
			e.moveTo(first, shift)
		}
	case key.NameEnd:
		if ctrl {
			e.moveTo(e.Buf.Len(), shift)
			break
		}
		e.moveTo(e.Buf.lineEnd(e.Buf.lineOf(e.caret)), shift)
	case key.NameSpace:
		e.refreshCompletion(true)
	case "A":
		e.anchor, e.caret = 0, e.Buf.Len()
	case "C":
		e.copySel(gtx, false)
	case "X":
		e.copySel(gtx, true)
	case "V":
		gtx.Execute(clipboard.ReadCmd{Tag: e})
	case "Z":
		if shift {
			e.restore(&e.redo, &e.undo)
		} else {
			e.restore(&e.undo, &e.redo)
		}
	case "Y":
		e.restore(&e.redo, &e.undo)
	case "D":
		if !e.selectNextMatch() {
			e.duplicateLine()
		}
	case "/":
		e.toggleComment()
	case "[":
		if shift {
			e.FoldAtCaret()
		}
	case "]":
		if shift {
			e.UnfoldAtCaret()
		}
	}
}

// ---------------------------------------------------------------- IME

func (e *CodeEditor) sendSnippet(gtx layout.Context, start, end int) {
	start, end = e.Buf.clamp(start), e.Buf.clamp(end)
	if start > end {
		start, end = end, start
	}
	sn := key.Snippet{Range: key.Range{Start: start, End: end}, Text: e.Buf.str(start, end)}
	if sn != e.imeSnip {
		e.imeSnip = sn
		gtx.Execute(key.SnippetCmd{Tag: e, Snippet: sn})
	}
}

func (e *CodeEditor) updateIME(gtx layout.Context, caretPos f32.Point) {
	if !e.focused {
		return
	}
	if e.imeSnip.Range != (key.Range{}) || e.imeSnip.Text != "" {
		e.sendSnippet(gtx, e.imeSnip.Start, e.imeSnip.End)
	}
	sel := key.Range{Start: e.caret, End: e.anchor}
	c := key.Caret{Pos: caretPos, Ascent: float32(e.textH) * 0.8, Descent: float32(e.textH) * 0.2}
	if sel != e.imeSel || c != e.imeCaret {
		e.imeSel, e.imeCaret = sel, c
		gtx.Execute(key.SelectionCmd{Tag: e, Range: sel, Caret: c})
	}
}
