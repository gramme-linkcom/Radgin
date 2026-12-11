package editor

import (
	"image"
	"image/color"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/gesture"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"radgin/core"
	"radgin/cxx"
	"radgin/sense"
	"radgin/theme"
)

type diagLine struct {
	line, col int // 0-based
	sev, msg  string
}

// toolMarks are the marks of one external checker.
type toolMarks struct {
	key   string
	marks []diagLine
}

type snipField struct {
	name       string
	start, end int
}

type snipSession struct {
	fields []snipField
	order  []string
	active int
	final  int // -1 if none
}

const (
	CompSnippet = iota
	CompKeyword
	CompWord
	CompVar
	CompFunc
	CompField
	CompMethod
	CompType
)

type CompItem struct {
	Label, Detail, Body string
	Kind                int
}

type completion struct {
	items  []CompItem
	sel    int
	start  int
	scroll int
	click  gesture.Click
}

// snapshot is one undo step: the replacements it made, in order, and where
// the caret was before them. Only the changed text is kept, so undo costs
// little memory even in a large file.
type snapshot struct {
	steps         []undoStep
	caret, anchor int
}

type undoStep struct {
	start      int     // rune offset
	old, new   []piece // the text replaced and what replaced it, as pieces of the buffer (no copies)
	oldN, newN int     // their lengths in runes
}

// CodeEditor is a custom-drawn monospace editor with a breakpoint gutter.
type CodeEditor struct {
	Buf           Buffer
	caret, anchor int
	wantCol       int
	scrollY       float64
	scrollX       float32
	sbar          scrollbar // the vertical scrollbar on the right
	mm            minimap   // minimap.go
	// Minimap shows the whole file in miniature at the right
	Minimap bool
	// Wrap draws long lines on several rows (wrap.go)
	Wrap bool
	// LiveMD draws a Markdown file formatted, but for the caret's line (livemd.go)
	LiveMD   bool
	wrapCols int
	wrap     wrapCache
	brkBuf   []int
	drawBrk  []int
	menu     editMenu // the right-click menu

	f        *theme.Fonts
	FontSize unit.Sp
	metricPx int
	charW    float32
	lineH    int
	textH    int

	bps       map[int]bool // 0-based line
	debugLine int          // 0-based, -1 none
	diags     []diagLine
	tools     []toolMarks // external checkers' marks, below the compiler's

	composition key.Range
	click       gesture.Click
	drag        gesture.Drag
	scroll      gesture.Scroll
	dragging    bool
	blinkStart  time.Time
	focused     bool
	wantFocus   bool

	lexVer     int
	lexInc     bool // lineStates follow the edits since lexVer; lexFrom..lexTo need lexing
	lexFrom    int
	lexTo      int
	lineStates []uint8
	lexLine    []rune // scratch for ensureLex
	spansBuf   []span
	colsBuf    []int

	comp      *completion
	compSeq   int // bumped whenever the list closes or refreshes; stale remote answers are dropped
	identsVer int
	idents    []cxx.Item

	// parameter hint for the call the caret is in
	sig       *cxx.Sig
	sigVer    int
	sigCaret  int
	sigHidden bool // Esc hides it until the caret moves

	hov       hoverState
	snip      *snipSession
	mirroring bool

	undo, redo []snapshot
	replaying  bool // applying an undo or redo: not recorded
	lastKind   string
	lastTime   time.Time

	scrollCaret bool
	centerLine  int

	imeSnip  key.Snippet
	imeSel   key.Range
	imeCaret key.Caret

	viewW, viewH int
	gutterW      int
	textX        int

	srch searchState

	wordsVer  int
	wordsLine int
	wordsAt   time.Time
	words     []string

	Snippets     func() []core.Snippet
	OnChange     func()
	OnBreakpoint func(line1 int, on bool)
	// OnEscape runs on Esc outside a snippet session.
	OnEscape func()
	// Remote, when set, asks a language server for completions at the
	// 0-based line and rune column; done runs on the UI goroutine.
	Remote func(text string, line, col int, done func([]CompItem))
	// RemoteHover, when set, asks a language server about the name under the
	// mouse (0-based line, rune column); done gets nil when it has nothing.
	RemoteHover func(text string, line, col int, done func(*cxx.Hover))
	// Definition, when set, goes to where the name at the 0-based line and
	// rune column is defined (F12, Ctrl+click, the right-click menu).
	Definition func(text string, line, col int)
	// NoBreakpoints turns off the gutter's breakpoint toggling.
	NoBreakpoints bool
	// Fit: the editor is as tall as its text (notebook cells); it never
	// scrolls vertically, so the wheel reaches the list around it
	Fit bool
	// OnKey sees key presses first; returning true keeps them from the editor
	OnKey func(gtx layout.Context, k key.Event) bool
	// GitMarks colours the gutter by line: a added, m changed, d deleted below
	GitMarks map[int]byte
	syms     []Symbol // the outline (outline.go), for symVer
	symVer   int
	extra    []sel // more carets (multi.go)
	inMulti  bool
	// Lang colours the text; nil means C++. Completion from the code
	// analysis, hover and argument hints are for C and C++ only; the other
	// languages sense knows get its completion and lint.
	Lang *LangDef
	// NoLint, when it returns true, turns the lint off (the setting).
	NoLint func() bool
	// LintSyntaxOnly keeps only the errors in the text itself (brackets,
	// strings): a notebook cell uses names from the other cells.
	LintSyntaxOnly bool

	sense    *sense.Result // the analysis of the text at senseVer
	senseVer int
	senseSp  *sense.Spec
	lint     []diagLine // what the lint found in the text at lintVer
	lintVer  int
	lintSeen int // the version the wait below is for
	lintAt   time.Time
	// an external checker reports unused and undefined names (Ruff ...):
	// the lint keeps only its errors
	namesChecked bool
}

