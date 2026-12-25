package editor

import (
	"image"
	"image/color"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"gioui.org/f32"
	"gioui.org/gesture"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"

	"radgin/cxx"
	"radgin/sense"
	"radgin/theme"
)

// ---------------------------------------------------------------- completion

var completionWords = strings.Fields("int long double char bool void auto const constexpr static struct class template " +
	"typename using namespace return break continue while for if else switch case default true false nullptr sizeof " +
	"vector string pair tuple map set multiset unordered_map unordered_set queue priority_queue deque stack bitset array " +
	"make_pair make_tuple emplace_back push_back pop_back push_front pop_front insert erase begin end rbegin rend size " +
	"empty clear resize assign front back sort reverse unique lower_bound upper_bound max min swap accumulate iota fill " +
	"memset abs gcd lcm popcount __builtin_popcountll cin cout cerr endl getline greater less numeric_limits " +
	"next_permutation max_element min_element count find to_string stoi stoll setprecision fixed")

func (e *CodeEditor) docWords() []string {
	if e.wordsVer == e.Buf.Version {
		return e.words
	}
	cl := e.Buf.lineOf(e.caret)
	// in a large file a list a moment old, made near here, is good enough
	if e.Buf.lineCount() > 2000 && e.words != nil && max(cl-e.wordsLine, e.wordsLine-cl) < 300 && time.Since(e.wordsAt) < 3*time.Second {
		return e.words
	}
	e.wordsVer, e.wordsLine, e.wordsAt = e.Buf.Version, cl, time.Now()
	seen := map[string]bool{}
	e.words = e.words[:0]
	// a large file: only the lines around the caret, to stay quick and small
	l0, l1 := max(0, cl-3000), min(e.Buf.lineCount(), cl+3000)
	var t []rune
	for l := l0; l < l1; l++ {
		t = e.Buf.lineInto(l, t)
		base := e.Buf.lineStart(l)
		for i := 0; i < len(t); {
			if isIdentStart(t[i]) {
				j := i
				for j < len(t) && isIdent(t[j]) {
					j++
				}
				// skip the word being typed at the caret
				if j-i >= 3 && !(e.caret >= base+i && e.caret <= base+j) {
					w := string(t[i:j])
					if !seen[w] {
						seen[w] = true
						e.words = append(e.words, w)
					}
				}
				i = j
			} else {
				i++
			}
		}
	}
	return e.words
}

func (e *CodeEditor) refreshCompletion(explicit bool) {
	if e.hasSel() {
		e.closeComp()
		return
	}
	start := e.caret
	for start > 0 && isIdent(e.at(start-1)) {
		start--
	}
	prefix := e.Buf.str(start, e.caret)
	member := false
	var sr *sense.Result
	if e.analyze() {
		_, member = cxx.MemberContext(e.Buf.runes(), start)
	} else if sr = e.senseResult(); sr != nil {
		if its, ok := sr.Annotations(e.Buf.runes(), start, prefix); ok && (explicit || e.snip == nil) {
			e.showComp(annotationItems(its), start, prefix) // Java: after the @
			return
		}
		member = e.senseMember(start)
	}
	// Inside a snippet field Tab means "next field", so only Ctrl+Space
	// brings the list up there.
	if !explicit && (e.snip != nil || prefix == "" && !member) {
		e.closeComp()
		return
	}
	if !member && prefix != "" && unicode.IsDigit([]rune(prefix)[0]) {
		e.closeComp()
		return
	}
	var items []CompItem
	if member {
		if sr != nil {
			items = e.senseMembers(sr, start, prefix)
		} else if ms, ok := cxx.Members(e.Buf.runes(), start); ok {
			items = matchItems(ms, prefix)
		}
	}
	if !member || len(items) == 0 && (prefix != "" || explicit) {
		items = e.wordItems(prefix)
	}
	e.showComp(items, start, prefix)
}

// showComp opens the list with items for the name starting at start, or
// closes it when there are none, and asks the language server for its own.
func (e *CodeEditor) showComp(items []CompItem, start int, prefix string) {
	if len(items) > 60 {
		items = items[:60]
	}
	if len(items) == 0 {
		e.comp = nil
	} else {
		if e.comp == nil {
			e.comp = &completion{}
		}
		e.comp.items, e.comp.start = items, start
		e.comp.sel, e.comp.scroll = 0, 0
	}
	e.requestRemote(start, prefix)
}

func (e *CodeEditor) closeComp() {
	e.comp = nil
	e.compSeq++
}

