package main

import (
	"image"
	"image/color"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/gesture"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/transfer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"radgin/term"
	"radgin/theme"
)

// ---------------------------------------------------------------- the terminal itself

var termPalette = [16]uint32{
	0x000000, 0xcd3131, 0x0dbc79, 0xe5e510, 0x2472c8, 0xbc3fbc, 0x11a8cd, 0xe5e5e5,
	0x666666, 0xf14c4c, 0x23d18b, 0xf5f543, 0x3b8eea, 0xd670d6, 0x29b8db, 0xffffff,
}

func termColor(c uint32, def color.NRGBA) color.NRGBA {
	switch {
	case c == 0:
		return def
	case c&term.ColRGB != 0:
		return theme.RGB(c &^ term.ColRGB)
	}
	i := int(c - 1)
	switch {
	case i < 16:
		return theme.RGB(termPalette[i])
	case i < 232:
		i -= 16
		lv := func(v int) uint32 {
			if v == 0 {
				return 0
			}
			return uint32(55 + v*40)
		}
		return theme.RGB(lv(i/36)<<16 | lv(i/6%6)<<8 | lv(i%6))
	default:
		g := uint32(8 + (i-232)*10)
		return theme.RGB(g<<16 | g<<8 | g)
	}
}

func (u *UI) terminalBody(gtx layout.Context) {
	tp := &u.term
	s := u.curTerm()
	size := gtx.Constraints.Max
	if s == nil {
		lw := func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg3, tr("＋ で新しいターミナルを開きます"))
		}
		theme.At(gtx, gtx.Dp(14), gtx.Dp(8), lw)
		return
	}
	s.wake.Store(false)
	// terminal tabs on the right when there are several
	listW := 0
	if len(tp.sessions) > 1 {
		listW = min(gtx.Dp(150), size.X/4)
		u.termList(gtx, image.Pt(listW, size.Y))
		theme.Fill(gtx, image.Rect(size.X-listW, 0, size.X-listW+1, size.Y), theme.Line)
	}
	area := image.Pt(size.X-listW, size.Y)
	u.termMeasure(gtx, s)
	padX := gtx.Dp(10)
	s.originX = padX
	padY := gtx.Dp(8) // a little room under the tabs
	s.originY = padY
	cols := max(int(float32(area.X-padX-gtx.Dp(14))/s.cellW), 10)
	rows := max((area.Y-padY)/s.lineH, 2)
	if cols != s.lastCols || rows != s.rows {
		s.lastCols, s.rows = cols, rows
		s.t.Mu.Lock()
		s.t.Resize(cols, rows)
		s.t.Mu.Unlock()
		s.p.Resize(cols, rows)
	}
	u.termInput(gtx, s, area)

	t := s.t
	t.Mu.Lock()
	defer t.Mu.Unlock()
	total := t.TotalLines()
	s.scroll = min(max(s.scroll, 0), len(t.Scrollback))
	first := total - t.Rows - s.scroll
	st := clip.Rect{Max: area}.Push(gtx.Ops)
	defer st.Pop()
	defer op.Offset(image.Pt(0, padY)).Push(gtx.Ops).Pop()
	selA, selB := s.selA, s.selB
	if selB.Y < selA.Y || selB.Y == selA.Y && selB.X < selA.X {
		selA, selB = selB, selA
	}
	inSel := func(row, col int) bool {
		if !s.selOn {
			return false
		}
		if row < selA.Y || row > selB.Y {
			return false
		}
		if row == selA.Y && col < selA.X {
			return false
		}
		if row == selB.Y && col >= selB.X {
			return false
		}
		return true
	}
	// the height of a Latin run's line: Japanese (from another face) is
	// centred on it
	refH := 0
	{
		m := op.Record(gtx.Ops)
		d := theme.Label(gtx, u.f.Shaper, u.f.Mono, u.termSize(), theme.Fg, "Mg")
		m.Stop()
		refH = d.Size.Y
	}
	for y := 0; y < t.Rows; y++ {
		row := first + y
		l := t.LineAt(row)
		if l == nil {
			continue
		}
		py := y * s.lineH
		x := 0
		for x < len(l) {
			c := l[x]
			// a run of cells drawn alike (wide characters stand alone, so
			// they sit exactly on their two cells)
			end := x + 1
			if c.At&term.AtWideCont == 0 && term.RuneWidth(c.R) == 1 {
				for end < len(l) && l[end].FG == c.FG && l[end].BG == c.BG && l[end].At == c.At &&
					term.RuneWidth(l[end].R) == 1 && inSel(row, end) == inSel(row, x) {
					end++
				}
			} else if end < len(l) && l[end].At&term.AtWideCont != 0 {
				end++
			}
			fg, bg := termColor(c.FG, theme.Fg), termColor(c.BG, theme.Bg1)
			if c.FG >= 1 && c.FG <= 8 && c.At&term.AtBold != 0 {
				fg = termColor(c.FG+8, theme.Fg) // bold brightens the first eight colours
			}
			if c.At&term.AtInverse != 0 {
				fg, bg = bg, fg
				if c.FG == 0 {
					bg = theme.Fg
				}
				if c.BG == 0 {
					fg = theme.Bg1
				}
			}
			sel := inSel(row, x)
			if sel {
				bg = theme.RGB(0x264f78)
			}
			r := image.Rect(padX+s.colX(x), py, padX+s.colX(end), py+s.lineH)
			if c.BG != 0 || c.At&term.AtInverse != 0 || sel {
				theme.Fill(gtx, r, bg)
			}
			var sb strings.Builder
			blank := true
			for i := x; i < end; i++ {
				if l[i].At&term.AtWideCont != 0 {
					continue
				}
				ch := l[i].R
				if ch == 0 {
					ch = ' '
				}
				if ch != ' ' {
					blank = false
				}
				sb.WriteRune(ch)
			}
			if !blank {
				if c.At&term.AtDim != 0 {
					fg = theme.Alpha(fg, 0x99)
				}
				f := u.f.Mono
				if c.At&term.AtBold != 0 {
					f.Weight = font.Bold
				}
				if c.At&term.AtItalic != 0 {
					f.Style = font.Italic
				}
				txt := strings.TrimRight(sb.String(), " ")
				if term.RuneWidth(c.R) == 2 {
					u.termWide(gtx, f, fg, txt, r, refH)
				} else if s.prop { // a font of uneven widths: each character on its cell
					for i, ch := range []rune(txt) {
						if ch == 0x20 {
							continue
						}
						cs := string(ch)
						theme.At(gtx, padX+s.colX(x+i), py, func(gtx layout.Context) layout.Dimensions {
							return theme.Label(gtx, u.f.Shaper, f, u.termSize(), fg, cs)
						})
					}
				} else {
					theme.At(gtx, r.Min.X, py, func(gtx layout.Context) layout.Dimensions {
						return theme.Label(gtx, u.f.Shaper, f, u.termSize(), fg, txt)
					})
				}
			}
			if c.At&term.AtUnder != 0 {
				theme.Fill(gtx, image.Rect(r.Min.X, r.Max.Y-gtx.Dp(1), r.Max.X, r.Max.Y), fg)
			}
			x = end
		}
	}
	// the cursor, and the text the IME is composing at it
	if !t.HideCursor && s.scroll == 0 {
		cx, cy := padX+s.colX(t.CX), t.CY*s.lineH
		if len(s.ime) > 0 {
			txt := string(s.ime)
			d := theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.Mono, u.termSize(), theme.Fg, txt)
			})
			theme.Fill(gtx, image.Rect(cx, cy, cx+d.Size.X, cy+s.lineH), theme.Bg3)
			theme.At(gtx, cx, cy, func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.Mono, u.termSize(), theme.Fg, txt)
			})
			theme.Fill(gtx, image.Rect(cx, cy+s.lineH-gtx.Dp(1), cx+d.Size.X, cy+s.lineH), theme.Fg)
		} else {
			r := image.Rect(cx, cy, padX+s.colX(t.CX+1), cy+s.lineH)
			if s.focused {
				theme.Fill(gtx, r, theme.Alpha(theme.Fg, 0xc0))
				if l := t.LineAt(first + t.CY); l != nil && t.CX < len(l) && l[t.CX].R > ' ' {
					ch := string(l[t.CX].R)
					theme.At(gtx, cx, cy, func(gtx layout.Context) layout.Dimensions {
						return theme.Label(gtx, u.f.Shaper, u.f.Mono, u.termSize(), theme.Bg1, ch)
					})
				}
			} else {
				theme.StrokeRound(gtx, r, 0, 1, theme.Fg3)
			}
		}
	}
	// a thin scroll position marker while looking back
	if s.scroll > 0 && total > t.Rows {
		h := max(area.Y*t.Rows/total, gtx.Dp(20))
		y := (area.Y - h) * first / max(total-t.Rows, 1)
		theme.Fill(gtx, image.Rect(area.X-gtx.Dp(6), y, area.X-gtx.Dp(2), y+h), theme.Alpha(theme.Fg3, 0x80))
	}
}

