package core

import (
	"radgin/i18n"
	"regexp"
	"strings"
	"unicode/utf8"
)

// ---------------------------------------------------------------- YAML
//
// YAML is large, so only what is plainly wrong is told (YAML 1.2, yaml.org/
// spec/1.2.2): a tab in the indentation, a quote or a [ { that is never
// closed, a ":" in a plain value ("run: echo a: b"), a line of a mapping
// with no ":", and a key twice in a mapping.

var yamlBlockStart = regexp.MustCompile(`(^|[\s:-])[|>][+-]?[0-9]?[+-]?\s*(#.*)?$`)

type yamlCtx struct {
	indent int
	keys   map[string]int // the key, and the line it was first seen on
}

type yamlP struct {
	ds    []Diagnostic
	lines []string
}

func (p *yamlP) add(ln, bytePos int, msg string) {
	if len(p.ds) >= 30 {
		return
	}
	s := p.lines[ln]
	p.ds = append(p.ds, Diagnostic{Line: ln + 1, Col: utf8.RuneCountInString(s[:min(bytePos, len(s))]) + 1, Severity: "error", Message: "YAML: " + msg})
}

// lintYAML reads the text line by line.
func lintYAML(src string) []Diagnostic {
	p := &yamlP{ds: []Diagnostic{}, lines: strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")}
	var ctxs []yamlCtx
	blockParent := -1                   // inside a | or > scalar: its parent's indent
	quote, qLine, qCol := byte(0), 0, 0 // inside a quoted scalar that goes on over lines
	var flow []byte                     // the brackets open in a flow collection
	var flowAt [][2]int
	for ln, line := range p.lines {
		i := 0
		// carry on what the previous line left open
		if quote != 0 {
			j := yamlQuoteEnd(line, 0, quote)
			if j < 0 {
				continue
			}
			quote, i = 0, j
			if len(flow) == 0 {
				continue
			}
		}
		if len(flow) > 0 {
			var at int
			flow, flowAt, quote, at = p.flowScan(ln, line, i, flow, flowAt)
			if quote != 0 {
				qLine, qCol = ln, at
			}
			continue
		}
		trim := strings.TrimLeft(line, " \t")
		if blockParent >= 0 {
			if trim == "" || len(line)-len(trim) > blockParent {
				continue
			}
			blockParent = -1
		}
		if trim == "" || trim[0] == '#' {
			continue
		}
		ws := line[:len(line)-len(trim)]
		if strings.Contains(ws, "\t") {
			p.add(ln, strings.IndexByte(line, '\t'), i18n.T("インデントにタブは使えません（空白を使います）"))
			continue
		}
		if trim == "---" || trim == "..." || strings.HasPrefix(trim, "--- ") || strings.HasPrefix(trim, "... ") {
			ctxs = ctxs[:0]
			continue
		}
		col := len(ws)
		rest := trim
		// the "- " entries of a sequence
		for rest == "-" || strings.HasPrefix(rest, "- ") {
			for len(ctxs) > 0 && ctxs[len(ctxs)-1].indent > col {
				ctxs = ctxs[:len(ctxs)-1]
			}
			after := strings.TrimLeft(rest[1:], " ")
			col += len(rest) - len(after)
			rest = after
		}
		if rest == "" || rest[0] == '#' {
			continue
		}
		if rest[0] == '?' || rest[0] == '%' && col == 0 {
			continue
		}
		// a key
		key, valAt, isKey := yamlKey(rest)
		if !isKey {
			switch rest[0] {
			case '[', '{':
				var at int
				flow, flowAt, quote, at = p.flowScan(ln, line, col, nil, nil)
				if quote != 0 {
					qLine, qCol = ln, at
				}
			case '|', '>': // "- |": a block scalar as a list item
				if yamlBlockStart.MatchString(" " + rest) {
					blockParent = len(ws)
				}
			case '"', '\'':
				if j := yamlQuoteEnd(line, col+1, rest[0]); j < 0 {
					quote, qLine, qCol = rest[0], ln, col
				}
			default:
				// a line of a mapping that is no key
				if top := len(ctxs) - 1; top >= 0 && ctxs[top].indent == col && ctxs[top].keys != nil && !strings.ContainsAny(rest[:1], "&*!|>@`") {
					p.add(ln, col, i18n.T("キーの後に ':' が必要です（'key: value' の形で書きます）"))
				}
			}
			continue
		}
		for len(ctxs) > 0 && ctxs[len(ctxs)-1].indent > col {
			ctxs = ctxs[:len(ctxs)-1]
		}
		if len(ctxs) == 0 || ctxs[len(ctxs)-1].indent < col {
			ctxs = append(ctxs, yamlCtx{col, map[string]int{}})
		}
		if key != "<<" {
			if first, dup := ctxs[len(ctxs)-1].keys[key]; dup {
				p.add(ln, col, i18n.Tf("キー '%s' が重複しています（%d 行目にもあります）", key, first+1))
			} else {
				ctxs[len(ctxs)-1].keys[key] = ln
			}
		}
		val := rest[valAt:]
		vcol := col + valAt
		val, vcol = yamlSkipProps(val, vcol)
		if val == "" || val[0] == '#' {
			continue
		}
		switch val[0] {
		case '|', '>':
			if yamlBlockStart.MatchString(" " + val) {
				blockParent = len(ws)
			}
		case '[', '{':
			var at int
			flow, flowAt, quote, at = p.flowScan(ln, line, vcol, nil, nil)
			if quote != 0 {
				qLine, qCol = ln, at
			}
		case '"', '\'':
			if j := yamlQuoteEnd(line, vcol+1, val[0]); j < 0 {
				quote, qLine, qCol = val[0], ln, vcol
			} else if tail := strings.TrimSpace(yamlStripComment(line[j:])); tail != "" {
				p.add(ln, j, i18n.T("引用符で囲んだ値の後に余計な文字があります"))
			}
		case '*':
		case '@', '`':
			p.add(ln, vcol, i18n.Tf("'%s' で始まる値は引用符で囲みます", string(val[0])))
		default:
			plain := yamlStripComment(val)
			if k := yamlColonInPlain(plain); k >= 0 {
				p.add(ln, vcol+k, i18n.T("ここに ':' は使えません（':' を含む値は引用符で囲みます）"))
			}
		}
	}
	if quote != 0 {
		p.add(qLine, qCol, i18n.T("引用符が閉じていません"))
	}
	for _, at := range flowAt {
		p.add(at[0], at[1], i18n.T("括弧が閉じていません"))
		break
	}
	return p.ds
}

// yamlKey splits "key: value" at the first ": " (or a ":" that ends the line)
// that is not inside quotes; valAt is where the value begins.
func yamlKey(s string) (key string, valAt int, ok bool) {
	if s == "" {
		return
	}
	switch s[0] {
	case '"', '\'':
		j := yamlQuoteEnd(s, 1, s[0])
		if j < 0 {
			return
		}
		rest := strings.TrimLeft(s[j:], " ")
		if rest == "" || rest[0] != ':' || len(rest) > 1 && rest[1] != ' ' {
			return
		}
		return s[1 : j-1], len(s) - len(rest) + 1 + len(rest[1:]) - len(strings.TrimLeft(rest[1:], " ")), true
	case '[', '{', '|', '>', '*', '&', '!', '#', '@', '`':
		if s[0] != '&' && s[0] != '!' {
			return
		}
	}
	for j := 0; j < len(s); j++ {
		switch {
		case s[j] == '#' && j > 0 && s[j-1] == ' ':
			return
		case s[j] == ':' && (j+1 == len(s) || s[j+1] == ' '):
			return strings.TrimSpace(s[:j]), j + 1 + len(s[j+1:]) - len(strings.TrimLeft(s[j+1:], " ")), true
		}
	}
	return
}

// yamlSkipProps skips the anchors and tags before a value.
func yamlSkipProps(v string, col int) (string, int) {
	for v != "" && (v[0] == '&' || v[0] == '!') {
		j := strings.IndexByte(v, ' ')
		if j < 0 {
			return "", col + len(v)
		}
		rest := strings.TrimLeft(v[j:], " ")
		col += len(v) - len(rest)
		v = rest
	}
	return v, col
}

// yamlQuoteEnd gives the index after the quote that closes the one that is
// open at s[from:], -1 if it does not close in this line.
func yamlQuoteEnd(s string, from int, q byte) int {
	for j := from; j < len(s); j++ {
		switch {
		case q == '"' && s[j] == '\\':
			j++
		case s[j] == q:
			if q == '\'' && j+1 < len(s) && s[j+1] == '\'' {
				j++
				continue
			}
			return j + 1
		}
	}
	return -1
}

// yamlStripComment cuts a trailing " # comment".
func yamlStripComment(s string) string {
	for j := 1; j < len(s); j++ {
		if s[j] == '#' && (s[j-1] == ' ' || s[j-1] == '\t') {
			return strings.TrimRight(s[:j], " \t")
		}
	}
	if strings.HasPrefix(s, "#") {
		return ""
	}
	return strings.TrimRight(s, " \t")
}

// yamlColonInPlain: where a plain value has a ":" that makes it a mapping.
func yamlColonInPlain(s string) int {
	for j := 0; j < len(s); j++ {
		if s[j] == ':' && (j+1 == len(s) || s[j+1] == ' ' || s[j+1] == '\t') {
			return j
		}
	}
	return -1
}

// flowScan reads a flow collection from line[from:], as far as the line
// goes, with open as the brackets open before. It returns what is open at
// the end of the line, and a quote that goes on over lines (with where it
// starts).
func (p *yamlP) flowScan(ln int, line string, from int, open []byte, at [][2]int) ([]byte, [][2]int, byte, int) {
	for j := from; j < len(line); j++ {
		c := line[j]
		switch {
		case c == '"' || c == '\'':
			e := yamlQuoteEnd(line, j+1, c)
			if e < 0 {
				return open, at, c, j
			}
			j = e - 1
		case c == '#' && (j == 0 || line[j-1] == ' ' || line[j-1] == '\t'):
			return open, at, 0, len(line)
		case c == '[' || c == '{':
			open = append(open, c)
			at = append(at, [2]int{ln, j})
		case c == ']' || c == '}':
			if len(open) == 0 {
				p.add(ln, j, i18n.Tf("'%s' に対応する開き括弧がありません", string(c)))
				return nil, nil, 0, len(line)
			}
			want := byte('[')
			if c == '}' {
				want = '{'
			}
			if open[len(open)-1] != want {
				p.add(ln, j, i18n.Tf("'%s' を '%s' で閉じています", string(open[len(open)-1]), string(c)))
				return nil, nil, 0, len(line)
			}
			open, at = open[:len(open)-1], at[:len(at)-1]
			if len(open) == 0 {
				if tail := strings.TrimSpace(yamlStripComment(line[j+1:])); tail != "" && !strings.HasPrefix(tail, ",") && !strings.HasPrefix(tail, ":") {
					p.add(ln, j+1, i18n.T("括弧の後に余計な文字があります"))
				}
				return nil, nil, 0, len(line)
			}
		}
	}
	return open, at, 0, len(line)
}