func NewCodeEditor(f *theme.Fonts) *CodeEditor {
	e := &CodeEditor{f: f, FontSize: 15, bps: map[int]bool{}, debugLine: -1, wantCol: -1, centerLine: -1, lintVer: -1,
		composition: key.Range{Start: -1, End: -1}}
	e.Buf.setText("")
	return e
}

// ---------------------------------------------------------------- public API

func (e *CodeEditor) Text() string { return e.Buf.String() }

// SetText replaces the document; "$0" in s marks the caret position.
func (e *CodeEditor) SetText(s string) {
	cur := strings.Index(s, "$0")
	if cur >= 0 {
		s = s[:cur] + s[cur+2:]
	}
	e.setText(s, cur)
}

// SetFileText replaces the document with a file's contents, as is.
func (e *CodeEditor) SetFileText(s string) { e.setText(s, -1) }

// SetFileBytes is SetFileText for UTF-8 bytes, which the editor keeps (no copy).
func (e *CodeEditor) SetFileBytes(p []byte) {
	e.Buf.setBytes(p)
	e.caret = 0
	e.resetDoc()
}

func (e *CodeEditor) setText(s string, cur int) {
	e.Buf.setText(s)
	if cur >= 0 {
		e.caret = len([]rune(s[:cur]))
	} else {
		e.caret = 0
	}
	e.resetDoc()
}

// setBuffer makes b (prepared elsewhere) the document.
func (e *CodeEditor) SetBuffer(b *Buffer) {
	e.Buf = *b
	e.caret = 0
	e.resetDoc()
}

func (e *CodeEditor) resetDoc() {
	e.lexInc = false
	e.anchor = e.caret
	e.bps = map[int]bool{}
	e.diags, e.tools = nil, nil
	e.lint, e.sense, e.lintVer = nil, nil, -1
	e.debugLine = -1
	e.undo, e.redo = nil, nil
	e.snip, e.comp = nil, nil
	e.scrollY, e.scrollX = 0, 0
	e.scrollCaret = true
}

func (e *CodeEditor) Focus() { e.wantFocus = true }

func (e *CodeEditor) Breakpoints() []int {
	out := []int{}
	for l := range e.bps {
		if l < e.Buf.lineCount() {
			out = append(out, l+1)
		}
	}
	sort.Ints(out)
	return out
}

func (e *CodeEditor) SetBreakpoints(lines []int) {
	e.bps = map[int]bool{}
	for _, l := range lines {
		if l >= 1 && l <= e.Buf.lineCount() {
			e.bps[l-1] = true
		}
	}
}

func (e *CodeEditor) ToggleBreakpointAtCaret() { e.toggleBP(e.Buf.lineOf(e.caret)) }

func (e *CodeEditor) toggleBP(line int) {
	if e.NoBreakpoints {
		return
	}
	on := !e.bps[line]
	if on {
		e.bps[line] = true
	} else {
		delete(e.bps, line)
	}
	if e.OnBreakpoint != nil {
		e.OnBreakpoint(line+1, on)
	}
}

// SetDebugLine highlights a 1-based line (0 clears) and scrolls it into view.
func (e *CodeEditor) SetDebugLine(l int) {
	e.debugLine = l - 1
	if l > 0 {
		e.centerLine = l - 1
	}
}

func (e *CodeEditor) SetDiagnostics(ds []core.Diagnostic) {
	e.diags = e.diags[:0]
	for _, d := range ds {
		if d.Severity == "info" {
			continue
		}
		e.diags = append(e.diags, diagLine{line: d.Line - 1, col: max(d.Col-1, 0), sev: d.Severity, msg: d.Message})
	}
	if len(e.diags) > 0 {
		e.centerLine = e.diags[0].line
	}
}

// SetLiveDiagnostics replaces the marks without scrolling to them (for
// errors reported while typing).
func (e *CodeEditor) SetLiveDiagnostics(ds []core.Diagnostic) {
	keep := e.centerLine
	e.SetDiagnostics(ds)
	e.centerLine = keep
}

