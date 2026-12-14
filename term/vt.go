// Package term is the integrated terminal backend: a VT100/xterm screen
// emulator (VT) and a Windows ConPTY wrapper (PTY). It has no UI code.
package term

import (
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/width"
)

// ---------------------------------------------------------------- terminal emulator
//
// vt keeps the screen of a terminal: a grid of cells written by the escape
// sequences a shell sends (the subset of xterm that ConPTY and common
// programs use), plus the lines scrolled off the top.

const (
	AtBold uint8 = 1 << iota
	AtDim
	AtItalic
	AtUnder
	AtInverse
	AtWideCont // the right half of a wide character
)

// colours: 0 is the default, 1..256 a palette index + 1, ColRGB|rgb a true colour
const ColRGB = 1 << 31

type Cell struct {
	R      rune
	FG, BG uint32
	At     uint8
}

const maxScrollback = 5000

type VT struct {
	Mu         sync.Mutex
	Cols, Rows int
	Lines      [][]Cell
	Scrollback [][]Cell // scrollback, oldest first
	CX, CY     int
	wrapNext   bool
	pen        Cell
	top, bot   int // scroll region, inclusive
	saved      struct {
		cx, cy int
		pen    Cell
	}
	altLines   [][]Cell // the main screen while the alternate one is shown
	altSaved   struct{ cx, cy int }
	inAlt      bool
	HideCursor bool
	AppCursor  bool // arrow keys send ESC O x
	Bracketed  bool // bracketed paste
	Title      string
	Version    int // bumped on every change

	// parser
	st     int
	params []int
	cur    int
	hasCur bool
	priv   byte
	inter  byte
	osc    []byte
	u8     []byte

	Reply func([]byte) // answers to queries (cursor position...)
}

const (
	stGround = iota
	stEsc
	stCSI
	stOSC
	stOSCEsc
	stSkipOne // the charset byte after ESC ( and the like
	stStr     // DCS/APC/PM/SOS strings, ignored up to ST
	stStrEsc
)

func NewVT(cols, rows int) *VT {
	t := &VT{}
	t.Resize(cols, rows)
	return t
}

func (t *VT) blank() Cell { return Cell{R: ' ', BG: t.pen.BG} }

func (t *VT) newLine(n int) []Cell {
	l := make([]Cell, n)
	b := t.blank()
	for i := range l {
		l[i] = b
	}
	return l
}

// Resize changes the grid's size, keeping the bottom of the text in view.
func (t *VT) Resize(cols, rows int) {
	cols, rows = max(cols, 2), max(rows, 1)
	if cols == t.Cols && rows == t.Rows {
		return
	}
	fit := func(l []Cell) []Cell {
		if len(l) >= cols {
			l = l[:cols]
			if last := l[cols-1]; last.At&AtWideCont == 0 && RuneWidth(last.R) == 2 {
				l[cols-1] = Cell{R: ' '} // its other half was cut off
			}
			return l
		}
		for len(l) < cols {
			l = append(l, Cell{R: ' '})
		}
		return l
	}
	for i := range t.Lines {
		t.Lines[i] = fit(t.Lines[i])
	}
	// fewer rows: the lines above the cursor go to the scrollback
	for len(t.Lines) > rows {
		if t.CY > 0 {
			if !t.inAlt {
				t.pushSB(t.Lines[0])
			}
			t.Lines = t.Lines[1:]
			t.CY--
		} else {
			t.Lines = t.Lines[:len(t.Lines)-1]
		}
	}
	for len(t.Lines) < rows {
		t.Lines = append(t.Lines, fit(nil))
	}
	for i := range t.altLines {
		t.altLines[i] = fit(t.altLines[i])
	}
	t.Cols, t.Rows = cols, rows
	t.top, t.bot = 0, rows-1
	t.CX, t.CY = min(t.CX, cols-1), min(t.CY, rows-1)
	t.wrapNext = false
	t.Version++
}

func (t *VT) pushSB(l []Cell) {
	t.Scrollback = append(t.Scrollback, l)
	if len(t.Scrollback) > maxScrollback {
		t.Scrollback = append([][]Cell(nil), t.Scrollback[len(t.Scrollback)-maxScrollback*9/10:]...)
	}
}

