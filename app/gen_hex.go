package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gioui.org/f32"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"

	"radgin/core"
	"radgin/theme"
)

// ---------------------------------------------------------------- the binary editor
//
// A binary file is shown as rows of 16 bytes: the offset, the bytes in
// hex, and the same bytes as ASCII. The file is mapped, not read, so a file
// of any size costs only the pages on screen; changes are kept beside it
// (offset → byte) until saved. Bytes are overwritten, never inserted or
// removed, so the file keeps its size.

const hexCols = 16

var errBinary = errors.New("binary")

type hexEdit struct {
	off      int64
	old, new byte
	had      bool // old was an unsaved change itself
	prev     byte // and its value
}

type hexView struct {
	path  string
	data  []byte // the mapped file
	size  int64
	mods  map[int64]byte
	undo  []hexEdit
	redo  []hexEdit
	ver   int // counts changes; saved is ver when last saved
	saved int

	cur    int64 // the byte the caret is on
	anchor int64 // the selection's other end (== cur: none)
	low    bool  // the next hex digit goes into the low half of cur
	ascii  bool  // typing goes to the ASCII column
	top    int64 // the first row shown
	rows   int   // rows that fit, when last drawn

	focusNext bool
	click     struct{ dragging bool }
	sbar      widget.Scrollbar
	charW     int
	lineH     int
}

func openHex(path string) (*hexView, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	h := &hexView{path: path, size: fi.Size(), mods: map[int64]byte{}, focusNext: true}
	if h.size > 0 {
		if h.data, err = core.MapFileRO(path); err != nil {
			return nil, err
		}
	}
	return h, nil
}

func (h *hexView) close() {
	if h.data != nil {
		core.UnmapFile(h.data)
		h.data = nil
	}
}

func (h *hexView) dirty() bool { return h.ver != h.saved }

// at is the byte at off as it stands now (with the unsaved changes).
func (h *hexView) at(off int64) byte {
	if b, ok := h.mods[off]; ok {
		return b
	}
	if off < int64(len(h.data)) {
		return h.data[off]
	}
	return 0
}

func (h *hexView) set(off int64, b byte) {
	if off < 0 || off >= h.size || h.at(off) == b {
		return
	}
	prev, had := h.mods[off]
	h.undo = append(h.undo, hexEdit{off: off, old: h.at(off), new: b, had: had, prev: prev})
	h.redo = nil
	h.apply(off, b)
}

func (h *hexView) apply(off int64, b byte) {
	if off < int64(len(h.data)) && h.data[off] == b {
		delete(h.mods, off)
	} else {
		h.mods[off] = b
	}
	h.ver++
}

func (h *hexView) undoOne() {
	if len(h.undo) == 0 {
		return
	}
	e := h.undo[len(h.undo)-1]
	h.undo = h.undo[:len(h.undo)-1]
	h.redo = append(h.redo, e)
	h.apply(e.off, e.old)
	h.moveTo(e.off, false)
}

func (h *hexView) redoOne() {
	if len(h.redo) == 0 {
		return
	}
	e := h.redo[len(h.redo)-1]
	h.redo = h.redo[:len(h.redo)-1]
	h.undo = append(h.undo, e)
	h.apply(e.off, e.new)
	h.moveTo(e.off, false)
}

// save writes the changed bytes into the file in place.
func (h *hexView) save() error {
	if len(h.mods) == 0 {
		h.saved = h.ver
		return nil
	}
	// the mapping holds the file open; let go of it while writing
	h.close()
	f, err := os.OpenFile(h.path, os.O_WRONLY, 0)
	if err == nil {
		for off, b := range h.mods {
			if _, err = f.WriteAt([]byte{b}, off); err != nil {
				break
			}
		}
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}
	if h.size > 0 {
		if d, merr := core.MapFileRO(h.path); merr == nil {
			h.data = d
		} else if err == nil {
			err = merr
		}
	}
	if err != nil {
		return err
	}
	h.mods = map[int64]byte{}
	h.saved = h.ver
	return nil
}