// SetToolDiagnostics replaces the marks of one external checker (key)
// without scrolling to them; name goes before each message.
func (e *CodeEditor) SetToolDiagnostics(key, name string, ds []core.Diagnostic) {
	var ms []diagLine
	for _, d := range ds {
		if d.Severity != "info" {
			ms = append(ms, diagLine{line: d.Line - 1, col: max(d.Col-1, 0), sev: d.Severity, msg: name + ": " + d.Message})
		}
	}
	for i := range e.tools {
		if e.tools[i].key == key {
			if len(ms) == 0 {
				e.tools = append(e.tools[:i], e.tools[i+1:]...)
			} else {
				e.tools[i].marks = ms
			}
			return
		}
	}
	if len(ms) > 0 {
		e.tools = append(e.tools, toolMarks{key: key, marks: ms})
	}
}

// ClearToolDiagnostics removes every external checker's marks.
func (e *CodeEditor) ClearToolDiagnostics() { e.tools = nil }

// SetNamesChecked says that an external checker reports unused and
// undefined names for this file, so the built-in warnings step aside.
func (e *CodeEditor) SetNamesChecked(on bool) {
	if e.namesChecked != on {
		e.namesChecked = on
		e.lintVer = -1 // filter the marks again
	}
}

// moveToolMarks follows an edit of lines l0..l1 (delta lines more after it):
// the checkers' marks on the lines it touched go (they may no longer apply
// until the next check), the ones below move. above: whole lines were put
// in front of l0, which itself is untouched.
func (e *CodeEditor) moveToolMarks(l0, l1, delta int, above bool) {
	for i := range e.tools {
		ms := e.tools[i].marks[:0]
		for _, d := range e.tools[i].marks {
			switch {
			case above && d.line >= l0, d.line > l1:
				d.line += delta
			case d.line >= l0:
				continue
			}
			ms = append(ms, d)
		}
		e.tools[i].marks = ms
	}
}

// CaretPos returns 1-based line and column.
func (e *CodeEditor) CaretPos() (int, int) {
	l := e.Buf.lineOf(e.caret)
	return l + 1, e.caret - e.Buf.lineStart(l) + 1
}

// DiagAtCaret returns the first problem on the caret line (an error before
// a warning), and whether it is an error: the compiler's, else the external
// checkers', else the lint's.
func (e *CodeEditor) DiagAtCaret() (msg string, isErr bool) {
	l := e.Buf.lineOf(e.caret)
	for _, layer := range e.markLayers() {
		for _, ds := range layer {
			for _, d := range ds {
				if d.line == l && (msg == "" || d.sev == "error" && !isErr) {
					msg, isErr = d.msg, d.sev == "error"
				}
			}
		}
		if msg != "" {
			return msg, isErr
		}
	}
	return "", false
}

// markLayers: the marks by precedence; on a line, a higher layer's mark
// hides the lower ones.
func (e *CodeEditor) markLayers() [3][][]diagLine {
	var tools [][]diagLine
	for _, t := range e.tools {
		tools = append(tools, t.marks)
	}
	return [3][][]diagLine{{e.diags}, tools, {e.lint}}
}

// ---------------------------------------------------------------- layout

func (e *CodeEditor) ensureMetrics(gtx layout.Context) {
	px := gtx.Sp(e.FontSize)
	if px == e.metricPx {
		return
	}
	e.metricPx = px
	m := op.Record(gtx.Ops)
	g := gtx
	g.Constraints = layout.Constraints{Max: image.Pt(1<<20, 1<<20)}
	d := theme.Label(g, e.f.Shaper, e.f.Mono, e.FontSize, theme.Fg, "0000000000")
	m.Stop()
	e.charW = float32(d.Size.X) / 10
	e.textH = d.Size.Y
	e.lineH = int(float32(px) * 1.62)
}

// lexEdited keeps the line states in step with an edit of lines l0..l1
// (now l0..l1+delta), so only those lines and the ones whose state they
// change are lexed again.
func (e *CodeEditor) lexEdited(v0, n0, l0, l1, delta int) {
	if !(e.lexVer == v0 || e.lexInc) || len(e.lineStates) != n0 {
		e.lexInc = false
		return
	}
	n := l1 - l0 + delta // new lines after l0
	e.lineStates = slices.Replace(e.lineStates, l0+1, l1+1, make([]uint8, n)...)
	if e.lexInc {
		to := e.lexTo
		if to > l1 {
			to += delta
		} else if to > l0+n {
			to = l0 + n
		}
		e.lexFrom, e.lexTo = min(e.lexFrom, l0), max(to, l0+n)
	} else {
		e.lexFrom, e.lexTo = l0, l0+n
	}
	e.lexInc = true
}

