package main

import (
	"image"
	"strings"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"

	"radgin/rich"
	"radgin/theme"
)

// ---------------------------------------------------------------- Markdown, drawn as Colab does

const (
	mdSize     unit.Sp = 14
	mdLineH            = 1.6
	mdTableTxt unit.Sp = 12.5
)

var mdLink = theme.RGB(0x8ab4f8)

// mdSpans turns inline Markdown into styled spans: **bold**, __bold__,
// *em*, `code`, [text](url) and <br>.
func (u *UI) mdSpans(s string, size unit.Sp, bold bool) []rich.SpanStyle {
	var out []rich.SpanStyle
	var b strings.Builder
	strong := false
	style := func() rich.SpanStyle {
		f := u.f.UI
		if strong || bold {
			f = u.f.UIBold
			f.Weight = font.Bold
		}
		return rich.SpanStyle{Font: f, Size: size, Color: theme.Fg}
	}
	flush := func() {
		if b.Len() > 0 {
			sp := style()
			sp.Content = b.String()
			out = append(out, sp)
			b.Reset()
		}
	}
	s = strings.NewReplacer("<br>", "\n", "<br/>", "\n", "<br />", "\n", "&nbsp;", " ", "&lt;", "<", "&gt;", ">", "&amp;", "&").Replace(s)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s) && strings.IndexByte("\\`*_[]()#|<>!-.", s[i+1]) >= 0:
			i++
			b.WriteByte(s[i])
		case (c == '*' || c == '_') && i+1 < len(s) && s[i+1] == c:
			flush()
			strong = !strong
			i++
		case c == '*' && i+1 < len(s) && s[i+1] != ' ' && strings.IndexByte(s[i+1:], '*') > 0:
			// emphasis: the text stays, the marks go (no italic face loaded)
			j := strings.IndexByte(s[i+1:], '*')
			b.WriteString(s[i+1 : i+1+j])
			i += j + 1
		case c == '~' && i+1 < len(s) && s[i+1] == '~':
			// strikethrough: the marks go (no strike face)
			i++
		case c == '!' && i+1 < len(s) && s[i+1] == '[':
			// an image: its alt text, as a link
			if j := strings.Index(s[i:], "]("); j > 0 {
				if k := strings.IndexByte(s[i+j:], ')'); k > 0 {
					flush()
					out = append(out, rich.SpanStyle{Font: style().Font, Size: size, Color: mdLink, Content: tr("[画像: ") + s[i+2:i+j] + "]"})
					i += j + k
					continue
				}
			}
			b.WriteByte(c)
		case c == '`':
			if j := strings.IndexByte(s[i+1:], '`'); j >= 0 {
				flush()
				out = append(out, rich.SpanStyle{Font: u.f.Mono, Size: size - 1, Color: theme.SynString, Content: s[i+1 : i+1+j]})
				i += j + 1
				continue
			}
			b.WriteByte(c)
		case c == '[':
			if j := strings.Index(s[i:], "]("); j > 0 {
				if k := strings.IndexByte(s[i+j:], ')'); k > 0 {
					flush()
					out = append(out, rich.SpanStyle{Font: style().Font, Size: size, Color: mdLink, Content: s[i+1 : i+j]})
					i += j + k
					continue
				}
			}
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	flush()
	if len(out) == 0 {
		out = []rich.SpanStyle{{Font: u.f.UI, Size: size, Content: " "}}
	}
	return out
}

func mdText(gtx layout.Context, sh *rich.TextStyle) layout.Dimensions {
	gtx.Constraints.Min.Y = 0
	return sh.Layout(gtx, nil)
}

// mdPara draws inline Markdown wrapped, with Colab's line spacing.
func (u *UI) mdPara(gtx layout.Context, s string, size unit.Sp, bold bool) layout.Dimensions {
	t := rich.Text(u.f.Shaper, u.mdSpans(s, size, bold)...)
	t.LineHeightScale = mdLineH
	return mdText(gtx, &t)
}