func (h *hexView) moveTo(off int64, extend bool) {
	h.cur = min(max(off, 0), max(h.size-1, 0))
	if !extend {
		h.anchor = h.cur
	}
	h.low = false
	// keep the caret in view
	row := h.cur / hexCols
	if row < h.top {
		h.top = row
	} else if h.rows > 0 && row >= h.top+int64(h.rows) {
		h.top = row - int64(h.rows) + 1
	}
}

func (h *hexView) totalRows() int64 { return max((h.size+hexCols-1)/hexCols, 1) }

func (h *hexView) scrollTo(top int64) {
	h.top = min(max(top, 0), max(h.totalRows()-int64(max(h.rows, 1))+1, 0))
}

func (h *hexView) sel() (int64, int64) { return min(h.cur, h.anchor), max(h.cur, h.anchor) }

// selectedHex is the selection as hex, for copying.
func (h *hexView) selectedHex() string {
	a, b := h.sel()
	b = min(b, a+1<<20) // at most 1 MB
	var s strings.Builder
	for o := a; o <= b && o < h.size; o++ {
		if o > a {
			s.WriteByte(' ')
		}
		fmt.Fprintf(&s, "%02X", h.at(o))
	}
	return s.String()
}

func hexDigit(r rune) (byte, bool) {
	switch {
	case r >= '0' && r <= '9':
		return byte(r - '0'), true
	case r >= 'a' && r <= 'f':
		return byte(r-'a') + 10, true
	case r >= 'A' && r <= 'F':
		return byte(r-'A') + 10, true
	}
	return 0, false
}

// typeText puts typed text in: hex digits in the hex column (two per
// byte), characters as bytes in the ASCII column.
func (h *hexView) typeText(s string) {
	if h.size == 0 {
		return
	}
	for _, r := range s {
		if h.ascii {
			if r < 0x20 || r > 0x7e {
				continue
			}
			h.set(h.cur, byte(r))
			if h.cur < h.size-1 {
				h.moveTo(h.cur+1, false)
			}
			continue
		}
		d, ok := hexDigit(r)
		if !ok {
			continue
		}
		b := h.at(h.cur)
		if !h.low {
			h.set(h.cur, d<<4|b&0x0f)
			h.low = true
			continue
		}
		h.set(h.cur, b&0xf0|d)
		if h.cur < h.size-1 {
			h.moveTo(h.cur+1, false)
		} else {
			h.low = false
		}
	}
}

// ---------------------------------------------------------------- input