func (e *CodeEditor) ensureLex(upto int) {
	if e.Language() == LangPlain { // nothing spans lines: no states to keep
		e.lineStates, e.lexVer, e.lexInc = nil, e.Buf.Version, false
		return
	}
	if e.lexVer == e.Buf.Version && len(e.lineStates) >= e.Buf.lineCount() {
		return
	}
	n := e.Buf.lineCount()
	L := e.Language()
	if e.lexInc && len(e.lineStates) == n && e.lexFrom < n {
		// after an edit: from its first line on, until the states agree again
		i, st := e.lexFrom, e.lineStates[e.lexFrom]
		line := e.lexLine
		for {
			line = e.Buf.lineInto(i, line)
			if st != lsNormal || mayOpen(L, line) {
				_, st = e.lexAny(line, st)
			}
			i++
			if i >= n || i > e.lexTo && e.lineStates[i] == st {
				break
			}
			e.lineStates[i] = st
		}
		e.lexLine = line[:0]
		e.lexVer, e.lexInc = e.Buf.Version, false
		return
	}
	e.lexInc = false
	e.lexVer = e.Buf.Version
	if cap(e.lineStates) < n {
		e.lineStates = make([]uint8, n, n+n/8+64)
	}
	e.lineStates = e.lineStates[:n]
	st := lsNormal
	line := e.lexLine
	for i := 0; i < n; i++ {
		e.lineStates[i] = st
		// only lines that open something multi-line can change the state
		line = e.Buf.lineInto(i, line)
		if st != lsNormal || mayOpen(L, line) {
			_, st = e.lexAny(line, st)
		}
	}
	e.lexLine = line[:0]
}

func (e *CodeEditor) Language() *LangDef {
	if e.Lang == nil {
		return LangCpp
	}
	return e.Lang
}

// isCxx: the built-in C++ analysis applies.
func (e *CodeEditor) isCxx() bool { return e.Language().cxx }

// analyze: completion from the code, hover and argument hints. They read the
// whole text, so very large files go without them.
func (e *CodeEditor) analyze() bool { return e.isCxx() && e.Buf.Len() <= 1<<20 }

func (e *CodeEditor) lexAny(line []rune, st uint8) ([]span, uint8) {
	L := e.Language()
	if L.cxx {
		spans, in := lexLine(line, st == lsBlock, e.spansBuf[:0])
		if in {
			return spans, lsBlock
		}
		return spans, lsNormal
	}
	return lexLang(L, line, st, e.spansBuf[:0])
}

// mayOpen: the line may start a comment, string or fence that goes on
// past its end.
func mayOpen(L *LangDef, line []rune) bool {
	s := string(line)
	switch {
	case L.cxx:
		return strings.Contains(s, "/*")
	case L.markdown:
		t := strings.TrimLeft(s, " \t")
		return strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~")
	}
	return L.blockStart != "" && strings.Contains(strings.ToLower(s), strings.ToLower(L.blockStart)) ||
		L.triple && (strings.Contains(s, `"""`) || strings.Contains(s, "'''")) ||
		L.multiQuote != 0 && strings.ContainsRune(s, L.multiQuote)
}

func (e *CodeEditor) bracketMatch() (int, int) {
	open, close := "([{", ")]}"
	try := func(off int) (int, int, bool) {
		r := e.at(off)
		if i := strings.IndexRune(open, r); i >= 0 && r != 0 {
			d := 0
			for j := off; j < e.Buf.Len() && j < off+20000; j++ {
				switch e.at(j) {
				case rune(open[i]):
					d++
				case rune(close[i]):
					d--
					if d == 0 {
						return off, j, true
					}
				}
			}
		}
		if i := strings.IndexRune(close, r); i >= 0 && r != 0 {
			d := 0
			for j := off; j >= 0 && j > off-20000; j-- {
				switch e.at(j) {
				case rune(close[i]):
					d++
				case rune(open[i]):
					d--
					if d == 0 {
						return j, off, true
					}
				}
			}
		}
		return 0, 0, false
	}
	if a, b, ok := try(e.caret - 1); ok {
		return a, b
	}
	if a, b, ok := try(e.caret); ok {
		return a, b
	}
	return -1, -1
}