// Write feeds output from the program.
func (t *VT) Write(p []byte) {
	t.Mu.Lock()
	defer t.Mu.Unlock()
	if len(t.u8) > 0 {
		p = append(t.u8, p...)
		t.u8 = nil
	}
	for len(p) > 0 {
		b := p[0]
		if b < 0x80 || t.st != stGround {
			t.byte(b)
			p = p[1:]
			continue
		}
		if !utf8.FullRune(p) {
			t.u8 = append([]byte(nil), p...)
			break
		}
		r, n := utf8.DecodeRune(p)
		p = p[n:]
		t.put(r)
	}
	t.Version++
}

func (t *VT) byte(b byte) {
	switch t.st {
	case stGround:
		switch {
		case b == 0x1b:
			t.st = stEsc
		case b < 0x20 || b == 0x7f:
			t.control(b)
		default:
			t.put(rune(b))
		}
	case stEsc:
		t.esc(b)
	case stCSI:
		t.csiByte(b)
	case stOSC:
		switch b {
		case 0x07:
			t.endOSC()
		case 0x1b:
			t.st = stOSCEsc
		default:
			if len(t.osc) < 4096 {
				t.osc = append(t.osc, b)
			}
		}
	case stOSCEsc:
		t.endOSC() // ESC \ (or anything) ends it
		if b != '\\' {
			t.st = stEsc
			t.esc(b)
		}
	case stSkipOne:
		t.st = stGround
	case stStr:
		if b == 0x1b {
			t.st = stStrEsc
		} else if b == 0x07 {
			t.st = stGround
		}
	case stStrEsc:
		t.st = stGround
		if b != '\\' {
			t.st = stEsc
			t.esc(b)
		}
	}
}

func (t *VT) control(b byte) {
	switch b {
	case '\r':
		t.CX, t.wrapNext = 0, false
	case '\n', '\v', '\f':
		t.lineFeed()
	case '\b':
		if t.CX > 0 {
			t.CX--
		}
		t.wrapNext = false
	case '\t':
		t.CX = min((t.CX/8+1)*8, t.Cols-1)
	}
}

func (t *VT) esc(b byte) {
	t.st = stGround
	switch b {
	case '[':
		t.st, t.params, t.cur, t.hasCur, t.priv, t.inter = stCSI, t.params[:0], 0, false, 0, 0
	case ']':
		t.st, t.osc = stOSC, t.osc[:0]
	case 'P', '_', '^', 'X':
		t.st = stStr
	case '(', ')', '*', '+', '#', '%':
		t.st = stSkipOne
	case '7':
		t.saveCursor()
	case '8':
		t.restoreCursor()
	case 'D':
		t.lineFeed()
	case 'E':
		t.CX = 0
		t.lineFeed()
	case 'M': // reverse index
		if t.CY == t.top {
			t.scrollDown(1)
		} else if t.CY > 0 {
			t.CY--
		}
	case 'c':
		t.reset()
	}
}

func (t *VT) reset() {
	t.pen = Cell{}
	t.top, t.bot = 0, t.Rows-1
	t.CX, t.CY, t.wrapNext = 0, 0, false
	t.HideCursor, t.AppCursor, t.Bracketed = false, false, false
	for i := range t.Lines {
		t.Lines[i] = t.newLine(t.Cols)
	}
}

func (t *VT) saveCursor() {
	t.saved.cx, t.saved.cy, t.saved.pen = t.CX, t.CY, t.pen
}

func (t *VT) restoreCursor() {
	t.CX, t.CY, t.pen = min(t.saved.cx, t.Cols-1), min(t.saved.cy, t.Rows-1), t.saved.pen
	t.wrapNext = false
}

func (t *VT) endOSC() {
	t.st = stGround
	s := string(t.osc)
	if i := strings.IndexByte(s, ';'); i > 0 && (s[:i] == "0" || s[:i] == "2") {
		t.Title = s[i+1:]
	}
}

func RuneWidth(r rune) int {
	if r < 0x1100 {
		return 1
	}
	if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || r == 0x200b || r == 0x200d {
		return 0
	}
	switch width.LookupRune(r).Kind() {
	case width.EastAsianWide, width.EastAsianFullwidth:
		return 2
	}
	if r >= 0x1f300 && r <= 0x1faff { // emoji
		return 2
	}
	return 1
}