func (u *UI) hexKeys(gtx layout.Context, h *hexView) {
	for {
		ev, ok := gtx.Event(
			key.FocusFilter{Target: h},
			key.Filter{Focus: h, Name: key.NameLeftArrow, Optional: key.ModShift},
			key.Filter{Focus: h, Name: key.NameRightArrow, Optional: key.ModShift},
			key.Filter{Focus: h, Name: key.NameUpArrow, Optional: key.ModShift},
			key.Filter{Focus: h, Name: key.NameDownArrow, Optional: key.ModShift},
			key.Filter{Focus: h, Name: key.NamePageUp, Optional: key.ModShift},
			key.Filter{Focus: h, Name: key.NamePageDown, Optional: key.ModShift},
			key.Filter{Focus: h, Name: key.NameHome, Optional: key.ModShift | key.ModShortcut},
			key.Filter{Focus: h, Name: key.NameEnd, Optional: key.ModShift | key.ModShortcut},
			key.Filter{Focus: h, Name: key.NameTab, Optional: key.ModShift},
			key.Filter{Focus: h, Name: "Z", Required: key.ModShortcut, Optional: key.ModShift},
			key.Filter{Focus: h, Name: "Y", Required: key.ModShortcut},
			key.Filter{Focus: h, Name: "C", Required: key.ModShortcut},
			key.Filter{Focus: h, Name: "A", Required: key.ModShortcut},
		)
		if !ok {
			break
		}
		switch e := ev.(type) {
		case key.EditEvent:
			h.typeText(e.Text)
		case key.Event:
			if e.State != key.Press {
				continue
			}
			shift, ctrl := e.Modifiers.Contain(key.ModShift), e.Modifiers.Contain(key.ModShortcut)
			page := int64(max(h.rows-1, 1)) * hexCols
			switch e.Name {
			case key.NameLeftArrow:
				h.moveTo(h.cur-1, shift)
			case key.NameRightArrow:
				h.moveTo(h.cur+1, shift)
			case key.NameUpArrow:
				if h.cur >= hexCols {
					h.moveTo(h.cur-hexCols, shift)
				}
			case key.NameDownArrow:
				if h.cur+hexCols < h.size {
					h.moveTo(h.cur+hexCols, shift)
				}
			case key.NamePageUp:
				h.scrollTo(h.top - page/hexCols)
				h.moveTo(h.cur-page, shift)
			case key.NamePageDown:
				h.scrollTo(h.top + page/hexCols)
				h.moveTo(min(h.cur+page, h.size-1), shift)
			case key.NameHome:
				if ctrl {
					h.moveTo(0, shift)
				} else {
					h.moveTo(h.cur-h.cur%hexCols, shift)
				}
			case key.NameEnd:
				if ctrl {
					h.moveTo(h.size-1, shift)
				} else {
					h.moveTo(h.cur-h.cur%hexCols+hexCols-1, shift)
				}
			case key.NameTab:
				h.ascii, h.low = !h.ascii, false
			case "Z":
				if shift {
					h.redoOne()
				} else {
					h.undoOne()
				}
			case "Y":
				h.redoOne()
			case "A":
				h.anchor, h.cur = 0, max(h.size-1, 0)
			case "C":
				gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(h.selectedHex()))})
				u.status(tr("選択したバイトを 16 進数でコピーしました"), msgNormal)
			}
		}
	}
}

// hexHit is the byte under p and whether it is in the ASCII column.
func (h *hexView) hexHit(p f32.Point, hexX, asciiX int) (int64, bool, bool) {
	row := h.top + int64(int(p.Y)/max(h.lineH, 1))
	x := int(p.X)
	var col int
	ascii := false
	switch {
	case x >= asciiX:
		col, ascii = (x-asciiX)/max(h.charW, 1), true
	case x >= hexX:
		c := (x - hexX) / max(h.charW, 1)
		col = (c - c/(3*8+1)) / 3 // the gap after 8 bytes is one column
	default:
		return 0, false, false
	}
	if col < 0 || col >= hexCols {
		return 0, false, false
	}
	off := row*hexCols + int64(col)
	if off >= h.size {
		off = h.size - 1
	}
	return off, ascii, off >= 0
}

// ---------------------------------------------------------------- drawing