// renderMarkdown draws a Markdown cell: headings, paragraphs, lists,
// quotes, tables, code blocks and rules.
func (u *UI) renderMarkdown(gtx layout.Context, src string) layout.Dimensions {
	if strings.TrimSpace(src) == "" {
		return theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg4, tr("ダブルクリックして Markdown を編集"))
	}
	var ch []layout.FlexChild
	add := func(top, bottom unit.Dp, w layout.Widget) {
		if len(ch) == 0 {
			top = 0
		}
		ch = append(ch, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: top, Bottom: bottom}.Layout(gtx, w)
		}))
	}
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	var para []string
	flush := func() {
		if len(para) == 0 {
			return
		}
		t := strings.Join(para, " ")
		para = nil
		add(0, 10, func(gtx layout.Context) layout.Dimensions { return u.mdPara(gtx, t, mdSize, false) })
	}
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		tl := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(tl, "```"):
			flush()
			var code []string
			for i++; i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```"); i++ {
				code = append(code, lines[i])
			}
			t := strings.Join(code, "\n")
			add(0, 10, func(gtx layout.Context) layout.Dimensions {
				m := op.Record(gtx.Ops)
				d := layout.UniformInset(8).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return theme.WrapLabel(gtx, u.f.Shaper, u.f.Mono, 12.5, theme.Fg2, t)
				})
				call := m.Stop()
				theme.FillRound(gtx, image.Rect(0, 0, gtx.Constraints.Max.X, d.Size.Y), gtx.Dp(4), theme.Bg0)
				call.Add(gtx.Ops)
				return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, d.Size.Y)}
			})
		case strings.HasPrefix(tl, "#") && strings.TrimLeft(tl, "#") != "" && strings.TrimLeft(tl, "#")[0] == ' ':
			flush()
			n := min(len(tl)-len(strings.TrimLeft(tl, "#")), 6)
			t := strings.TrimSpace(tl[n:])
			sz := []unit.Sp{25, 21, 18, 16, 14.5, 14}[n-1]
			add(10, 10, func(gtx layout.Context) layout.Dimensions {
				tt := rich.Text(u.f.Shaper, u.mdSpans(t, sz, false)...)
				tt.LineHeightScale = 1.3
				d := mdText(gtx, &tt)
				if n <= 2 {
					// H1 and H2 are underlined, as on GitHub
					y := d.Size.Y + gtx.Dp(6)
					theme.Fill(gtx, image.Rect(0, y, gtx.Constraints.Max.X, y+gtx.Dp(1)), theme.Line2)
					d.Size.Y = y + gtx.Dp(1)
				}
				return d
			})
		case tl == "":
			flush()
		case strings.HasPrefix(tl, "|"):
			flush()
			var rows []string
			for ; i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "|"); i++ {
				rows = append(rows, strings.TrimSpace(lines[i]))
			}
			i--
			tb := parseMDTable(rows)
			add(2, 10, func(gtx layout.Context) layout.Dimensions { return u.mdTable(gtx, tb) })
		case strings.HasPrefix(tl, "- ") || strings.HasPrefix(tl, "* ") || strings.HasPrefix(tl, "+ ") || isNumbered(tl):
			flush()
			indent := len(l) - len(strings.TrimLeft(l, " \t"))
			mark := "•"
			body := tl[2:]
			if isNumbered(tl) {
				j := strings.IndexAny(tl, ".)")
				mark, body = tl[:j+1], strings.TrimSpace(tl[j+1:])
			}
			// a task: - [ ] / - [x]
			if len(body) >= 3 && body[0] == '[' && body[2] == ']' && strings.IndexByte(" xX", body[1]) >= 0 {
				mark = "[ ]"
				if body[1] != ' ' {
					mark = "[x]"
				}
				body = strings.TrimSpace(body[3:])
			}
			add(0, 4, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(12 + indent*8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if mark == "[ ]" || mark == "[x]" {
								return mdCheck(gtx, mark == "[x]")
							}
							d := theme.Label(gtx, u.f.Shaper, u.f.UI, mdSize, theme.Fg2, mark)
							d.Size.X = max(d.Size.X+gtx.Dp(8), gtx.Dp(20))
							return d
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return u.mdPara(gtx, body, mdSize, false) }),
					)
				})
			})
		case strings.HasPrefix(tl, ">"):
			flush()
			// a quote's lines run together; an empty quote line parts them
			var parts []string
			var cur []string
			for ; i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), ">"); i++ {
				q := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[i]), ">"))
				if q == "" {
					if len(cur) > 0 {
						parts, cur = append(parts, strings.Join(cur, " ")), nil
					}
					continue
				}
				cur = append(cur, q)
			}
			i--
			if len(cur) > 0 {
				parts = append(parts, strings.Join(cur, " "))
			}
			add(2, 10, func(gtx layout.Context) layout.Dimensions {
				var qc []layout.FlexChild
				for k, p := range parts {
					bottom := unit.Dp(6)
					if k == len(parts)-1 {
						bottom = 0
					}
					qc = append(qc, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Bottom: bottom}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return u.mdPara(gtx, p, mdSize, false)
						})
					}))
				}
				d := layout.Inset{Left: 20, Top: 2, Bottom: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, qc...)
				})
				theme.Fill(gtx, image.Rect(gtx.Dp(4), 0, gtx.Dp(8), d.Size.Y), theme.Line2)
				return d
			})
		case strings.Trim(tl, "-*_ ") == "" && len(tl) >= 3:
			flush()
			add(4, 8, func(gtx layout.Context) layout.Dimensions {
				theme.Fill(gtx, image.Rect(0, 0, gtx.Constraints.Max.X, gtx.Dp(1)), theme.Line2)
				return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, gtx.Dp(1))}
			})
		default:
			para = append(para, tl)
		}
	}
	flush()
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, ch...)
}

func isNumbered(s string) bool {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return i > 0 && i < len(s)-1 && (s[i] == '.' || s[i] == ')') && s[i+1] == ' '
}

// ---------------------------------------------------------------- tables

type mdTable struct {
	head  []string
	align []text.Alignment // per column
	rows  [][]string
}

func splitRow(r string) []string {
	r = strings.TrimSpace(r)
	r = strings.TrimPrefix(r, "|")
	if strings.HasSuffix(r, "|") && !strings.HasSuffix(r, `\|`) {
		r = r[:len(r)-1]
	}
	var cells []string
	var b strings.Builder
	for i := 0; i < len(r); i++ {
		switch {
		case r[i] == '\\' && i+1 < len(r) && r[i+1] == '|':
			b.WriteByte('|')
			i++
		case r[i] == '|':
			cells = append(cells, strings.TrimSpace(b.String()))
			b.Reset()
		default:
			b.WriteByte(r[i])
		}
	}
	return append(cells, strings.TrimSpace(b.String()))
}

func isSepRow(cells []string) bool {
	for _, c := range cells {
		if strings.Trim(c, ":- ") != "" || !strings.Contains(c, "-") {
			return false
		}
	}
	return len(cells) > 0
}

func parseMDTable(rows []string) mdTable {
	var t mdTable
	if len(rows) == 0 {
		return t
	}
	t.head = splitRow(rows[0])
	rest := rows[1:]
	if len(rest) > 0 && isSepRow(splitRow(rest[0])) {
		for _, c := range splitRow(rest[0]) {
			a := text.Start
			switch {
			case strings.HasPrefix(c, ":") && strings.HasSuffix(c, ":"):
				a = text.Middle
			case strings.HasSuffix(c, ":"):
				a = text.End
			}
			t.align = append(t.align, a)
		}
		rest = rest[1:]
	}
	for _, r := range rest {
		t.rows = append(t.rows, splitRow(r))
	}
	return t
}

// mdTable draws a table as Colab does: a bold centred header over a line,
// and striped rows; columns as wide as their text, narrowed to fit.
func (u *UI) mdTable(gtx layout.Context, t mdTable) layout.Dimensions {
	n := len(t.head)
	for _, r := range t.rows {
		n = max(n, len(r))
	}
	if n == 0 {
		return layout.Dimensions{}
	}
	cell := func(r []string, c int) string {
		if c < len(r) {
			return r[c]
		}
		return ""
	}
	padX, padY := gtx.Dp(10), gtx.Dp(5)
	measure := func(s string, bold bool) int {
		g := gtx
		g.Constraints = layout.Constraints{Max: image.Pt(1<<20, 1<<20)}
		m := op.Record(g.Ops)
		tt := rich.Text(u.f.Shaper, u.mdSpans(s, mdTableTxt, bold)...)
		d := tt.Layout(g, nil)
		m.Stop()
		return d.Size.X
	}
	w := make([]int, n)
	for c := range n {
		w[c] = measure(cell(t.head, c), true)
		for _, r := range t.rows {
			w[c] = max(w[c], measure(cell(r, c), false))
		}
		w[c] += 2 * padX
	}
	total := 0
	for _, x := range w {
		total += x
	}
	if avail := gtx.Constraints.Max.X; total > avail && total > 0 {
		// narrow the wide columns first: each keeps at least its fair share
		fair := avail / n
		over, wide := total-avail, 0
		for _, x := range w {
			if x > fair {
				wide += x - fair
			}
		}
		for c, x := range w {
			if x > fair && wide > 0 {
				w[c] = x - over*(x-fair)/wide
			}
		}
		total = 0
		for _, x := range w {
			total += x
		}
	}
	row := func(gtx layout.Context, r []string, head bool, stripe bool) layout.Dimensions {
		// the cells, recorded so the stripe can be drawn under them
		h := 0
		calls := make([]op.CallOp, n)
		widths := make([]int, n)
		for c := range n {
			g := gtx
			g.Constraints = layout.Constraints{Max: image.Pt(max(w[c]-2*padX, 1), 1<<20)}
			m := op.Record(g.Ops)
			tt := rich.Text(u.f.Shaper, u.mdSpans(cell(r, c), mdTableTxt, head)...)
			tt.LineHeightScale = 1.4
			if head {
				tt.Alignment = text.Middle
			} else if c < len(t.align) {
				tt.Alignment = t.align[c]
			}
			g.Constraints.Min.X = g.Constraints.Max.X
			d := tt.Layout(g, nil)
			calls[c], widths[c] = m.Stop(), d.Size.X
			h = max(h, d.Size.Y)
		}
		h += 2 * padY
		if stripe {
			theme.Fill(gtx, image.Rect(0, 0, total, h), theme.RGB(0x2b2c31))
		}
		x := 0
		for c := range n {
			st := op.Offset(image.Pt(x+padX, padY)).Push(gtx.Ops)
			cl := clip.Rect{Max: image.Pt(w[c]-2*padX, h)}.Push(gtx.Ops)
			calls[c].Add(gtx.Ops)
			cl.Pop()
			st.Pop()
			x += w[c]
		}
		if head {
			theme.Fill(gtx, image.Rect(0, h-gtx.Dp(1), total, h), theme.Fg4)
		}
		return layout.Dimensions{Size: image.Pt(total, h)}
	}
	var ch []layout.FlexChild
	ch = append(ch, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return row(gtx, t.head, true, false) }))
	for k, r := range t.rows {
		ch = append(ch, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return row(gtx, r, false, k%2 == 0) }))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, ch...)
}

// mdCheck draws a task's box, ticked when done (the UI font has no ☐ ☑).
func mdCheck(gtx layout.Context, done bool) layout.Dimensions {
	s, y := gtx.Dp(13), gtx.Dp(6)
	r := image.Rect(0, y, s, y+s)
	if done {
		theme.FillRound(gtx, r, gtx.Dp(3), mdLink)
		var p clip.Path
		p.Begin(gtx.Ops)
		p.MoveTo(f32.Pt(float32(s)*0.22, float32(y)+float32(s)*0.52))
		p.LineTo(f32.Pt(float32(s)*0.43, float32(y)+float32(s)*0.74))
		p.LineTo(f32.Pt(float32(s)*0.8, float32(y)+float32(s)*0.28))
		paint.FillShape(gtx.Ops, theme.Bg1, clip.Stroke{Path: p.End(), Width: float32(gtx.Dp(2))}.Op())
	} else {
		theme.StrokeRound(gtx, r, gtx.Dp(3), float32(gtx.Dp(1)), theme.Fg3)
	}
	return layout.Dimensions{Size: image.Pt(s+gtx.Dp(8), y+s)}
}
