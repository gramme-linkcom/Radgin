package core

import (
	"radgin/i18n"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Problem statements are kept as a flat list of blocks of styled spans, so the
// UI can draw them without any HTML.

type SpanKind int

const (
	SpText SpanKind = iota
	SpMath
	SpCode
	SpBold
)

type Span struct {
	Kind SpanKind `json:"k,omitempty"`
	Text string   `json:"t"`
	// Script is +1 for a superscript and -1 for a subscript.
	Script int `json:"s,omitempty"`
}

type BlockKind int

const (
	BlPara BlockKind = iota
	BlHeading
	BlPre
	BlItem
	BlRule
)

type Block struct {
	Kind   BlockKind `json:"k,omitempty"`
	Depth  int       `json:"d,omitempty"` // list nesting, from 1 for items
	Marker string    `json:"m,omitempty"` // "•" or "1."
	Spans  []Span    `json:"sp,omitempty"`
}

// PlainText flattens spans, writing scripts the way the TeX source does.
func PlainText(sp []Span) string {
	var b strings.Builder
	for _, s := range sp {
		switch s.Script {
		case 1:
			b.WriteString("^" + s.Text)
		case -1:
			b.WriteString("_" + s.Text)
		default:
			b.WriteString(s.Text)
		}
	}
	return b.String()
}

// ParseStatement extracts the Japanese statement (or the English one when
// there is no Japanese) from an AtCoder task page.
func ParseStatement(page string) []Block {
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		return nil
	}
	root := find(doc, func(n *html.Node) bool { return attr(n, "id") == "task-statement" })
	if root == nil {
		return nil
	}
	if ja := find(root, func(n *html.Node) bool { return hasClass(n, "lang-ja") }); ja != nil {
		root = ja
	} else if en := find(root, func(n *html.Node) bool { return hasClass(n, "lang-en") }); en != nil {
		root = en
	}
	p := &stParser{}
	p.blocks(root, 0)
	p.flush()
	return p.out
}

type stParser struct {
	out []Block
	cur []Span // inline content not inside a <p>, flushed as a paragraph
}

func (p *stParser) add(b Block) {
	b.Spans = tidy(b.Spans, b.Kind == BlPre)
	if b.Kind != BlRule && b.Kind != BlItem && b.Kind != BlPre && len(b.Spans) == 0 {
		return
	}
	p.out = append(p.out, b)
}

func (p *stParser) flush() {
	if len(p.cur) > 0 {
		p.add(Block{Kind: BlPara, Spans: p.cur})
		p.cur = nil
	}
}

func (p *stParser) blocks(n *html.Node, depth int) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.TextNode {
			if strings.TrimSpace(c.Data) != "" {
				p.cur = append(p.cur, Span{Text: c.Data})
			}
			continue
		}
		if c.Type != html.ElementNode {
			continue
		}
		switch c.DataAtom {
		case atom.H1, atom.H2, atom.H3, atom.H4:
			p.flush()
			p.add(Block{Kind: BlHeading, Spans: []Span{{Text: textOf(c)}}})
		case atom.P:
			p.flush()
			p.add(Block{Kind: BlPara, Spans: inline(c, nil, false)})
		case atom.Pre:
			p.flush()
			p.add(Block{Kind: BlPre, Spans: inline(c, nil, true)})
		case atom.Ul, atom.Ol:
			p.flush()
			p.list(c, depth+1)
		case atom.Hr:
			p.flush()
			p.add(Block{Kind: BlRule})
		case atom.Table:
			p.flush()
			p.table(c)
		case atom.Var, atom.Code, atom.Strong, atom.B, atom.Em, atom.A, atom.Br, atom.Img, atom.Sub, atom.Sup:
			p.cur = inlineNode(c, p.cur, false)
		case atom.Script, atom.Style:
		default: // div, section, blockquote, span, …
			p.blocks(c, depth)
		}
	}
}

func (p *stParser) list(n *html.Node, depth int) {
	i := 0
	for li := n.FirstChild; li != nil; li = li.NextSibling {
		if li.DataAtom != atom.Li {
			continue
		}
		i++
		mark := "•"
		if n.DataAtom == atom.Ol {
			mark = itoa(i) + "."
		}
		var sp []Span
		var nested []*html.Node
		for c := li.FirstChild; c != nil; c = c.NextSibling {
			if c.DataAtom == atom.Ul || c.DataAtom == atom.Ol || c.DataAtom == atom.Pre {
				nested = append(nested, c)
				continue
			}
			sp = inlineNode(c, sp, false)
		}
		p.add(Block{Kind: BlItem, Depth: depth, Marker: mark, Spans: sp})
		for _, c := range nested {
			if c.DataAtom == atom.Pre {
				p.add(Block{Kind: BlPre, Depth: depth, Spans: inline(c, nil, true)})
			} else {
				p.list(c, depth+1)
			}
		}
	}
}