func (u *UI) hexView(gtx layout.Context, t *genTab) layout.Dimensions {
	h := t.hex
	size := gtx.Constraints.Max
	theme.Fill(gtx, image.Rectangle{Max: size}, theme.Bg1)
	fsz := unit.Sp(max(u.cfg.FontSize-1, 9))
	if h.charW == 0 {
		g := gtx
		g.Constraints = layout.Constraints{Max: image.Pt(1<<20, 1<<20)}
		m := op.Record(g.Ops)
		d := theme.Label(g, u.f.Shaper, u.f.Mono, fsz, theme.Fg, "0000000000")
		m.Stop()
		h.charW = max(d.Size.X/10, 1)
		h.lineH = max(d.Size.Y*13/10, 1)
	}
	if h.focusNext {
		gtx.Execute(key.FocusCmd{Tag: h})
		h.focusNext = false
	}
	infoH := h.lineH + gtx.Dp(8)
	bodyH := size.Y - infoH
	h.rows = max(bodyH/h.lineH, 1)
	pad := gtx.Dp(12)
	offW := 10 * h.charW // "00000000  "
	hexX := pad + offW
	hexW := (hexCols*3 + 1) * h.charW
	asciiX := hexX + hexW + 2*h.charW

	u.hexKeys(gtx, h)
	// the mouse: click, drag to select, wheel to scroll
	area := clip.Rect{Max: image.Pt(size.X, bodyH)}.Push(gtx.Ops)
	event.Op(gtx.Ops, h)
	pointer.CursorText.Add(gtx.Ops)
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: h, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Scroll,
			ScrollY: pointer.ScrollRange{Min: -1 << 20, Max: 1 << 20}})
		if !ok {
			break
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch e.Kind {
		case pointer.Scroll:
			h.scrollTo(h.top + int64(e.Scroll.Y/float32(max(h.lineH, 1))*1.0+sign(e.Scroll.Y)*1))
		case pointer.Press:
			gtx.Execute(key.FocusCmd{Tag: h})
			if off, ascii, ok := h.hexHit(e.Position, hexX, asciiX); ok {
				h.ascii = ascii
				h.moveTo(off, e.Modifiers.Contain(key.ModShift))
				h.click.dragging = true
			}
		case pointer.Drag:
			if h.click.dragging {
				if off, _, ok := h.hexHit(e.Position, hexX, asciiX); ok {
					h.moveTo(off, true)
				}
			}
		case pointer.Release:
			h.click.dragging = false
		}
	}
	area.Pop()

	// the rows
	a, b := h.sel()
	focused := gtx.Focused(h)
	var line strings.Builder
	for r := 0; r < h.rows; r++ {
		row := h.top + int64(r)
		start := row * hexCols
		if start >= h.size && !(h.size == 0 && r == 0) {
			break
		}
		y := r * h.lineH
		// marks under the text: selection, changed bytes, the caret
		for c := 0; c < hexCols; c++ {
			off := start + int64(c)
			if off >= h.size {
				break
			}
			hx := hexX + (c*3+c/8)*h.charW
			ax := asciiX + c*h.charW
			_, changed := h.mods[off]
			var bg = theme.Bg1
			switch {
			case off == h.cur:
				bg = theme.RGB(0x3a3b44)
			case a != b && off >= a && off <= b:
				bg = theme.RGB(0x2c3446)
			case changed:
				bg = theme.RGB(0x3a2e18)
			}
			if bg != theme.Bg1 {
				theme.Fill(gtx, image.Rect(hx-h.charW/4, y, hx+2*h.charW+h.charW/4, y+h.lineH), bg)
				theme.Fill(gtx, image.Rect(ax, y, ax+h.charW, y+h.lineH), bg)
			}
			if off == h.cur && focused {
				// the caret under the digit or character being typed
				cx := hx
				if h.low {
					cx += h.charW
				}
				w := h.charW
				if h.ascii {
					cx, w = ax, h.charW
				}
				theme.Fill(gtx, image.Rect(cx, y+h.lineH-gtx.Dp(2), cx+w, y+h.lineH), theme.Amber)
			}
		}
		ty := y + (h.lineH-h.lineH*10/13)/2
		theme.At(gtx, pad, ty, func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.Mono, fsz, theme.Fg3, fmt.Sprintf("%08X", start))
		})
		line.Reset()
		var asc strings.Builder
		for c := 0; c < hexCols; c++ {
			off := start + int64(c)
			if c == 8 {
				line.WriteByte(' ')
			}
			if off >= h.size {
				line.WriteString("   ")
				continue
			}
			v := h.at(off)
			fmt.Fprintf(&line, "%02X ", v)
			if v >= 0x20 && v < 0x7f {
				asc.WriteByte(v)
			} else {
				asc.WriteByte('.')
			}
		}
		hs, as := line.String(), asc.String()
		theme.At(gtx, hexX, ty, func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.Mono, fsz, theme.Fg, hs)
		})
		theme.At(gtx, asciiX, ty, func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.Mono, fsz, theme.Fg2, as)
		})
	}
	// the column line between hex and ASCII
	theme.Fill(gtx, image.Rect(asciiX-h.charW, 0, asciiX-h.charW+1, bodyH), theme.Line)

	// the scrollbar
	if total := h.totalRows(); total > int64(h.rows) {
		start := float32(h.top) / float32(total)
		end := min(start+float32(h.rows)/float32(total), 1)
		h.sbar.Update(gtx, layout.Vertical, start, end)
		if d := h.sbar.ScrollDistance(); d != 0 {
			h.scrollTo(h.top + int64(d*float32(total)))
		}
		w := gtx.Dp(10)
		st := op.Offset(image.Pt(size.X-w, 0)).Push(gtx.Ops)
		tc := clip.Rect{Max: image.Pt(w, bodyH)}.Push(gtx.Ops)
		h.sbar.AddTrack(gtx.Ops)
		tc.Pop()
		top := int(start * float32(bodyH))
		bot := max(int(end*float32(bodyH)), top+gtx.Dp(24))
		thumb := image.Rect(gtx.Dp(2), top, w-gtx.Dp(2), min(bot, bodyH))
		col := theme.RGB(0x4a4b52)
		if h.sbar.IndicatorHovered() || h.sbar.Dragging() {
			col = theme.RGB(0x6a6b72)
		}
		theme.FillRound(gtx, thumb, gtx.Dp(3), col)
		ic := clip.Rect(thumb).Push(gtx.Ops)
		h.sbar.AddIndicator(gtx.Ops)
		h.sbar.AddDrag(gtx.Ops)
		ic.Pop()
		st.Pop()
	}

	// the line about the byte under the caret
	theme.Fill(gtx, image.Rect(0, bodyH, size.X, bodyH+1), theme.Line)
	theme.Fill(gtx, image.Rect(0, bodyH+1, size.X, size.Y), theme.Bg2)
	theme.At(gtx, pad, bodyH+gtx.Dp(4), func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg2, h.info())
	})
	return layout.Dimensions{Size: size}
}

