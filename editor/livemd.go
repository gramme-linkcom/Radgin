package editor

import (
	"image"
	"image/color"
	"radgin/i18n"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"

	"radgin/rich"
	"radgin/theme"
)

// ---------------------------------------------------------------- live Markdown (表示 > Markdown のライブ表示)
//
// As Typora and Obsidian do: in a Markdown file, the lines without the caret
// are drawn formatted ("# " becomes a heading, **b** bold, "- " a bullet),
// and the caret's line shows its source, so typing "# " turns the line into
// a heading as soon as the caret leaves it. The text is not changed; code
// fences and tables stay as source. Rows keep their height, so a heading is
// drawn as large as a row allows.

var liveLink = theme.RGB(0x8ab4f8)

func (e *CodeEditor) liveMD() bool { return e.LiveMD && e.Language() == LangMarkdown }

// liveSpans turns inline Markdown into styled spans: **bold**, __bold__,
// *em* and ~~strike~~ (their marks dropped), `code` and [text](url).
func (e *CodeEditor) liveSpans(s string, size unit.Sp, bold bool, col color.NRGBA) []rich.SpanStyle {
	var out []rich.SpanStyle
	var b strings.Builder
	strong := false
	face := func() font.Font {
		if strong || bold {
			f := e.f.UIBold
			f.Weight = font.Bold
			return f
		}
		return e.f.UI
	}
	flush := func() {
		if b.Len() > 0 {
			out = append(out, rich.SpanStyle{Font: face(), Size: size, Color: col, Content: b.String()})
			b.Reset()
		}
	}
	link := func(i int, prefix string) int {
		// [text](url) at s[i]: drawn as prefix+text; the end index, or -1
		if j := strings.Index(s[i:], "]("); j > 0 {
			if k := strings.IndexByte(s[i+j:], ')'); k > 0 {
				flush()
				out = append(out, rich.SpanStyle{Font: face(), Size: size, Color: liveLink, Content: prefix + s[i+1:i+j]})
				return i + j + k
			}
		}
		return -1
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s) && strings.IndexByte("\\`*_[]()#|<>!-.~", s[i+1]) >= 0:
			i++
			b.WriteByte(s[i])
		case (c == '*' || c == '_') && i+1 < len(s) && s[i+1] == c:
			flush()
			strong = !strong
			i++
		case c == '~' && i+1 < len(s) && s[i+1] == '~':
			i++
		case c == '*' && i+1 < len(s) && s[i+1] != ' ' && strings.IndexByte(s[i+1:], '*') > 0:
			j := strings.IndexByte(s[i+1:], '*')
			b.WriteString(s[i+1 : i+1+j])
			i += j + 1
		case c == '`':
			if j := strings.IndexByte(s[i+1:], '`'); j >= 0 {
				flush()
				out = append(out, rich.SpanStyle{Font: e.f.Mono, Size: size * 0.92, Color: theme.SynString, Content: s[i+1 : i+1+j]})
				i += j + 1
				continue
			}
			b.WriteByte(c)
		case c == '!' && i+1 < len(s) && s[i+1] == '[':
			if end := link(i+1, i18n.T("画像: ")); end >= 0 {
				i = end
				continue
			}
			b.WriteByte(c)
		case c == '[':
			if end := link(i, ""); end >= 0 {
				i = end
				continue
			}
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	flush()
	return out
}

// drawLiveMD draws line i formatted at row top y, h tall (its rows), w wide
// (0: no wrapping). false: the line is to be drawn as source.
func (e *CodeEditor) drawLiveMD(gtx layout.Context, line []rune, st uint8, y, h, w int) bool {
	if st == lsFence {
		return false
	}
	s := string(line)
	t := strings.TrimLeft(s, " \t")
	if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") || strings.HasPrefix(t, "|") {
		return false
	}
	if strings.TrimSpace(t) == "" {
		return true
	}
	ind := colOf(line, len([]rune(s))-len([]rune(t)))
	x := e.textX + int(float32(ind)*e.charW-e.scrollX)
	base := e.FontSize
	// a rule
	if len(t) >= 3 && strings.Trim(t, "-*_ ") == "" && strings.Count(t, string(t[0])) >= 3 {
		my := y + e.lineH/2
		theme.Fill(gtx, image.Rect(x, my, e.viewW, my+gtx.Dp(1)), theme.Line2)
		return true
	}
	size, bold, col := base, false, theme.Fg
	body := t
	switch {
	case strings.HasPrefix(t, "#"):
		n := len(t) - len(strings.TrimLeft(t, "#"))
		if n > 6 || len(t) == n || t[n] != ' ' {
			break
		}
		size = base * unit.Sp([]float32{1.42, 1.28, 1.14, 1.05, 1, 1}[n-1])
		bold, body = true, strings.TrimSpace(t[n:])
		if n <= 2 {
			// underlined, as on GitHub
			by := y + h - gtx.Dp(1)
			theme.Fill(gtx, image.Rect(x, by, e.viewW, by+gtx.Dp(1)), theme.Alpha(theme.Line2, 0xa0))
		}
	case strings.HasPrefix(t, "> ") || t == ">":
		theme.Fill(gtx, image.Rect(x, y, x+gtx.Dp(3), y+h), theme.Line2)
		x += int(e.charW * 2)
		body, col = strings.TrimSpace(t[1:]), theme.Fg2
	case len(t) >= 2 && strings.IndexByte("-*+", t[0]) >= 0 && t[1] == ' ':
		body = t[2:]
		cx, cy := x+int(e.charW*0.7), y+e.lineH/2
		if len(body) >= 3 && body[0] == '[' && body[2] == ']' && strings.IndexByte(" xX", body[1]) >= 0 {
			// a task: a box, ticked when done
			bs := gtx.Dp(12)
			r := image.Rect(cx-bs/2, cy-bs/2, cx+bs/2, cy+bs/2)
			if body[1] == ' ' {
				theme.StrokeRound(gtx, r, gtx.Dp(3), float32(gtx.Dp(1)), theme.Fg3)
			} else {
				theme.FillRound(gtx, r, gtx.Dp(3), liveLink)
				col = theme.Fg3 // a done task is dimmed
			}
			body = strings.TrimSpace(body[3:])
		} else {
			r := gtx.Dp(2)
			theme.FillRound(gtx, image.Rect(cx-r, cy-r, cx+r, cy+r), r, theme.Fg2)
		}
		x += int(e.charW * 2)
	}
	spans := e.liveSpans(body, size, bold, col)
	if len(spans) == 0 {
		return true
	}
	g := gtx
	g.Constraints = layout.Constraints{Max: image.Pt(1<<20, 1<<20)}
	if w > 0 {
		g.Constraints.Max.X = max(w-(x-e.textX), gtx.Dp(40))
	}
	m := op.Record(g.Ops)
	tt := rich.Text(e.f.Shaper, spans...)
	d := tt.Layout(g, nil)
	call := m.Stop()
	oy := (e.lineH - min(d.Size.Y, e.lineH)) / 2
	if d.Size.Y > e.lineH {
		oy = 0
	}
	cl := clip.Rect{Min: image.Pt(e.gutterW+gtx.Dp(2), y), Max: image.Pt(e.viewW, y+max(h, d.Size.Y))}.Push(gtx.Ops)
	off := op.Offset(image.Pt(x, y+oy)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()
	cl.Pop()
	return true
}