func (e *CodeEditor) Layout(gtx layout.Context) layout.Dimensions {
	e.ensureMetrics(gtx)
	size := gtx.Constraints.Max
	e.viewW, e.viewH = size.X, size.Y
	e.update(gtx)
	e.updateLint(gtx)
	if e.blinkStart.IsZero() || gtx.Now.Before(e.blinkStart) {
		e.blinkStart = gtx.Now
	}

	n := e.Buf.lineCount()
	digits := max(3, len(strconv.Itoa(n)))
	bpW := gtx.Dp(18)
	e.gutterW = bpW + int(float32(digits)*e.charW) + gtx.Dp(14)
	e.textX = e.gutterW + gtx.Dp(10)
	e.wrapCols = 0
	if e.Wrap {
		avail := float32(e.viewW - e.textX - e.minimapW(gtx) - gtx.Dp(16))
		e.wrapCols = max(8, int(avail/e.charW))
		e.scrollX = 0
	}
	wrap := e.wrapping()
	liveOn := e.liveMD()

	// scrolling
	total := float64(e.totalRows()*e.lineH + e.padTop())
	maxScroll := max(0, total-float64(e.viewH)+float64(e.lineH)*4)
	if e.Fit {
		maxScroll = 0
	}
	cl := e.Buf.lineOf(e.caret)
	if e.centerLine >= 0 {
		cr := e.lineRow(e.centerLine)
		target := float64(cr*e.lineH) - float64(e.viewH)/2 + float64(e.lineH)
		top, bottom := float64(cr*e.lineH), float64((cr+1)*e.lineH+e.padTop())
		if top < e.scrollY || bottom > e.scrollY+float64(e.viewH) {
			e.scrollY = target
		}
		e.centerLine = -1
	} else if e.scrollCaret {
		crow, _ := e.visRow(e.caret)
		top := float64(crow*e.lineH + e.padTop())
		bottom := top + float64(e.lineH)
		margin := float64(e.lineH * 2)
		if top-margin < e.scrollY {
			e.scrollY = top - margin
		}
		if bottom+margin > e.scrollY+float64(e.viewH) {
			e.scrollY = bottom + margin - float64(e.viewH)
		}
		line := e.Buf.line(cl)
		cx := float32(colOf(line, e.caret-e.Buf.lineStart(cl))) * e.charW
		avail := float32(e.viewW - e.textX - e.minimapW(gtx))
		if wrap {
			// nothing to scroll sideways
		} else if cx-e.scrollX < 0 {
			e.scrollX = max(0, cx-e.charW*8)
		} else if cx-e.scrollX > avail-e.charW*3 {
			e.scrollX = cx - avail + e.charW*8
		}
	}
	e.scrollCaret = false
	e.scrollY = min(max(e.scrollY, 0), maxScroll)

	// popped before the scrollbar: its presses must not also reach the
	// editor (an outer area gets the events of the areas inside it)
	area := clip.Rect{Max: size}.Push(gtx.Ops)
	theme.Fill(gtx, image.Rectangle{Max: size}, theme.Bg1)

	event.Op(gtx.Ops, e)
	key.InputHintOp{Tag: e, Hint: key.HintAny}.Add(gtx.Ops)
	e.click.Add(gtx.Ops)
	e.drag.Add(gtx.Ops)
	e.scroll.Add(gtx.Ops)
	{
		st := clip.Rect{Min: image.Pt(e.gutterW, 0), Max: size}.Push(gtx.Ops)
		pointer.CursorText.Add(gtx.Ops)
		st.Pop()
		st = clip.Rect{Max: image.Pt(e.gutterW, size.Y)}.Push(gtx.Ops)
		pointer.CursorPointer.Add(gtx.Ops)
		st.Pop()
	}

	first := e.lineOfRow(int(e.scrollY)/e.lineH - 1)
	last := min(n-1, e.lineOfRow(int(e.scrollY+float64(e.viewH))/e.lineH+1))
	e.ensureLex(last)
	selA, selB := e.Selection()
	bmA, bmB := e.bracketMatch()
	found, qn := e.matches(), len(e.srch.query)
	lineY := func(i int) int { return e.lineRow(i)*e.lineH + e.padTop() - int(e.scrollY) }
	textOff := (e.lineH - e.textH) / 2
	// the height of a Latin run's line: Japanese (from
	// another face) is centred on it
	refH := 0
	{
		g := gtx
		g.Constraints.Max.X = 1 << 20
		m := op.Record(g.Ops)
		d := theme.Label(g, e.f.Shaper, e.f.Mono, e.FontSize, theme.Fg, "Mg")
		m.Stop()
		refH = d.Size.Y
	}

	// one mark per line: the compiler's, else the external checkers', else
	// the lint's; within a layer an error before a warning
	diagByLine := map[int]diagLine{}
	for _, layer := range e.markLayers() {
		add := map[int]diagLine{}
		for _, ds := range layer {
			for _, d := range ds {
				if d.line < first || d.line > last {
					continue
				}
				if _, ok := diagByLine[d.line]; ok {
					continue
				}
				if old, ok := add[d.line]; !ok || (old.sev != "error" && d.sev == "error") {
					add[d.line] = d
				}
			}
		}
		for l, d := range add {
			diagByLine[l] = d
		}
	}

	var caretPos f32.Point
	for i := first; i <= last; i++ {
		y := lineY(i)
		line := e.Buf.line(i)
		ls := e.Buf.lineStart(i)
		le := e.Buf.lineEnd(i)
		// columns per rune
		if cap(e.colsBuf) < len(line)+1 {
			e.colsBuf = make([]int, len(line)+1)
		}
		cols := e.colsBuf[:len(line)+1]
		c := 0
		for k, r := range line {
			cols[k] = c
			c += runeCols(r, c)
		}
		cols[len(line)] = c
		// the line's rows: brk[k] is the column row k starts at
		brk := append(e.drawBrk[:0], e.brks(line)...)
		e.drawBrk = brk
		rowsN := len(brk)
		h := rowsN * e.lineH
		pt := func(col int) (int, int) {
			k := sort.SearchInts(brk, col+1) - 1
			return e.textX + int(float32(col-brk[k])*e.charW-e.scrollX), y + k*e.lineH
		}
		// fillCols fills columns [a, b) on each row they cross
		fillCols := func(a, b, top, bot int, c color.NRGBA) {
			for k := range rowsN {
				s, t := max(a, brk[k]), b
				if k+1 < rowsN {
					t = min(b, brk[k+1])
				}
				if s >= t {
					continue
				}
				yy := y + k*e.lineH
				x0 := e.textX + int(float32(s-brk[k])*e.charW-e.scrollX)
				x1 := e.textX + int(float32(t-brk[k])*e.charW-e.scrollX)
				theme.Fill(gtx, image.Rect(x0, yy+top, x1, yy+e.lineH-bot), c)
			}
		}

		rowRect := image.Rect(0, y, size.X, y+h)
		switch {
		case i == e.debugLine:
			theme.Fill(gtx, rowRect, theme.Alpha(theme.Amber, 0x26))
			theme.Fill(gtx, image.Rect(e.gutterW, y, e.gutterW+gtx.Dp(2), y+h), theme.Amber)
		case i == cl && !e.hasSel():
			theme.Fill(gtx, rowRect, color.NRGBA{R: 255, G: 255, B: 255, A: 6})
		}

		// gutter: breakpoint, line number, diagnostic mark
		if e.bps[i] {
			r := float32(gtx.Dp(4))
			cx, cy := float32(bpW)/2+float32(gtx.Dp(2)), float32(y)+float32(e.lineH)/2
			paint.FillShape(gtx.Ops, theme.Alpha(theme.BP, 0x40), clip.Ellipse(image.Rect(int(cx-r-2), int(cy-r-2), int(cx+r+2), int(cy+r+2))).Op(gtx.Ops))
			paint.FillShape(gtx.Ops, theme.BP, clip.Ellipse(image.Rect(int(cx-r), int(cy-r), int(cx+r), int(cy+r))).Op(gtx.Ops))
		}
		if i == e.debugLine {
			cx, cy := float32(bpW)/2+float32(gtx.Dp(2)), float32(y)+float32(e.lineH)/2
			s := float32(gtx.Dp(5))
			theme.FillPath(gtx, theme.Amber, func(p *clip.Path) {
				p.MoveTo(f32.Pt(cx-s*0.7, cy-s))
				p.LineTo(f32.Pt(cx+s*0.9, cy))
				p.LineTo(f32.Pt(cx-s*0.7, cy+s))
			})
		}
		if m, ok := e.GitMarks[i]; ok {
			gx := e.gutterW - gtx.Dp(1) // between the numbers and the text, as in VS Code
			switch m {
			case 'a':
				theme.Fill(gtx, image.Rect(gx, y, gx+gtx.Dp(3), y+h), theme.RGB(0x587c0c))
			case 'm':
				theme.Fill(gtx, image.Rect(gx, y, gx+gtx.Dp(3), y+h), theme.RGB(0x1b81a8))
			case 'd':
				theme.Fill(gtx, image.Rect(gx, y+e.lineH-gtx.Dp(2), gx+gtx.Dp(8), y+e.lineH+gtx.Dp(2)), theme.RGB(0x94151b))
			}
		}
		num := strconv.Itoa(i + 1)
		numCol := theme.Fg4
		if i == cl {
			numCol = theme.Fg2
		}
		if d, ok := diagByLine[i]; ok {
			mc := theme.WA
			if d.sev != "error" {
				mc = theme.TLE
			}
			numCol = mc
			theme.Fill(gtx, image.Rect(e.gutterW-gtx.Dp(3), y+gtx.Dp(3), e.gutterW-gtx.Dp(1), y+e.lineH-gtx.Dp(3)), mc)
		}
		nx := bpW + int(float32(digits-len(num))*e.charW)
		theme.At(gtx, nx, y+textOff, func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, e.f.Shaper, e.f.Mono, e.FontSize*0.86, numCol, num)
		})

		// text area
		st := clip.Rect{Min: image.Pt(e.gutterW+gtx.Dp(2), 0), Max: size}.Push(gtx.Ops)
		for k := sort.SearchInts(found, ls-qn+1); k < len(found) && found[k] <= le; k++ {
			a, b := max(found[k], ls)-ls, min(found[k]+qn, le)-ls
			if a < b {
				fillCols(cols[a], cols[b], gtx.Dp(2), gtx.Dp(2), theme.Alpha(theme.Amber, 0x38))
			}
		}
		if selA < selB && selA <= le && selB >= ls {
			a, b := max(selA, ls)-ls, min(selB, le)-ls
			selCol := theme.RGB(0x35342f)
			fillCols(cols[a], cols[b], 0, 0, selCol)
			if selB > le {
				x, yy := pt(cols[b])
				theme.Fill(gtx, image.Rect(x, yy, x+int(e.charW*0.6), yy+e.lineH), selCol)
			}
			if qn > 0 && selB-selA == qn && selA >= ls && selB <= le {
				x0, y0 := pt(cols[a])
				x1, y1 := pt(cols[b])
				if k := sort.SearchInts(found, selA); k < len(found) && found[k] == selA && y0 == y1 {
					theme.StrokeRound(gtx, image.Rect(x0, y0+gtx.Dp(1), x1, y0+e.lineH-gtx.Dp(1)), gtx.Dp(2), 1, theme.Amber)
				}
			}
		}
		// a box around columns [a, b) when they are on one row
		box := func(a, b int, c color.NRGBA) {
			x0, y0 := pt(a)
			x1 := x0 + int(float32(b-a)*e.charW)
			theme.StrokeRound(gtx, image.Rect(x0-1, y0+1, x1+1, y0+e.lineH-1), gtx.Dp(2), 1, c)
		}
		if e.snip != nil {
			for _, f := range e.snip.fields {
				if f.start >= ls && f.end <= le {
					box(cols[f.start-ls], cols[f.end-ls], theme.Alpha(theme.Amber, 0x70))
				}
			}
		}
		for _, bm := range []int{bmA, bmB} {
			if bm >= ls && bm < le {
				k := bm - ls
				box(cols[k], cols[k+1], theme.Fg3)
			}
		}
		lst := lsNormal
		if i < len(e.lineStates) {
			lst = e.lineStates[i]
		}
		spans, _ := e.lexAny(line, lst)
		if liveOn && i != cl && !(selA < selB && selA <= le && selB >= ls) {
			// formatted, unless something on it is marked by column
			plain := true
			if k := sort.SearchInts(found, ls-qn+1); qn > 0 && k < len(found) && found[k] <= le {
				plain = false
			}
			for _, s := range e.extra {
				if max(s.caret, s.anchor) >= ls && min(s.caret, s.anchor) <= le {
					plain = false
				}
			}
			w := 0
			if wrap {
				w = int(float32(e.wrapCols) * e.charW)
			}
			if plain && e.drawLiveMD(gtx, line, lst, y, h, w) {
				spans = nil
			}
		}
		e.spansBuf = spans
		for _, sp := range spans {
			if sp.kind == tkSpace {
				continue
			}
			col := sp.kind.color()
			for j := sp.start; j < sp.end; {
				if line[j] == '\t' {
					j++
					continue
				}
				k := j + 1
				if !isWide(line[j]) {
					// a run of narrow runes, cut where a row ends
					end := 1 << 30
					if r := sort.SearchInts(brk, cols[j]+1); r < rowsN {
						end = brk[r]
					}
					for k < sp.end && !isWide(line[k]) && line[k] != '\t' && cols[k] < end {
						k++
					}
				}
				x, y := pt(cols[j])
				if x > size.X {
					if wrap {
						j = k
						continue
					}
					break
				}
				if x+int(float32(cols[k]-cols[j])*e.charW) >= e.gutterW {
					seg := string(line[j:k])
					if isWide(line[j]) {
						// a wide glyph is narrower than its two cells:
						// centre it, so Japanese reads evenly spaced
						g := gtx
						g.Constraints.Max.X = 1 << 20
						m := op.Record(g.Ops)
						d := theme.Label(g, e.f.Shaper, e.f.Mono, e.FontSize, col, seg)
						call := m.Stop()
						cell := int(float32(cols[k]-cols[j]) * e.charW)
						if d.Size.X > 0 && d.Size.X < cell*94/100 {
							// two cells of a Latin code font are wider than
							// a kanji: draw it a little larger to fill them
							// (as HackGen does)
							s := min(float32(cell)*0.96/float32(d.Size.X), 1.06)
							m := op.Record(g.Ops)
							d = theme.Label(g, e.f.Shaper, e.f.Mono, e.FontSize*unit.Sp(s), col, seg)
							call = m.Stop()
						}
						// centred on the Latin text's line: a Japanese face's
						// em box stands higher above the baseline than Latin
						// capitals do, so on the same baseline it seems to float
						dy := (refH - d.Size.Y) / 2
						dx := max(0, (cell-d.Size.X)/2)
						if strings.ContainsRune("「『（［｛〈《【〔“‘", line[j]) {
							dx = max(0, cell-d.Size.X) // opening marks hug the text after them
						} else if strings.ContainsRune("」』）］｝〉》】〕”’、。，．：；！？", line[j]) {
							dx = 0 // closing marks and punctuation hug the text before them
						}
						st := op.Offset(image.Pt(x+dx, y+textOff+dy)).Push(gtx.Ops)
						call.Add(gtx.Ops)
						st.Pop()
						j = k
						continue
					}
					theme.At(gtx, x, y+textOff, func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Max.X = 1 << 20
						return theme.Label(gtx, e.f.Shaper, e.f.Mono, e.FontSize, col, seg)
					})
				}
				j = k
			}
		}
		if d, ok := diagByLine[i]; ok {
			from := min(d.col, len(line))
			to := len([]rune(strings.TrimRight(string(line), " \t")))
			if to <= from {
				from, to = 0, len(line)
			}
			mc := theme.WA
			if d.sev != "error" {
				mc = theme.TLE
			}
			ca, cb := cols[from], max(cols[max(from, to)], cols[from]+1)
			amp := float32(gtx.Dp(1)) * 1.3
			for k := range rowsN {
				s, t := max(ca, brk[k]), cb
				if k+1 < rowsN {
					t = min(cb, brk[k+1])
				}
				if s >= t {
					continue
				}
				x0 := float32(e.textX) + float32(s-brk[k])*e.charW - e.scrollX
				x1 := float32(e.textX) + float32(t-brk[k])*e.charW - e.scrollX
				by := float32(y + k*e.lineH + e.lineH - gtx.Dp(4))
				theme.StrokePath(gtx, mc, float32(gtx.Dp(1)), func(p *clip.Path) {
					p.MoveTo(f32.Pt(x0, by))
					up := true
					for x := x0; x < x1; x += amp * 2 {
						yy := by - amp
						if !up {
							yy = by + amp
						}
						p.LineTo(f32.Pt(min(x+amp*2, x1), yy))
						up = !up
					}
				})
			}
		}
		if e.composition.Start >= 0 {
			a, b := max(e.composition.Start, ls), min(e.composition.End, le)
			if a < b {
				fillCols(cols[a-ls], cols[b-ls], e.lineH-gtx.Dp(3), gtx.Dp(2), theme.Fg)
			}
		}
		caretBar := func(col int) (int, int) {
			cx, cy := pt(col)
			theme.Fill(gtx, image.Rect(cx, cy+gtx.Dp(3), cx+gtx.Dp(2), cy+e.lineH-gtx.Dp(3)), theme.Amber)
			return cx, cy
		}
		for _, s := range e.extra {
			sa, sb := min(s.caret, s.anchor), max(s.caret, s.anchor)
			if sa < sb && sa <= le && sb >= ls {
				fillCols(cols[max(sa, ls)-ls], cols[min(sb, le)-ls], 0, 0, theme.Alpha(theme.Amber, 0x30))
			}
			if s.caret >= ls && s.caret <= le && e.focused {
				caretBar(cols[s.caret-ls])
			}
		}
		if i == cl {
			cx, cy := pt(cols[e.caret-ls])
			caretPos = f32.Pt(float32(cx), float32(cy+textOff)+float32(e.textH)*0.8)
			blinkOn := (gtx.Now.Sub(e.blinkStart)/(530*time.Millisecond))%2 == 0
			if e.focused && blinkOn {
				caretBar(cols[e.caret-ls])
			}
		}
		st.Pop()
	}
	if e.focused {
		since := gtx.Now.Sub(e.blinkStart)
		next := e.blinkStart.Add((since/(530*time.Millisecond) + 1) * 530 * time.Millisecond)
		gtx.Execute(op.InvalidateCmd{At: next})
	}
	e.updateIME(gtx, caretPos)

	if e.focused {
		e.refreshSignature()
		if e.sig != nil && !e.sigHidden {
			e.layoutSignature(gtx, caretPos)
		}
	}
	if e.comp != nil && e.focused {
		e.layoutCompletion(gtx, caretPos)
	}
	e.layoutHover(gtx)
	area.Pop()
	e.layoutMinimap(gtx, size)
	e.layoutScrollbar(gtx, size)
	e.layoutMenu(gtx, size)
	return layout.Dimensions{Size: size}
}