func (t *VT) put(r rune) {
	w := RuneWidth(r)
	if w == 0 {
		return
	}
	if t.wrapNext {
		t.CX, t.wrapNext = 0, false
		t.lineFeed()
	}
	if t.CX+w > t.Cols {
		t.CX = 0
		t.lineFeed()
	}
	l := t.Lines[t.CY]
	t.unsplit(l, t.CX)
	if w == 2 {
		t.unsplit(l, t.CX+1)
	}
	c := t.pen
	c.R = r
	l[t.CX] = c
	if w == 2 {
		c.R, c.At = 0, c.At|AtWideCont
		l[t.CX+1] = c
	}
	t.CX += w
	if t.CX >= t.Cols {
		t.CX, t.wrapNext = t.Cols-1, true
	}
}

// unsplit: cell x is about to be written over. When it is half of a wide
// character, the other half is blanked; a half left behind was drawn over the
// new character beside it (after the screen was resized and the shell drew
// the lines again, text ran into Japanese).
func (t *VT) unsplit(l []Cell, x int) {
	if x < 0 || x >= len(l) {
		return
	}
	if l[x].At&AtWideCont != 0 {
		if x > 0 {
			l[x-1] = t.blank()
		}
		l[x] = t.blank()
	} else if x+1 < len(l) && l[x+1].At&AtWideCont != 0 {
		l[x+1] = t.blank()
	}
}

func (t *VT) lineFeed() {
	t.wrapNext = false
	if t.CY == t.bot {
		t.scrollUp(1)
	} else if t.CY < t.Rows-1 {
		t.CY++
	}
}

func (t *VT) scrollUp(n int) {
	n = min(n, t.bot-t.top+1)
	for i := 0; i < n; i++ {
		if t.top == 0 && !t.inAlt {
			t.pushSB(t.Lines[0])
		}
		copy(t.Lines[t.top:t.bot], t.Lines[t.top+1:t.bot+1])
		t.Lines[t.bot] = t.newLine(t.Cols)
	}
}

func (t *VT) scrollDown(n int) {
	n = min(n, t.bot-t.top+1)
	for i := 0; i < n; i++ {
		copy(t.Lines[t.top+1:t.bot+1], t.Lines[t.top:t.bot])
		t.Lines[t.top] = t.newLine(t.Cols)
	}
}

func (t *VT) csiByte(b byte) {
	switch {
	case b >= '0' && b <= '9':
		t.cur = min(t.cur*10+int(b-'0'), 1<<16)
		t.hasCur = true
	case b == ';' || b == ':':
		t.params = append(t.params, t.paramOr(-1))
		t.cur, t.hasCur = 0, false
	case b == '?' || b == '>' || b == '<' || b == '=':
		t.priv = b
	case b >= 0x20 && b <= 0x2f:
		t.inter = b
	case b >= 0x40 && b <= 0x7e:
		if t.hasCur || len(t.params) > 0 {
			t.params = append(t.params, t.paramOr(-1))
		}
		t.st = stGround
		t.csi(b)
	case b == 0x1b:
		t.st = stEsc
	case b < 0x20:
		t.control(b)
	}
}

func (t *VT) paramOr(d int) int {
	if t.hasCur {
		return t.cur
	}
	return d
}

// p returns parameter i, or d when it is missing or 0 (when zero is set).
func (t *VT) p(i, d int) int {
	if i >= len(t.params) || t.params[i] < 0 {
		return d
	}
	if t.params[i] == 0 && d > 0 {
		return d
	}
	return t.params[i]
}