func (u *UI) termList(gtx layout.Context, size image.Point) {
	tp := &u.term
	rowH := gtx.Dp(24)
	for i, s := range tp.sessions {
		if s.tab.Clicked(gtx) {
			tp.cur = i
			gtx.Execute(key.FocusCmd{Tag: s})
		}
		if s.bKill.Clicked(gtx) {
			u.removeTerminal(s)
			return
		}
	}
	defer op.Offset(image.Pt(gtx.Constraints.Max.X-size.X, 0)).Push(gtx.Ops).Pop()
	for i, s := range tp.sessions {
		i, s := i, s
		theme.At(gtx, 0, i*rowH, func(gtx layout.Context) layout.Dimensions {
			sz := image.Pt(size.X, rowH)
			gtx.Constraints = layout.Exact(sz)
			return s.tab.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				if i == tp.cur {
					theme.Fill(gtx, image.Rectangle{Max: sz}, theme.Bg3)
				} else if s.tab.Hovered() {
					theme.Fill(gtx, image.Rectangle{Max: sz}, theme.RGB(0x1d1e22))
				}
				name := strings.TrimSuffix(filepath.Base(s.shell), ".exe")
				lw := func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg2, name)
				}
				d := theme.Measure(gtx, lw)
				theme.At(gtx, gtx.Dp(10), (rowH-d.Size.Y)/2, lw)
				if s.tab.Hovered() || i == tp.cur {
					theme.At(gtx, sz.X-gtx.Dp(24), gtx.Dp(2), func(gtx layout.Context) layout.Dimensions {
						return u.button(gtx, &s.bKill, btnOpt{kind: bkIcon, icon: theme.IconTrash, h: 20, minW: 20, iconPx: 12, color: theme.Fg3})
					})
				}
				return layout.Dimensions{Size: sz}
			})
		})
	}
}