// matchItems keeps the items starting with prefix (case-sensitive matches
// first, then case-insensitive ones).
func matchItems(src []cxx.Item, prefix string) []CompItem {
	var exact, loose []CompItem
	lp := strings.ToLower(prefix)
	for _, it := range src {
		ci := CompItem{Label: it.Label, Detail: it.Detail, Body: it.Insert, Kind: CompVar + int(it.Kind)}
		switch {
		case strings.HasPrefix(it.Label, prefix):
			exact = append(exact, ci)
		case strings.HasPrefix(strings.ToLower(it.Label), lp):
			loose = append(loose, ci)
		}
	}
	return append(exact, loose...)
}

// wordItems: snippets, then names declared in the code (with their types),
// keywords and library names, then other words in the document.
func (e *CodeEditor) wordItems(prefix string) []CompItem {
	var items []CompItem
	seen := map[string]bool{prefix: true}
	if !e.analyze() {
		if r := e.senseResult(); r != nil {
			return e.senseWords(r, prefix)
		}
		return e.plainWordItems(prefix)
	}
	items = append(items, e.snippetItems(prefix)...)
	if e.identsVer != e.Buf.Version || e.idents == nil {
		e.identsVer = e.Buf.Version
		e.idents = cxx.Idents(e.Buf.runes(), e.caret)
	}
	for _, it := range matchItems(e.idents, prefix) {
		if !seen[it.Label] {
			seen[it.Label] = true
			items = append(items, it)
		}
	}
	var kw []CompItem
	if prefix != "" {
		// the standard library (functions with their parameters, classes, cin/cout ...)
		for _, it := range matchItems(cxx.Globals(), prefix) {
			if !seen[it.Label] {
				seen[it.Label] = true
				kw = append(kw, it)
			}
		}
	}
	for _, w := range completionWords {
		if !seen[w] && strings.HasPrefix(w, prefix) {
			seen[w] = true
			kw = append(kw, CompItem{Label: w, Kind: CompKeyword})
		}
	}
	sort.SliceStable(kw, func(i, j int) bool { return len(kw[i].Label) < len(kw[j].Label) })
	var dw []CompItem
	for _, w := range e.docWords() {
		if !seen[w] && strings.HasPrefix(w, prefix) {
			seen[w] = true
			dw = append(dw, CompItem{Label: w, Kind: CompWord})
		}
	}
	items = append(items, kw...)
	return append(items, dw...)
}

// requestRemote asks the language server, if any, and replaces the list
// with its answer when the caret has not moved meanwhile.
func (e *CodeEditor) requestRemote(start int, prefix string) {
	e.compSeq++
	if e.Remote == nil {
		return
	}
	seq, caret, ver := e.compSeq, e.caret, e.Buf.Version
	l := e.Buf.lineOf(caret)
	e.Remote(e.Buf.String(), l, caret-e.Buf.lineStart(l), func(items []CompItem) {
		if seq != e.compSeq || e.caret != caret || e.Buf.Version != ver || len(items) == 0 {
			return
		}
		var snips []CompItem
		if e.comp != nil {
			for _, it := range e.comp.items {
				if it.Kind == CompSnippet {
					snips = append(snips, it)
				}
			}
		}
		if len(items) > 60 {
			items = items[:60]
		}
		e.comp = &completion{items: append(snips, items...), start: start}
	})
}

func (e *CodeEditor) acceptCompletion() {
	c := e.comp
	e.closeComp()
	if c == nil || c.sel >= len(c.items) {
		return
	}
	it := c.items[c.sel]
	switch {
	case strings.Contains(it.Body, "${"):
		e.expandSnippet(c.start, e.caret, it.Body)
	case it.Body != "":
		e.edit(c.start, e.caret, it.Body, "other")
		e.importAfter(it, c.start)
	default:
		e.edit(c.start, e.caret, it.Label, "other")
		e.importAfter(it, c.start)
	}
}

// importAfter adds the import of the library name just confirmed.
func (e *CodeEditor) importAfter(it CompItem, start int) {
	if it.Kind == CompSnippet || it.Kind == CompKeyword || it.Kind == CompWord {
		return
	}
	if f, ok := e.importFor(it.Label, start); ok {
		e.insertImport(f)
	}
}

func (e *CodeEditor) refreshSignature() {
	if e.Buf.Version == e.sigVer && e.caret == e.sigCaret {
		return
	}
	e.sigVer, e.sigCaret, e.sigHidden = e.Buf.Version, e.caret, false
	e.sig = nil
	if e.hasSel() || !e.analyze() {
		return
	}
	if s, ok := cxx.SignatureAt(e.Buf.runes(), e.caret); ok {
		e.sig = &s
	}
}

