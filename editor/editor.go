package editor

import (
	"image"
	"sort"
	"strings"
	"time"

	"gioui.org/gesture"
	"gioui.org/io/key"
	"gioui.org/layout"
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
	// NoAutoImport: confirming a completion does not add the import it needs.
	NoAutoImport bool
	// NoSticky: the lines of the blocks scrolled out of sight are not pinned at the top.
	NoSticky bool
	// BracketColors colours matching brackets by depth, IndentGuides draws
	// the vertical lines of the indent levels, RefLens writes a count of
	// references after each definition (all off until the app sets them).
	BracketColors, IndentGuides, RefLens bool
	// OnZoom is called with +1 or -1 for Ctrl + wheel; OnRefs asks the app
	// for the references of the name at the caret (a count was pressed).
	OnZoom func(dir int)
	OnRefs func()
	// Minimap shows the whole file in miniature at the right
	Minimap bool
	// Wrap draws long lines on several rows (wrap.go)
	Wrap bool
	// LiveMD draws a Markdown file formatted, but for the caret's line (livemd.go)
	LiveMD   bool
	wrapCols int
	wrap     wrapCache
	folds    []fold // closed blocks, by first line (fold.go)
	foldVer  int    // changes with the folds
	foldBuf  []rune
	stk      stickyState
	pills    []pill // the "⋯" marks drawn last, to click
	brkBuf   []int
	drawBrk  []int
	menu     editMenu // the right-click menu

	f        *theme.Fonts
	FontSize unit.Sp
	metricPx int
	charW    float32
	lineH    int
	textH    int

	bps               map[int]bool   // 0-based line
	bpInfo            map[int]BPInfo // 0-based line: conditions, hit counts, log messages
	expHist           [][2]int       // selections before each ExpandSelection
	expLast           [2]int         // the selection the last expansion made
	lastEditAt        int            // where the text last changed
	lastEditStamp     int64          // when (editClock)
	probSeen, probGot map[int]bool   // scratch for eachProblem
	muteUntil         time.Time      // typed text is dropped until then (see MuteText)
	brDepth           []int16        // bracket depth at the start of each line (appearance.go)
	brLine            []rune
	brSpans           []span
	guideVer, guideW  int
	lens              map[string]int // references by definition name
	lensVer           int
	lensLine          []rune
	lensRects         []lensRect
	lastEditTime      time.Time
	debugLine         int // 0-based, -1 none
	diags             []diagLine
	tools             []toolMarks // external checkers' marks, below the compiler's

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
	winOrigin image.Point // where the editor is in the window (winpoint.go)
	// Osu turns on osu! mode's effects (osu.go); OnOsuHit is called on each
	// typed or deleted key while it is on.
	Osu       bool
	OnOsuHit  func(kind string)
	osuIns    []osuIn
	osuDrops  []osuDrop
	winKnown  bool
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
	// OpenDef, when set, makes F12 and Ctrl+click work without a language
	// server: the built-in analysis finds where a name is defined, and this
	// shows it (path "" is this file; another is a type of a DLL written out).
	OpenDef func(path string, line, col int)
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
	// FilePath gives the path of the file in the editor ("" when it has none):
	// a C# file takes the types of its project's DLLs from it.
	FilePath func() string
	// Post runs fn on the UI thread (and redraws): the hover and F12 look
	// into the project's other files off it (sense.FindInProject).
	Post func(fn func())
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
	e.brDepth, e.lens, e.guideW = nil, nil, 0
	e.expHist, e.lastEditStamp = nil, 0
	e.lexInc = false
	e.anchor = e.caret
	e.bps = map[int]bool{}
	e.bpInfo = nil
	e.diags, e.tools = nil, nil
	e.lint, e.sense, e.lintVer = nil, nil, -1
	e.debugLine = -1
	e.undo, e.redo = nil, nil
	e.clearFolds()
	e.snip, e.comp = nil, nil
	e.scrollY, e.scrollX = 0, 0
	e.scrollCaret = true
}

func (e *CodeEditor) Focus() { e.wantFocus = true }

// CancelFocus takes back a Focus not yet carried out.
func (e *CodeEditor) CancelFocus() { e.wantFocus = false }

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
	e.bpInfo = nil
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
		delete(e.bpInfo, line)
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