// cellAt turns a point in the terminal into a whole-text position.
func (s *termSession) cellAt(p f32.Point) image.Point {
	t := s.t
	first := t.TotalLines() - t.Rows - s.scroll
	col := int((p.X - float32(s.originX)) / max(s.cellW, 1))
	row := first + (int(p.Y)-s.originY)/max(s.lineH, 1)
	return image.Pt(min(max(col, 0), t.Cols), min(max(row, 0), t.TotalLines()-1))
}

func (u *UI) termSend(s *termSession, b string) {
	s.scroll = 0
	s.selOn = false
	go s.p.Write([]byte(b))
}

func (u *UI) termPaste(s *termSession, text string) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\n", "\r")
	if s.t.Bracketed {
		text = "\x1b[200~" + text + "\x1b[201~"
	}
	u.termSend(s, text)
}

func (u *UI) termCopy(gtx layout.Context, s *termSession) bool {
	if !s.selOn || s.selA == s.selB {
		return false
	}
	a, b := s.selA, s.selB
	if b.Y < a.Y || b.Y == a.Y && b.X < a.X {
		a, b = b, a
	}
	s.t.Mu.Lock()
	txt := s.t.Text(a.Y, a.X, b.Y, b.X)
	s.t.Mu.Unlock()
	gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(txt))})
	s.selOn = false
	return true
}

