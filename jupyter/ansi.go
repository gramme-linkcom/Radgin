package jupyter

import (
	"strconv"
	"strings"
)

// ---------------------------------------------------------------- ANSI colours in outputs
//
// Programs colour what they print with escape sequences (ESC [ … m): uv's
// and pip's errors, IPython's tracebacks, pytest... ParseANSI turns them
// into spans, as a terminal would show them; other sequences are dropped.

// ANSISpan is a run of text in one style. FG is -1 for the default colour,
// 0–15 for the terminal palette, or RGB|ANSIRGB for a 24-bit colour.
type ANSISpan struct {
	Text string
	FG   int
	Bold bool
}

// ANSIRGB marks an FG that holds a 24-bit colour (0xRRGGBB) in its low bits.
const ANSIRGB = 1 << 24

// HasANSI reports whether s has escape sequences.
func HasANSI(s string) bool { return strings.Contains(s, "\x1b") }

// ParseANSI splits s into styled spans (without the sequences).
func ParseANSI(s string) []ANSISpan {
	var out []ANSISpan
	fg, bold := -1, false
	var b strings.Builder
	flush := func() {
		if b.Len() == 0 {
			return
		}
		t := b.String()
		b.Reset()
		if n := len(out); n > 0 && out[n-1].FG == fg && out[n-1].Bold == bold {
			out[n-1].Text += t
			return
		}
		out = append(out, ANSISpan{Text: t, FG: fg, Bold: bold})
	}
	for i := 0; i < len(s); i++ {
		if s[i] != 0x1b {
			b.WriteByte(s[i])
			continue
		}
		if i+1 < len(s) && s[i+1] == ']' { // OSC (a link, a title): up to BEL or ESC \
			j := i + 2
			for j < len(s) && s[j] != 0x07 && !(s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\') {
				j++
			}
			if j < len(s) && s[j] == 0x1b {
				j++
			}
			i = j
			continue
		}
		if i+1 >= len(s) || s[i+1] != '[' {
			continue // a lone ESC, or another kind of sequence: drop the ESC
		}
		j := i + 2
		for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
			j++
		}
		if j >= len(s) {
			break
		}
		if s[j] == 'm' {
			flush()
			fg, bold = sgr(s[i+2:j], fg, bold)
		}
		i = j
	}
	flush()
	return out
}

// sgr applies "Select Graphic Rendition" parameters (the part of ESC [ … m
// between [ and m).
func sgr(params string, fg int, bold bool) (int, bool) {
	ps := strings.Split(params, ";")
	num := func(k int) int {
		if k >= len(ps) {
			return -1
		}
		n, err := strconv.Atoi(ps[k])
		if err != nil {
			return -1
		}
		return n
	}
	for k := 0; k < len(ps); k++ {
		n := num(k)
		if ps[k] == "" {
			n = 0
		}
		switch {
		case n == 0:
			fg, bold = -1, false
		case n == 1:
			bold = true
		case n == 22:
			bold = false
		case n >= 30 && n <= 37:
			fg = n - 30
		case n >= 90 && n <= 97:
			fg = n - 90 + 8
		case n == 39:
			fg = -1
		case n == 38: // 38;5;N or 38;2;R;G;B
			switch num(k + 1) {
			case 5:
				if c := num(k + 2); c >= 0 && c < 16 {
					fg = c
				} else if c >= 16 && c < 256 {
					fg = ANSIRGB | xterm256(c)
				}
				k += 2
			case 2:
				r, g, bl := num(k+2), num(k+3), num(k+4)
				if r >= 0 && g >= 0 && bl >= 0 {
					fg = ANSIRGB | (r&0xff)<<16 | (g&0xff)<<8 | bl&0xff
				}
				k += 4
			}
		case n == 48: // a background colour: skip its arguments
			switch num(k + 1) {
			case 5:
				k += 2
			case 2:
				k += 4
			}
		}
	}
	return fg, bold
}

// xterm256 is the RGB of colour c (16–255) of the 256-colour palette.
func xterm256(c int) int {
	if c >= 232 {
		v := 8 + (c-232)*10
		return v<<16 | v<<8 | v
	}
	c -= 16
	lv := func(x int) int {
		if x == 0 {
			return 0
		}
		return 55 + x*40
	}
	return lv(c/36)<<16 | lv(c/6%6)<<8 | lv(c%6)
}

// setText keeps s without its escape sequences (for copying), and in
// colour when it had any.
func (o *Output) setText(s string) {
	o.Spans = nil
	if !HasANSI(s) {
		o.Text = s
		return
	}
	o.Spans = ParseANSI(s)
	var b strings.Builder
	for _, sp := range o.Spans {
		b.WriteString(sp.Text)
	}
	o.Text = b.String()
}