// FitHeight is the height a Fit editor needs for its text.
func (e *CodeEditor) FitHeight(gtx layout.Context) int {
	e.ensureMetrics(gtx)
	return e.totalRows()*e.lineH + e.padTop()*2
}

// Caret is the caret's rune offset.
func (e *CodeEditor) Caret() int { return e.caret }

// PlaceCaret puts the caret (without a selection) at off and scrolls to it.
func (e *CodeEditor) PlaceCaret(off int) {
	e.caret = min(max(off, 0), e.Buf.Len())
	e.anchor, e.scrollCaret = e.caret, true
}

// JumpTo puts the caret at a 0-based line and rune column, bringing the
// line to the middle of the view when it is off screen.
func (e *CodeEditor) JumpTo(line, col int) {
	line = min(max(line, 0), e.Buf.lineCount()-1)
	st := e.Buf.lineStart(line)
	e.PlaceCaret(st + min(max(col, 0), e.Buf.lineEnd(line)-st))
	e.centerLine = line
}

// goDefinition asks for the definition of the name at the caret.
func (e *CodeEditor) goDefinition() {
	if e.Definition == nil {
		return
	}
	l := e.Buf.lineOf(e.caret)
	e.Definition(e.Buf.String(), l, e.caret-e.Buf.lineStart(l))
}

// Focused reports whether the editor has the keyboard focus.
func (e *CodeEditor) Focused() bool { return e.focused }

// Completing reports whether the completion list is open.
func (e *CodeEditor) Completing() bool { return e.comp != nil }

// WantsEscape reports whether Esc has something to close in the editor (the
// completion list, the parameter hint, the right-click menu or a snippet
// session), so the window's own Esc handling should leave the key to it.
func (e *CodeEditor) WantsEscape() bool {
	return e.focused && (e.comp != nil || e.sig != nil && !e.sigHidden || e.menu.open || e.snip != nil)
}

// Relex forgets the syntax colouring (after the language changed).
func (e *CodeEditor) Relex() { e.lexVer, e.lexInc = -1, false }

// ResetMetrics makes the editor measure its font again (after it changed).
func (e *CodeEditor) ResetMetrics() { e.metricPx = 0 }