func sign(f float32) float32 {
	switch {
	case f > 0:
		return 1
	case f < 0:
		return -1
	}
	return 0
}

// info describes the caret's byte and the values starting there.
func (h *hexView) info() string {
	if h.size == 0 {
		return tr("空のファイル（0 バイト）")
	}
	var buf [8]byte
	n := 0
	for ; n < 8 && h.cur+int64(n) < h.size; n++ {
		buf[n] = h.at(h.cur + int64(n))
	}
	s := fmt.Sprintf(tr("位置 0x%X (%d) / %d バイト　　u8 %d　i8 %d"), h.cur, h.cur, h.size, buf[0], int8(buf[0]))
	if n >= 2 {
		s += fmt.Sprintf("　u16 %d", binary.LittleEndian.Uint16(buf[:]))
	}
	if n >= 4 {
		s += fmt.Sprintf("　i32 %d", int32(binary.LittleEndian.Uint32(buf[:])))
	}
	if n >= 8 {
		s += fmt.Sprintf("　i64 %d", int64(binary.LittleEndian.Uint64(buf[:])))
	}
	s += tr("（リトルエンディアン）")
	if a, b := h.sel(); a != b {
		s += fmt.Sprintf(tr("　選択 %d バイト"), b-a+1)
	}
	if len(h.mods) > 0 {
		s += fmt.Sprintf(tr("　変更 %d バイト"), len(h.mods))
	}
	mode := tr("16進")
	if h.ascii {
		mode = "ASCII"
	}
	return s + tr("　入力: ") + mode + tr("（Tab で切替）")
}

// openHexTab opens path in the binary editor.
func (u *UI) openHexTab(path string) (*genTab, error) {
	h, err := openHex(path)
	if err != nil {
		return nil, err
	}
	t := u.newTab(path)
	t.hex = h
	u.status(trf("%s をバイナリエディタで開きました（上書きのみ、Ctrl+S で保存）", filepath.Base(path)), msgNormal)
	return t, nil
}

// looksBinary: the start of the file has a NUL byte (text never does).
func looksBinary(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	b := make([]byte, 8000)
	n, _ := f.Read(b)
	for _, c := range b[:n] {
		if c == 0 {
			return true
		}
	}
	return false
}