// layoutSignature draws "name(int a, int b) → bool" above the caret line
// with the argument being typed highlighted.
func (e *CodeEditor) layoutSignature(gtx layout.Context, caret f32.Point) {
	s := e.sig
	type piece struct {
		s string
		c color.NRGBA
	}
	ps := []piece{{s.Name, theme.Fg}, {"(", theme.Fg3}}
	for i, p := range s.Params {
		if i > 0 {
			ps = append(ps, piece{", ", theme.Fg3})
		}
		c := theme.Fg3
		if i == s.Active || i == len(s.Params)-1 && s.Active >= i && strings.Contains(p, "...") {
			c = theme.Amber
		}
		ps = append(ps, piece{p, c})
	}
	ps = append(ps, piece{")", theme.Fg3})
	if s.Ret != "" {
		ps = append(ps, piece{" → " + s.Ret, theme.Fg4})
	}
	if s.Count > 1 {
		ps = append(ps, piece{"   " + strconv.Itoa(s.Index+1) + "/" + strconv.Itoa(s.Count), theme.Fg4})
	}
	pad := gtx.Dp(8)
	size := e.FontSize * 0.86
	m := op.Record(gtx.Ops)
	x, hgt := pad, 0
	lg := gtx
	lg.Constraints.Min = image.Point{}
	for _, p := range ps {
		st := op.Offset(image.Pt(x, gtx.Dp(4))).Push(gtx.Ops)
		d := theme.Label(lg, e.f.Shaper, e.f.Mono, size, p.c, p.s)
		st.Pop()
		x += d.Size.X
		hgt = max(hgt, d.Size.Y)
	}
	call := m.Stop()
	w, h := min(x+pad, e.viewW), hgt+gtx.Dp(8)
	bx := int(caret.X) - gtx.Dp(30)
	by := int(caret.Y) - e.lineH - h - gtx.Dp(2)
	if by < 0 {
		if e.comp != nil {
			return // the list is below the caret
		}
		by = int(caret.Y) + gtx.Dp(8)
	}
	bx = max(0, min(bx, e.viewW-w))

	m = op.Record(gtx.Ops)
	off := op.Offset(image.Pt(bx, by)).Push(gtx.Ops)
	box := image.Rect(0, 0, w, h)
	theme.FillRound(gtx, box.Add(image.Pt(0, gtx.Dp(3))), gtx.Dp(6), color.NRGBA{A: 0x50})
	theme.FillRound(gtx, box, gtx.Dp(5), theme.Bg3)
	theme.StrokeRound(gtx, box, gtx.Dp(5), 1, theme.Line2)
	cs := clip.Rect(box).Push(gtx.Ops)
	call.Add(gtx.Ops)
	cs.Pop()
	off.Pop()
	op.Defer(gtx.Ops, m.Stop())
}