func (u *UI) termInput(gtx layout.Context, s *termSession, area image.Point) {
	tp := &u.term
	mods := key.ModCtrl | key.ModShift | key.ModAlt
	filters := []event.Filter{
		key.FocusFilter{Target: s},
		transfer.TargetFilter{Target: s, Type: "application/text"},
		key.Filter{Focus: s, Name: "", Optional: mods},
		key.Filter{Focus: s, Name: key.NameTab, Optional: key.ModShift},
		key.Filter{Focus: s, Name: key.NameEscape},
		key.Filter{Focus: s, Name: key.NameUpArrow, Optional: mods},
		key.Filter{Focus: s, Name: key.NameDownArrow, Optional: mods},
		key.Filter{Focus: s, Name: key.NameLeftArrow, Optional: mods},
		key.Filter{Focus: s, Name: key.NameRightArrow, Optional: mods},
		key.Filter{Focus: s, Name: key.NameHome, Optional: mods},
		key.Filter{Focus: s, Name: key.NameEnd, Optional: mods},
		key.Filter{Focus: s, Name: key.NamePageUp, Optional: mods},
		key.Filter{Focus: s, Name: key.NamePageDown, Optional: mods},
		key.Filter{Focus: s, Name: key.NameDeleteBackward, Optional: mods},
		key.Filter{Focus: s, Name: key.NameDeleteForward, Optional: mods},
		key.Filter{Focus: s, Name: key.NameReturn, Optional: mods},
		key.Filter{Focus: s, Name: key.NameEnter, Optional: mods},
		key.Filter{Focus: s, Name: key.NameSpace, Optional: mods},
		key.Filter{Focus: s, Name: "C", Required: key.ModShortcut, Optional: key.ModShift},
		key.Filter{Focus: s, Name: "V", Required: key.ModShortcut, Optional: key.ModShift},
		pointer.Filter{Target: s, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel},
	}
	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			break
		}
		switch ev := ev.(type) {
		case key.FocusEvent:
			s.focused = ev.Focus
			s.ime, s.comp = nil, key.Range{Start: -1, End: -1}
		case key.Event:
			if ev.State != key.Press || s.comp.Start >= 0 {
				continue
			}
			u.termKey(gtx, s, ev)
		case key.EditEvent:
			rs := s.ime
			a, b := min(max(ev.Range.Start, 0), len(rs)), min(max(ev.Range.End, 0), len(rs))
			if a > b {
				a, b = b, a
			}
			var nr []rune
			nr = append(nr, rs[:a]...)
			for _, r := range ev.Text {
				if r >= 0x20 && r != 0x7f {
					nr = append(nr, r)
				}
			}
			nr = append(nr, rs[b:]...)
			s.ime = nr
		case key.CompositionEvent:
			s.comp = key.Range(ev)
		case key.SnippetEvent:
			gtx.Execute(key.SnippetCmd{Tag: s, Snippet: key.Snippet{Range: key.Range{Start: 0, End: len(s.ime)}, Text: string(s.ime)}})
		case transfer.DataEvent:
			r := ev.Open()
			b, err := io.ReadAll(r)
			r.Close()
			if err == nil {
				u.termPaste(s, string(b))
			}
		case pointer.Event:
			switch ev.Kind {
			case pointer.Press:
				gtx.Execute(key.FocusCmd{Tag: s})
				if ev.Buttons == pointer.ButtonSecondary {
					// right click: copy the selection, or paste (as Windows Terminal does)
					if !u.termCopy(gtx, s) {
						gtx.Execute(clipboard.ReadCmd{Tag: s})
					}
					continue
				}
				s.t.Mu.Lock()
				s.selA = s.cellAt(ev.Position)
				s.t.Mu.Unlock()
				s.selB, s.selOn, s.selecting = s.selA, false, true
			case pointer.Drag:
				if s.selecting {
					s.t.Mu.Lock()
					s.selB = s.cellAt(ev.Position)
					s.t.Mu.Unlock()
					s.selOn = s.selB != s.selA
				}
			case pointer.Release, pointer.Cancel:
				s.selecting = false
			}
		}
	}
	// text the IME (or plain typing) has finished goes to the program
	if s.comp.Start < 0 && len(s.ime) > 0 {
		txt := string(s.ime)
		s.ime = nil
		u.termSend(s, txt)
		gtx.Execute(key.SnippetCmd{Tag: s, Snippet: key.Snippet{}})
		gtx.Execute(key.SelectionCmd{Tag: s})
	}
	// wheel: look back through the scrollback
	lines := s.t.TotalLines()
	if d := tp.wheel.Update(gtx.Metric, gtx.Source, gtx.Now, gesture.Vertical,
		pointer.ScrollRange{}, pointer.ScrollRange{Min: -1 << 20, Max: 1 << 20}); d != 0 {
		step := d / max(s.lineH/2, 1)
		if step == 0 {
			step = d / max(abs(d), 1)
		}
		s.scroll = min(max(s.scroll-step, 0), max(lines-s.rows, 0))
	}
	st := clip.Rect{Max: area}.Push(gtx.Ops)
	event.Op(gtx.Ops, s)
	tp.wheel.Add(gtx.Ops)
	key.InputHintOp{Tag: s, Hint: key.HintAny}.Add(gtx.Ops)
	pointer.CursorText.Add(gtx.Ops)
	st.Pop()
	if s.focused {
		// keep the IME window at the cursor
		cx, cy := s.originX+s.colX(s.t.CX), s.originY+(s.t.CY+1)*s.lineH
		gtx.Execute(key.SelectionCmd{Tag: s, Range: key.Range{Start: len(s.ime), End: len(s.ime)},
			Caret: key.Caret{Pos: f32.Pt(float32(cx), float32(cy)), Ascent: float32(s.lineH), Descent: 0}})
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// termKey turns a key press into what a console program expects.
func (u *UI) termKey(gtx layout.Context, s *termSession, ev key.Event) {
	ctrl := ev.Modifiers.Contain(key.ModCtrl)
	shift := ev.Modifiers.Contain(key.ModShift)
	alt := ev.Modifiers.Contain(key.ModAlt)
	mod := 1
	if shift {
		mod++
	}
	if alt {
		mod += 2
	}
	if ctrl {
		mod += 4
	}
	csi := func(final string) string {
		if mod > 1 {
			return "\x1b[1;" + strconv.Itoa(mod) + final
		}
		if s.t.AppCursor && strings.Contains("ABCDHF", final) {
			return "\x1bO" + final
		}
		return "\x1b[" + final
	}
	tilde := func(n string) string {
		if mod > 1 {
			return "\x1b[" + n + ";" + strconv.Itoa(mod) + "~"
		}
		return "\x1b[" + n + "~"
	}
	var out string
	switch ev.Name {
	case key.NameReturn, key.NameEnter:
		out = "\r"
	case key.NameDeleteBackward:
		out = "\x7f"
		if ctrl {
			out = "\x08"
		}
	case key.NameTab:
		out = "\t"
		if shift {
			out = "\x1b[Z"
		}
	case key.NameEscape:
		out = "\x1b"
	case key.NameUpArrow:
		out = csi("A")
	case key.NameDownArrow:
		out = csi("B")
	case key.NameRightArrow:
		out = csi("C")
	case key.NameLeftArrow:
		out = csi("D")
	case key.NameHome:
		out = csi("H")
	case key.NameEnd:
		out = csi("F")
	case key.NamePageUp:
		if shift {
			s.scroll = min(s.scroll+s.rows/2, len(s.t.Scrollback))
			return
		}
		out = tilde("5")
	case key.NamePageDown:
		if shift {
			s.scroll = max(s.scroll-s.rows/2, 0)
			return
		}
		out = tilde("6")
	case key.NameDeleteForward:
		out = tilde("3")
	case key.NameSpace:
		if ctrl {
			out = "\x00"
		}
	case key.NameF1, key.NameF2, key.NameF3, key.NameF4:
		out = "\x1bO" + string("PQRS"[ev.Name[1]-'1'])
	default:
		n := string(ev.Name)
		if len(n) == 1 && ctrl && !alt {
			c := n[0]
			switch {
			case c == 'C' && shift:
				u.termCopy(gtx, s)
				return
			case c == 'V' && shift || c == 'V':
				gtx.Execute(clipboard.ReadCmd{Tag: s})
				return
			case c == 'C' && u.termCopy(gtx, s):
				return
			case c >= 'A' && c <= 'Z':
				out = string(rune(c - 'A' + 1))
			case c == '[':
				out = "\x1b"
			case c == '\\':
				out = "\x1c"
			case c == ']':
				out = "\x1d"
			}
		} else if len(n) == 1 && alt && !ctrl {
			c := n[0]
			if c >= 'A' && c <= 'Z' && !shift {
				c += 'a' - 'A'
			}
			out = "\x1b" + string(rune(c))
		}
	}
	if out != "" {
		if alt && len(out) == 1 && out[0] != 0x1b {
			out = "\x1b" + out
		}
		u.termSend(s, out)
	}
}

// debugConsole is the bottom panel's debug tab (gendebug.go fills it).
func (u *UI) debugConsole(gtx layout.Context) {
	u.genDebugConsole(gtx)
}

// colX is the x offset of column c.
func (s *termSession) colX(c int) int { return int(float32(c)*s.cellW + 0.5) }

// watchCommands notices a command ending: the line at the caret stops
// looking like a prompt while something runs, and looks like one again
// once the output has settled.
func (u *UI) watchCommands(s *termSession) {
	var runStart time.Time
	ver, still := -1, 0
	for !s.exited.Load() {
		time.Sleep(time.Second)
		s.t.Mu.Lock()
		v := s.t.Version
		var line string
		if s.t.CY >= 0 && s.t.CY < len(s.t.Lines) {
			l := s.t.Lines[s.t.CY]
			rs := make([]rune, 0, min(s.t.CX, len(l)))
			for _, c := range l[:min(s.t.CX, len(l))] {
				if c.R != 0 {
					rs = append(rs, c.R)
				}
			}
			line = string(rs)
		}
		s.t.Mu.Unlock()
		if v == ver {
			still++
		} else {
			still = 0
		}
		ver = v
		prompt := looksLikePrompt(line)
		switch {
		case !prompt && runStart.IsZero():
			runStart = time.Now()
		case prompt && !runStart.IsZero() && still >= 1:
			took := time.Since(runStart)
			runStart = time.Time{}
			u.post(func() { u.notifyDone(tr("ターミナルのコマンド"), took) })
		}
	}
}

// shellQuote writes a path the way the shell reads it as one word.
func shellQuote(shell, p string) string {
	plain := true
	for _, r := range p {
		if !(r == '_' || r == '-' || r == '.' || r == ':' || r == '\\' || r == '/' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r > 127) {
			plain = false
			break
		}
	}
	if plain {
		return p
	}
	sh := strings.ToLower(filepath.Base(shell))
	switch {
	case strings.HasPrefix(sh, "cmd"):
		return `"` + p + `"`
	case strings.Contains(sh, "bash") || strings.Contains(sh, "wsl") || strings.HasSuffix(sh, "sh"):
		return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
	}
	return "'" + strings.ReplaceAll(p, "'", "''") + "'" // PowerShell
}

// dropOnTerminal types the paths into the terminal under window point
// (x, y), if there is one there; Enter is left to the user.
func (u *UI) dropOnTerminal(paths []string, x, y int) bool {
	tp := &u.term
	if u.mode != modeGen || !tp.open || !image.Pt(x, y).In(tp.win) || tp.cur < 0 || tp.cur >= len(tp.sessions) {
		return false
	}
	s := tp.sessions[tp.cur]
	q := make([]string, len(paths))
	for i, p := range paths {
		q[i] = shellQuote(s.shell, p)
	}
	s.p.Write([]byte(strings.Join(q, " ") + " "))
	s.focusNext = true
	u.status(tr("パスをターミナルに入力しました"), msgNormal)
	return true
}

// termWide draws a wide character (Japanese) in its two cells r, centred
// on the line of the Latin text (refH high) as the editor does (editor.go):
// on the same baseline its em box stands higher, and it seems to float.
func (u *UI) termWide(gtx layout.Context, f font.Font, fg color.NRGBA, txt string, r image.Rectangle, refH int) {
	g := gtx
	g.Constraints = layout.Exact(image.Pt(1<<20, 1<<20))
	g.Constraints.Min = image.Point{}
	m := op.Record(g.Ops)
	d := theme.Label(g, u.f.Shaper, f, u.termSize(), fg, txt)
	call := m.Stop()
	dy := (refH - d.Size.Y) / 2
	dx := max(0, (r.Dx()-d.Size.X)/2)
	st := op.Offset(image.Pt(r.Min.X+dx, r.Min.Y+dy)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	st.Pop()
}

// termMeasure finds the size of one cell, again when the font or the scale
// has changed.
func (u *UI) termMeasure(gtx layout.Context, s *termSession) {
	if ck := (termCellKey{u.f.Mono, gtx.Metric.PxPerSp, u.termSize()}); s.cellW == 0 || s.cellFor != ck {
		s.cellFor = ck
		// measured without the panel's width: in a narrow window the line of
		// 100 letters was cut to the panel, the cell came out too small, and
		// the text ran past its cells into the Japanese beside it
		mg := gtx
		mg.Constraints = layout.Constraints{Max: image.Pt(1<<20, 1<<20)}
		d := theme.Measure(mg, func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.Mono, u.termSize(), theme.Fg, strings.Repeat("M", 100))
		})
		s.cellW, s.lineH = max(float32(d.Size.X)/100, 1), max(d.Size.Y, 1)
		narrow := theme.Measure(mg, func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.Mono, u.termSize(), theme.Fg, strings.Repeat("i", 100))
		})
		s.prop = narrow.Size.X < d.Size.X-gtx.Dp(2)
	}
}