func (t *VT) csi(f byte) {
	if t.inter != 0 { // cursor style (SP q) and the like
		return
	}
	if t.priv == '?' {
		on := f == 'h'
		if f != 'h' && f != 'l' {
			return
		}
		for i := range t.params {
			switch t.params[i] {
			case 25:
				t.HideCursor = !on
			case 1:
				t.AppCursor = on
			case 2004:
				t.Bracketed = on
			case 47, 1047, 1049:
				t.altScreen(on)
			}
		}
		return
	}
	if t.priv != 0 {
		return
	}
	n := t.p(0, 1)
	t.wrapNext = false
	switch f {
	case 'A':
		t.CY = max(t.CY-n, 0)
	case 'B':
		t.CY = min(t.CY+n, t.Rows-1)
	case 'C':
		t.CX = min(t.CX+n, t.Cols-1)
	case 'D':
		t.CX = max(t.CX-n, 0)
	case 'E':
		t.CX, t.CY = 0, min(t.CY+n, t.Rows-1)
	case 'F':
		t.CX, t.CY = 0, max(t.CY-n, 0)
	case 'G', '`':
		t.CX = min(n-1, t.Cols-1)
	case 'd':
		t.CY = min(n-1, t.Rows-1)
	case 'H', 'f':
		t.CY, t.CX = min(t.p(0, 1)-1, t.Rows-1), min(t.p(1, 1)-1, t.Cols-1)
	case 'J':
		t.erase(t.p(0, 0), true)
	case 'K':
		t.erase(t.p(0, 0), false)
	case 'L', 'M':
		if t.CY < t.top || t.CY > t.bot {
			return
		}
		top := t.top
		t.top = t.CY
		if f == 'L' {
			t.scrollDown(n)
		} else {
			t.scrollUp2(n)
		}
		t.top = top
		t.CX = 0
	case '@':
		l := t.Lines[t.CY]
		n = min(n, t.Cols-t.CX)
		copy(l[t.CX+n:], l[t.CX:t.Cols-n])
		for i := t.CX; i < t.CX+n; i++ {
			l[i] = t.blank()
		}
	case 'P':
		l := t.Lines[t.CY]
		n = min(n, t.Cols-t.CX)
		copy(l[t.CX:], l[t.CX+n:])
		for i := t.Cols - n; i < t.Cols; i++ {
			l[i] = t.blank()
		}
	case 'X':
		l := t.Lines[t.CY]
		for i := t.CX; i < min(t.CX+n, t.Cols); i++ {
			l[i] = t.blank()
		}
	case 'S':
		t.scrollUp2(n)
	case 'T':
		t.scrollDown(n)
	case 'm':
		t.sgr()
	case 'r':
		top, bot := t.p(0, 1)-1, t.p(1, t.Rows)-1
		if top < bot && bot < t.Rows {
			t.top, t.bot = top, bot
			t.CX, t.CY = 0, 0
		}
	case 's':
		t.saveCursor()
	case 'u':
		t.restoreCursor()
	case 'n':
		if t.p(0, 0) == 6 && t.Reply != nil {
			t.Reply([]byte("\x1b[" + strconv.Itoa(t.CY+1) + ";" + strconv.Itoa(t.CX+1) + "R"))
		} else if t.p(0, 0) == 5 && t.Reply != nil {
			t.Reply([]byte("\x1b[0n"))
		}
	case 'c':
		if t.Reply != nil {
			t.Reply([]byte("\x1b[?1;0c"))
		}
	}
}

// scrollUp2 scrolls the region without feeding the scrollback (deleting
// lines is not output scrolling away).
func (t *VT) scrollUp2(n int) {
	n = min(n, t.bot-t.top+1)
	for i := 0; i < n; i++ {
		copy(t.Lines[t.top:t.bot], t.Lines[t.top+1:t.bot+1])
		t.Lines[t.bot] = t.newLine(t.Cols)
	}
}

// erase handles ED (screen) and EL (line): 0 to the end, 1 to the start, 2 all.
func (t *VT) erase(mode int, screen bool) {
	clr := func(y, a, b int) {
		l := t.Lines[y]
		for i := max(a, 0); i < min(b, t.Cols); i++ {
			l[i] = t.blank()
		}
	}
	switch mode {
	case 0:
		clr(t.CY, t.CX, t.Cols)
		if screen {
			for y := t.CY + 1; y < t.Rows; y++ {
				clr(y, 0, t.Cols)
			}
		}
	case 1:
		clr(t.CY, 0, t.CX+1)
		if screen {
			for y := 0; y < t.CY; y++ {
				clr(y, 0, t.Cols)
			}
		}
	case 2, 3:
		if screen {
			for y := 0; y < t.Rows; y++ {
				clr(y, 0, t.Cols)
			}
			if mode == 3 {
				t.Scrollback = nil
			}
		} else {
			clr(t.CY, 0, t.Cols)
		}
	}
}