func (e *CodeEditor) layoutCompletion(gtx layout.Context, caret f32.Point) {
	c := e.comp
	rowH := gtx.Dp(24)
	visible := min(len(c.items), 9)
	if c.sel < c.scroll {
		c.scroll = c.sel
	}
	if c.sel >= c.scroll+visible {
		c.scroll = c.sel - visible + 1
	}
	longest, longDetail := 0, 0
	for _, it := range c.items[c.scroll:min(len(c.items), c.scroll+visible)] {
		longest = max(longest, len([]rune(it.Label)))
		longDetail = max(longDetail, len([]rune(it.Detail)))
	}
	detailX := max(gtx.Dp(150), gtx.Dp(30)+int(float32(longest)*e.charW*0.93)+gtx.Dp(16))
	w := min(max(gtx.Dp(340), detailX+int(float32(longDetail)*e.charW*0.8)+gtx.Dp(16)), gtx.Dp(620))
	detailX = min(detailX, w-gtx.Dp(60))
	h := rowH*visible + gtx.Dp(8)
	x := int(caret.X) - int(e.charW*float32(e.caret-c.start)) - gtx.Dp(30)
	y := int(caret.Y) + gtx.Dp(8)
	if y+h > e.viewH && int(caret.Y)-e.lineH-h > 0 {
		y = int(caret.Y) - e.lineH - h
	}
	x = max(0, min(x, e.viewW-w))

	for {
		ev, ok := c.click.Update(gtx.Source)
		if !ok {
			break
		}
		if ev.Kind == gesture.KindClick {
			idx := c.scroll + (ev.Position.Y-gtx.Dp(4))/rowH
			if idx >= 0 && idx < len(c.items) {
				c.sel = idx
				e.acceptCompletion()
				return
			}
		}
	}

	m := op.Record(gtx.Ops)
	off := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
	box := image.Rect(0, 0, w, h)
	shadow := box.Add(image.Pt(0, gtx.Dp(4)))
	theme.FillRound(gtx, shadow, gtx.Dp(6), color.NRGBA{A: 0x60})
	theme.FillRound(gtx, box, gtx.Dp(5), theme.Bg3)
	theme.StrokeRound(gtx, box, gtx.Dp(5), 1, theme.Line2)
	cs := clip.Rect(box).Push(gtx.Ops)
	c.click.Add(gtx.Ops)
	pointer.CursorPointer.Add(gtx.Ops)
	for k := 0; k < visible; k++ {
		idx := c.scroll + k
		it := c.items[idx]
		ry := gtx.Dp(4) + k*rowH
		if idx == c.sel {
			theme.Fill(gtx, image.Rect(gtx.Dp(4), ry, w-gtx.Dp(4), ry+rowH), theme.RGB(0x33322e))
		}
		mark, tag := theme.Fg4, "w"
		switch it.Kind {
		case CompSnippet:
			mark, tag = theme.Amber, "s"
		case CompKeyword:
			mark, tag = theme.SynKeyword, "k"
		case CompVar:
			mark, tag = theme.Fg2, "v"
		case CompFunc, CompMethod:
			mark, tag = theme.RGB(0x8fb3d9), "f"
		case CompField:
			mark, tag = theme.RGB(0x9fc79a), "m"
		case CompType:
			mark, tag = theme.SynKeyword, "t"
		}
		theme.At(gtx, gtx.Dp(12), ry+(rowH-e.textH)/2, func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, e.f.Shaper, e.f.Mono, e.FontSize*0.8, mark, tag)
		})
		theme.At(gtx, gtx.Dp(30), ry+(rowH-e.textH)/2, func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, e.f.Shaper, e.f.Mono, e.FontSize*0.93, theme.Fg, it.Label)
		})
		if it.Detail != "" {
			theme.At(gtx, detailX, ry+(rowH-e.textH)/2+gtx.Dp(1), func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Max.X = max(0, w-detailX-gtx.Dp(10))
				return theme.Label(gtx, e.f.Shaper, e.f.UI, e.FontSize*0.78, theme.Fg3, it.Detail)
			})
		}
	}
	cs.Pop()
	off.Pop()
	op.Defer(gtx.Ops, m.Stop())
}

// plainWordItems: completion for languages without the C++ analysis —
// the language's keywords and the words already in the document.
func (e *CodeEditor) plainWordItems(prefix string) []CompItem {
	if prefix == "" {
		return nil
	}
	items := e.snippetItems(prefix)
	seen := map[string]bool{prefix: true}
	for _, it := range items {
		seen[it.Label] = true
	}
	L := e.Language()
	var kw []string
	for w := range L.keywords {
		kw = append(kw, w)
	}
	for w := range L.types {
		kw = append(kw, w)
	}
	sort.Strings(kw)
	for _, w := range e.docWords() {
		if !seen[w] && strings.HasPrefix(w, prefix) {
			seen[w] = true
			items = append(items, CompItem{Label: w, Kind: CompWord})
		}
	}
	for _, w := range kw {
		if !seen[w] && strings.HasPrefix(w, prefix) {
			seen[w] = true
			items = append(items, CompItem{Label: w, Kind: CompKeyword})
		}
	}
	return items
}

// snippetItems: the snippets for this file's language starting with prefix.
func (e *CodeEditor) snippetItems(prefix string) []CompItem {
	if e.Snippets == nil {
		return nil
	}
	id := e.Language().ID()
	// where the caret is (in a class, in a function ...), for the snippets
	// that belong to one place: "main" among a class's members is the method
	kind := ""
	if r := e.senseResult(); r != nil {
		kind = r.ScopeKind(e.caret - len([]rune(prefix)))
	}
	var items []CompItem
	for _, s := range e.Snippets() {
		if strings.HasPrefix(s.Prefix, prefix) && s.ForLang(id) && s.ForScope(kind) {
			items = append(items, CompItem{Label: s.Prefix, Detail: s.Description, Body: s.Body, Kind: CompSnippet})
		}
	}
	return items
}