func (p *stParser) table(n *html.Node) {
	var rows [][][]Span
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.DataAtom == atom.Tr {
				var row [][]Span
				for td := c.FirstChild; td != nil; td = td.NextSibling {
					if td.DataAtom == atom.Td || td.DataAtom == atom.Th {
						row = append(row, tidy(inline(td, nil, false), false))
					}
				}
				rows = append(rows, row)
			} else {
				walk(c)
			}
		}
	}
	walk(n)
	for _, row := range rows {
		var sp []Span
		for i, cell := range row {
			if i > 0 {
				sp = append(sp, Span{Text: "  │  "})
			}
			sp = append(sp, cell...)
		}
		p.add(Block{Kind: BlPara, Spans: sp})
	}
}

// inline collects the inline content of n's children.
func inline(n *html.Node, sp []Span, pre bool) []Span {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		sp = inlineNode(c, sp, pre)
	}
	return sp
}

func inlineNode(c *html.Node, sp []Span, pre bool) []Span {
	switch {
	case c.Type == html.TextNode:
		sp = append(sp, Span{Text: c.Data})
	case c.Type != html.ElementNode:
	case c.DataAtom == atom.Var:
		sp = append(sp, TeX(textOf(c))...)
	case c.DataAtom == atom.Code || c.DataAtom == atom.Kbd || c.DataAtom == atom.Samp:
		sp = append(sp, Span{Kind: SpCode, Text: textOf(c)})
	case c.DataAtom == atom.Strong || c.DataAtom == atom.B:
		for _, s := range inline(c, nil, pre) {
			if s.Kind == SpText {
				s.Kind = SpBold
			}
			sp = append(sp, s)
		}
	case c.DataAtom == atom.Br:
		if pre {
			sp = append(sp, Span{Text: "\n"})
		} else {
			sp = append(sp, Span{Text: string(brMark)})
		}
	case c.DataAtom == atom.Img:
		sp = append(sp, Span{Text: i18n.T("［画像］")})
	case c.DataAtom == atom.Sub || c.DataAtom == atom.Sup:
		s := Span{Kind: SpMath, Text: textOf(c), Script: -1}
		if c.DataAtom == atom.Sup {
			s.Script = 1
		}
		sp = append(sp, s)
	case c.DataAtom == atom.Script || c.DataAtom == atom.Style:
	default:
		sp = inline(c, sp, pre)
	}
	return sp
}

// brMark stands for <br> until whitespace has been collapsed.
const brMark = ' '

// tidy collapses HTML whitespace (except in <pre>) and merges neighbours.
func tidy(sp []Span, pre bool) []Span {
	var out []Span
	space := true // at start, or after a space or line break: drop further spaces
	for _, s := range sp {
		t := strings.ReplaceAll(s.Text, "\r\n", "\n")
		if !pre {
			var b strings.Builder
			for _, r := range t {
				switch {
				case r == brMark:
					t := strings.TrimRight(b.String(), " ")
					b.Reset()
					b.WriteString(t)
					if b.Len() == 0 && len(out) > 0 {
						out[len(out)-1].Text = strings.TrimRight(out[len(out)-1].Text, " ")
					}
					b.WriteByte('\n')
					space = true
				case unicode.IsSpace(r) && s.Kind != SpCode:
					if !space {
						b.WriteByte(' ')
					}
					space = true
				default:
					b.WriteRune(r)
					space = false
				}
			}
			t = b.String()
		}
		if t == "" {
			continue
		}
		if n := len(out); n > 0 && out[n-1].Kind == s.Kind && out[n-1].Script == s.Script {
			out[n-1].Text += t
			continue
		}
		out = append(out, Span{Kind: s.Kind, Text: t, Script: s.Script})
	}
	trim := " \n"
	if pre {
		trim = "\n"
	}
	for len(out) > 0 {
		out[len(out)-1].Text = strings.TrimRight(out[len(out)-1].Text, trim)
		if out[len(out)-1].Text != "" {
			break
		}
		out = out[:len(out)-1]
	}
	if len(out) > 0 && pre {
		out[0].Text = strings.TrimLeft(out[0].Text, "\n")
	}
	return out
}

func textOf(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

func find(n *html.Node, ok func(*html.Node) bool) *html.Node {
	if n.Type == html.ElementNode && ok(n) {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if r := find(c, ok); r != nil {
			return r
		}
	}
	return nil
}

func attr(n *html.Node, k string) string {
	for _, a := range n.Attr {
		if a.Key == k {
			return a.Val
		}
	}
	return ""
}

func hasClass(n *html.Node, c string) bool {
	for _, f := range strings.Fields(attr(n, "class")) {
		if f == c {
			return true
		}
	}
	return false
}

func itoa(i int) string {
	if i < 10 {
		return string(rune('0' + i))
	}
	return itoa(i/10) + string(rune('0'+i%10))
}
