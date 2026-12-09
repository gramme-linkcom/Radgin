package core

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
)

// ---------------------------------------------------------------- language servers: answers for the editor
//
// Completions are filtered and ordered by the word being typed; hover text
// (Markdown, usually) becomes a signature and a few lines of plain prose.

// rankItems keeps the items matching prefix — as typed, ignoring case, then
// loosely (its letters in order) — in that order, each by the server's own.
func rankItems(items []LSPItem, prefix string) []LSPItem {
	lp := strings.ToLower(prefix)
	keep := items[:0]
	for _, it := range items {
		f := it.filter
		if f == "" {
			f = it.Label
		}
		lf := strings.ToLower(f)
		switch {
		case strings.HasPrefix(f, prefix):
			it.rank = 0
		case strings.HasPrefix(lf, lp):
			it.rank = 1
		case loose(lf, lp):
			it.rank = 2
		default:
			continue
		}
		keep = append(keep, it)
	}
	sort.SliceStable(keep, func(i, j int) bool {
		a, b := &keep[i], &keep[j]
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		as, bs := a.sort, b.sort
		if as == "" && bs == "" {
			return false
		}
		if as == "" {
			as = a.Label
		}
		if bs == "" {
			bs = b.Label
		}
		return as < bs
	})
	if len(keep) > 100 {
		keep = keep[:100]
	}
	return keep
}

// loose: the same first letter, then the rest of p in order.
func loose(s, p string) bool {
	if p == "" {
		return true
	}
	if s == "" || s[0] != p[0] {
		return false
	}
	i := 0
	for j := 0; j < len(s) && i < len(p); j++ {
		if s[j] == p[i] {
			i++
		}
	}
	return i == len(p)
}

// hoverText is the hover contents as Markdown (plain: it is plain text).
func hoverText(raw json.RawMessage) (text string, plain bool) {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, false
	}
	var mc struct {
		Kind, Value, Language string
	}
	if json.Unmarshal(raw, &mc) == nil {
		switch {
		case mc.Kind == "plaintext":
			return mc.Value, true
		case mc.Language != "":
			return "```" + mc.Language + "\n" + mc.Value + "\n```", false
		}
		return mc.Value, false
	}
	var arr []json.RawMessage
	if json.Unmarshal(raw, &arr) == nil {
		var parts []string
		for _, a := range arr {
			if t, _ := hoverText(a); strings.TrimSpace(t) != "" {
				parts = append(parts, t)
			}
		}
		return strings.Join(parts, "\n\n"), false
	}
	return "", false
}

// splitHover takes the first code block as the code and the rest, freed of
// Markdown, as the prose. Plain text: its first paragraph is the code.
func splitHover(text string, plain bool) LSPHover {
	var hv LSPHover
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var doc []string
	if plain {
		i := 0
		for i < len(lines) && strings.TrimSpace(lines[i]) == "" {
			i++
		}
		for ; i < len(lines) && strings.TrimSpace(lines[i]) != ""; i++ {
			hv.Code = append(hv.Code, lines[i])
		}
		doc = lines[i:]
	} else {
		fence, first, took := "", false, false
		for _, l := range lines {
			t := strings.TrimSpace(l)
			if fence == "" && (strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~")) {
				fence, first = t[:3], !took
				continue
			}
			if fence != "" && strings.HasPrefix(t, fence) {
				fence = ""
				if first {
					first, took = false, true
				}
				continue
			}
			switch {
			case first:
				hv.Code = append(hv.Code, strings.TrimRight(l, " \t"))
			case fence != "": // a later code block stays as it is
				doc = append(doc, strings.TrimRight(l, " \t"))
			default:
				if t := plainMD(t); t != "\x00" {
					doc = append(doc, t)
				}
			}
		}
	}
	for len(hv.Code) > 0 && strings.TrimSpace(hv.Code[len(hv.Code)-1]) == "" {
		hv.Code = hv.Code[:len(hv.Code)-1]
	}
	if len(hv.Code) > 12 {
		hv.Code = append(hv.Code[:11], "…")
	}
	for i, l := range hv.Code {
		if rs := []rune(l); len(rs) > 160 {
			hv.Code[i] = string(rs[:159]) + "…"
		}
	}
	// the prose: blank lines squeezed to one, at most 16 lines and 1200 letters
	var out []string
	n := 0
	for _, l := range doc {
		if strings.TrimSpace(l) == "" {
			if len(out) > 0 && out[len(out)-1] != "" {
				out = append(out, "")
			}
			continue
		}
		if len(out) >= 16 || n > 1200 {
			out = append(out, "…")
			break
		}
		n += len([]rune(l))
		out = append(out, l)
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	hv.Doc = strings.Join(out, "\n")
	return hv
}

var (
	mdLink   = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	mdEscape = regexp.MustCompile(`\\([\\` + "`" + `*_{}\[\]()#+\-.!|<>~])`)
	mdEntity = strings.NewReplacer("&nbsp;", " ", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#39;", "'", "&amp;", "&", "**", "", "`", "")
)

// plainMD frees a line of prose from Markdown ("\x00": a rule, to drop).
func plainMD(t string) string {
	if t == "---" || t == "***" || t == "___" {
		return "\x00"
	}
	if h := strings.TrimLeft(t, "#"); h != t && (h == "" || h[0] == ' ') {
		t = strings.TrimSpace(h)
	}
	t = mdLink.ReplaceAllString(t, "$1")
	t = mdEscape.ReplaceAllString(t, "\x01$1")
	t = mdEntity.Replace(t)
	return strings.ReplaceAll(t, "\x01", "")
}