func (t *VT) altScreen(on bool) {
	if on == t.inAlt {
		return
	}
	if on {
		t.altSaved.cx, t.altSaved.cy = t.CX, t.CY
		t.altLines = t.Lines
		t.Lines = nil
		for i := 0; i < t.Rows; i++ {
			t.Lines = append(t.Lines, t.newLine(t.Cols))
		}
		t.inAlt = true
	} else {
		t.Lines = t.altLines
		for len(t.Lines) < t.Rows {
			t.Lines = append(t.Lines, t.newLine(t.Cols))
		}
		t.Lines = t.Lines[:t.Rows]
		t.altLines = nil
		t.CX, t.CY = min(t.altSaved.cx, t.Cols-1), min(t.altSaved.cy, t.Rows-1)
		t.inAlt = false
	}
	t.top, t.bot = 0, t.Rows-1
}

func (t *VT) sgr() {
	ps := t.params
	if len(ps) == 0 {
		ps = []int{0}
	}
	for i := 0; i < len(ps); i++ {
		v := ps[i]
		if v < 0 {
			v = 0
		}
		switch {
		case v == 0:
			t.pen = Cell{}
		case v == 1:
			t.pen.At |= AtBold
		case v == 2:
			t.pen.At |= AtDim
		case v == 3:
			t.pen.At |= AtItalic
		case v == 4:
			t.pen.At |= AtUnder
		case v == 7:
			t.pen.At |= AtInverse
		case v == 22:
			t.pen.At &^= AtBold | AtDim
		case v == 23:
			t.pen.At &^= AtItalic
		case v == 24:
			t.pen.At &^= AtUnder
		case v == 27:
			t.pen.At &^= AtInverse
		case v >= 30 && v <= 37:
			t.pen.FG = uint32(v-30) + 1
		case v >= 90 && v <= 97:
			t.pen.FG = uint32(v-90+8) + 1
		case v >= 40 && v <= 47:
			t.pen.BG = uint32(v-40) + 1
		case v >= 100 && v <= 107:
			t.pen.BG = uint32(v-100+8) + 1
		case v == 39:
			t.pen.FG = 0
		case v == 49:
			t.pen.BG = 0
		case v == 38 || v == 48:
			var c uint32
			if i+2 < len(ps) && ps[i+1] == 5 {
				c = uint32(max(ps[i+2], 0)&0xff) + 1
				i += 2
			} else if i+1 < len(ps) && ps[i+1] == 2 {
				// 38;2;r;g;b, or 38:2::r:g:b with a colour-space id
				rest := ps[i+2:]
				if len(rest) >= 4 && rest[0] == -1 {
					rest = rest[1:]
					i++
				}
				if len(rest) < 3 {
					return
				}
				c = ColRGB | uint32(max(rest[0], 0)&0xff)<<16 | uint32(max(rest[1], 0)&0xff)<<8 | uint32(max(rest[2], 0)&0xff)
				i += 4
			} else {
				return
			}
			if v == 38 {
				t.pen.FG = c
			} else {
				t.pen.BG = c
			}
		}
	}
}

// LineAt gives row y of the whole text: the scrollback followed by the screen.
func (t *VT) LineAt(y int) []Cell {
	if y < len(t.Scrollback) {
		return t.Scrollback[y]
	}
	y -= len(t.Scrollback)
	if y >= 0 && y < len(t.Lines) {
		return t.Lines[y]
	}
	return nil
}

func (t *VT) TotalLines() int { return len(t.Scrollback) + len(t.Lines) }

// Text returns the characters between two positions of the whole Text
// (row, column; inclusive start, exclusive end), lines joined by \n.
func (t *VT) Text(r0, c0, r1, c1 int) string {
	var sb strings.Builder
	for y := r0; y <= r1; y++ {
		l := t.LineAt(y)
		a, b := 0, len(l)
		if y == r0 {
			a = c0
		}
		if y == r1 {
			b = min(c1, len(l))
		}
		var line []rune
		for x := max(a, 0); x < b; x++ {
			if l[x].At&AtWideCont != 0 {
				continue
			}
			line = append(line, l[x].R)
		}
		sb.WriteString(strings.TrimRight(string(line), " "))
		if y < r1 {
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}
