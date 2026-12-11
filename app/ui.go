package main

import (
	"fmt"
	"image"
	"image/color"
	"path/filepath"
	"sync"
	"sync/atomic"

	"gioui.org/app"
	"gioui.org/gesture"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/x/explorer"

	"radgin/core"
	"radgin/editor"
	"radgin/theme"
)

const (
	tabTests = iota
	tabRun
	tabDebug
	tabLog
	tabProblem
	tabStress
	tabViz
)

type msgKind int

const (
	msgNormal msgKind = iota
	msgBad
	msgGood
)

type testCard struct {
	in, exp          widget.Editor
	bRun, bDbg, bDel widget.Clickable
	res              *core.TestResult
	running, ce      bool
	out, errOut      widget.Selectable
	frac             string // mod answers read as fractions, for res
	fracFor          *core.TestResult
}

type confirmDlg struct {
	msg       string
	yes       func()
	bYes, bNo widget.Clickable
	// optional: the OK button's text, and a second choice
	yesText, altText string
	alt              func()
	bAlt             widget.Clickable
	// optional: a one-line field (a name); Enter is OK
	input   *widget.Editor
	focused bool
}

type UI struct {
	discord      *discordRPC
	lastPresence presence
	w            *app.Window
	f            *theme.Fonts
	eng          *core.Engine
	ed           *editor.CodeEditor
	expl         *explorer.Explorer
	S            *State
	cfg          core.Settings
	title        string
	hwnd         uintptr // native window, once known
	bodyTop      int     // window y where the body (below the title bar) starts

	qmu   sync.Mutex
	queue []func()

	stateDirty bool
	busy       bool
	msg        string
	msgKind    msgKind

	// toolbar
	bNew, bOpen, bSave, bTest, bRun, bBuild, bDebug           widget.Clickable
	bCont, bNext, bStep, bFinish, bPause, bStop, bFetch, bCog widget.Clickable
	bProblem, bProbWeb, bSubmit                               widget.Clickable
	fetchEd                                                   widget.Editor

	find findBar
	ls   lsState // clangd
	lc   liveCheck
	tb   titleBar
	// bumped when the checkers must be chosen again (gen_lint.go)
	lintGen int
	// the language servers (gen_lsp.go), lspGen bumped when they must be
	// chosen again, jumps the places Alt+← goes back to
	lsps   map[string]*lspInst
	lspGen int
	jumps  []jumpMark

	mode    int // modeCP / modeGen
	gen     genState
	about   aboutDlg
	closing bool // the window is closing: write everything now

	// side panel
	tabBtns   [7]widget.Clickable
	viz       vizState
	tab       int
	sideW     int
	split     gesture.Drag
	splitX    float32
	sideShown int
	sideMin   int
	sideMax   int

	// problem statement
	probList layout.List

	// stress test
	st stressUI

	// contest problem picker
	tasks       []core.TaskRef
	taskContest string
	taskBtns    []widget.Clickable
	pickOpen    bool
	pickAway    int // tag for presses outside the picker
	pickList    layout.List
	savedTasks  map[string]taskMark // per task URL: saved code / AC
	acDone      bool                // the current problem's last full test run was all AC
	bList       widget.Clickable

	// waiting for a contest to start
	wait      *contestWait
	ctimes    map[string]*contestTimes // start/end per contest, for the time-left label
	waitTries int

	// tests
	cards                 []*testCard
	testList              layout.List
	bAddTest, bClearTests widget.Clickable

	// run
	runIn   widget.Editor
	bRun2   widget.Clickable
	runRes  *core.RunResult
	runOut  widget.Selectable
	runErr  widget.Selectable
	runList layout.List

	// debug
	dbg           debugState
	term          termPanel
	gdbg          genDebug
	bottomTab     int
	bottomTabBtns []widget.Clickable
	watchEd       widget.Editor
	watchDel      []widget.Clickable
	frameBtns     []widget.Clickable
	bDbgInput     widget.Clickable
	dbgMenuOpen   bool
	dbgMenu       []widget.Clickable
	dbgList       layout.List
	dbgOut        widget.Selectable

	// log
	logText string
	logSel  widget.Selectable
	logList layout.List

	// dialogs
	settingsOpen                       bool
	sEd                                map[string]*widget.Editor
	fontFams                           []string // installed families, filled in the background
	fontSug                            [2][6]widget.Clickable
	fontSugNames                       [2][]string
	fontSugSlot                        int // 1-based slot whose list is open
	sPCH                               widget.Bool
	sClangd                            widget.Bool
	sLive                              widget.Bool
	sDiscord                           widget.Bool
	sGPU                               widget.Bool
	pal                                palette
	bGPU                               widget.Clickable
	logc                               logChartUI
	splitEd                            splitUI
	mdPrev                             mdPreviewUI
	logs                               appLogPanel
	gpuOpen                            atomic.Bool // the GPU history is shown (read by gpuLoop)
	gpuAway                            int
	outline                            outlineUI
	srch                               searchUI
	cpx                                cpExtras
	git                                gitUI
	sNotify                            widget.Bool
	sACL                               widget.Bool
	sMinimap                           widget.Bool
	sWrap                              widget.Bool
	sLiveMD                            widget.Bool
	sUpdate                            widget.Bool
	sAutoSave                          widget.Bool
	cpAuto                             autoSaveMark // the competitive-programming file's auto save
	bSWho                              widget.Clickable
	sWho                               string // login check result
	sLintFound                         string // the built-in checkers installed, looked for in the background
	sLSP                               []*lspOpt
	bSSave, bSCancel, bSReset, bSClose widget.Clickable
	sErr                               string
	sList                              layout.List
	sSearch                            widget.Editor // the settings screen's search
	sCat                               int           // its category shown
	sCatBtn                            [8]widget.Clickable
	sDef                               core.Settings // the defaults, for marking what was changed
	sFocus                             bool          // focus the search on the next frame
	confirm                            *confirmDlg
	block                              blocker
}

type debugState struct {
	active, paused bool
	code           string
	status         string
	statusKind     string // paused, running, error, ""
	locals         []core.DebugVar
	frames         []core.DebugFrame
	frame          int
	output         string
	watchVals      []string
	last, now      map[string]string
}

func newUI(w *app.Window, eng *core.Engine, f *theme.Fonts, ex *explorer.Explorer) *UI {
	u := &UI{w: w, f: f, eng: eng, expl: ex, S: loadState(), cfg: eng.GetSettings()}
	u.syncPyPaths(false) // before the first scan
	u.ed = editor.NewCodeEditor(f)
	u.ed.FontSize = unit.Sp(u.cfg.FontSize)
	u.ed.Snippets = func() []core.Snippet { return core.WithLibrary(u.cfg.Snippets) }
	if u.S.Code != nil {
		u.ed.SetText(*u.S.Code)
		u.ed.SetBreakpoints(u.S.BPs)
	} else {
		u.ed.SetText(u.cfg.Template)
	}
	u.ed.OnChange = func() {
		if !u.S.Dirty {
			u.S.Dirty = true
		}
		if u.dbg.active && u.ed.Text() != u.dbg.code {
			u.status("コードが変更されました。デバッグを再起動すると反映されます", msgNormal)
		}
		u.stateDirty = true
	}
	u.ed.OnEscape = func() {
		if u.find.open {
			u.closeFind()
		}
	}
	u.ed.OnBreakpoint = func(line int, on bool) {
		u.stateDirty = true
		if u.dbg.active {
			go func() {
				if err := u.eng.DebugSetBreakpoint(line, on); err != nil {
					u.post(func() { u.status(err.Error(), msgBad) })
				}
			}()
		}
	}
	u.ed.Focus()
	u.sideW = u.S.SideWidth
	u.fetchEd.SingleLine, u.fetchEd.Submit = true, true
	u.fetchEd.SetText(u.S.FetchText)
	u.watchEd.SingleLine, u.watchEd.Submit = true, true
	u.runIn.SetText(u.S.CustomInput)
	u.testList.Axis = layout.Vertical
	u.runList.Axis = layout.Vertical
	u.dbgList.Axis = layout.Vertical
	u.logList.Axis = layout.Vertical
	u.probList.Axis = layout.Vertical
	u.pickList.Axis = layout.Vertical
	u.sList.Axis = layout.Vertical
	u.rebuildCards()
	u.initStress()
	u.applyClangdSetting()
	u.mode = u.S.Mode
	u.initGen()
	u.status("F5 テスト · F6 実行 · F8 デバッグ · F9 ブレークポイント", msgNormal)
	if u.mode == modeGen {
		u.status("汎用モード — 左上のロゴで競プロモードに切り替え", msgNormal)
	}
	return u
}

// post runs fn on the UI goroutine at the next frame.
func (u *UI) post(fn func()) {
	u.qmu.Lock()
	u.queue = append(u.queue, fn)
	u.qmu.Unlock()
	if u.w != nil {
		u.w.Invalidate()
	}
}

func (u *UI) drain() {
	u.qmu.Lock()
	q := u.queue
	u.queue = nil
	u.qmu.Unlock()
	for _, fn := range q {
		fn()
	}
}

func (u *UI) persist() {
	code := u.ed.Text()
	u.S.Code = &code
	u.S.BPs = u.ed.Breakpoints()
	u.S.SideWidth = u.sideW
	u.S.CustomInput = u.runIn.Text()
	u.S.FetchText = u.fetchEd.Text()
	u.S.Mode = u.mode
	var pending bool
	u.S.Gen, pending = u.genSnapshot(u.closing)
	u.persistStress()
	u.S.save()
	u.saveCurrentWS()
	u.stateDirty = pending // a large backup waits a few seconds
}

func (u *UI) status(s string, k msgKind) { u.msg, u.msgKind = s, k }

func (u *UI) rebuildCards() {
	u.cards = u.cards[:0]
	for _, t := range u.S.Tests {
		c := &testCard{}
		c.in.SetText(t.Input)
		c.exp.SetText(t.Expected)
		u.cards = append(u.cards, c)
	}
}

func (u *UI) updateTitle() {
	name := "無題"
	if u.S.Path != "" {
		name = filepath.Base(u.S.Path)
	}
	dirty := u.S.Dirty
	if u.mode == modeGen {
		name, dirty = "Radgin", false
		if t := u.curTab(); t != nil {
			name, dirty = t.name(), t.dirty()
		}
	}
	t := name + titleSuffix
	if u.mode == modeGen && name == "Radgin" {
		t = name
	}
	if dirty {
		t = "● " + t
	}
	if t != u.title {
		u.title = t
		// SetWindowText must run on the window's own thread: called from
		// here it sends WM_SETTEXT to that thread, which is waiting for
		// this frame to finish, and both hang (seen on "new file").
		ok := false
		if u.hwnd != 0 {
			u.w.Run(func() { ok = setNativeTitle(u.hwnd, t) })
		}
		if !ok {
			u.w.Option(app.Title(t))
		}
	}
}

// ---------------------------------------------------------------- frame

func (u *UI) Layout(gtx layout.Context) layout.Dimensions {
	u.drain()
	u.tickWait(gtx)
	u.syncClangd(gtx)
	u.syncLiveCheck(gtx)
	u.syncGenLint(gtx)
	u.syncGenLSP(gtx)
	u.globalKeys(gtx)
	u.handleClicks(gtx)
	u.updateTitle()
	u.syncDiscord()
	u.autoSave(gtx)

	size := gtx.Constraints.Max
	theme.Fill(gtx, image.Rectangle{Max: size}, theme.Bg0)
	event.Op(gtx.Ops, u)

	layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d := u.titleBar(gtx)
			u.bodyTop = d.Size.Y
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d := hline(gtx, theme.Line)
			u.bodyTop += d.Size.Y
			return d
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if u.mode == modeGen {
				return u.genBody(gtx)
			}
			return u.body(gtx)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return hline(gtx, theme.Line) }),
		layout.Rigid(u.statusBar),
	)
	if u.settingsOpen {
		u.settingsDialog(gtx)
	}
	if u.about.open {
		u.aboutDialog(gtx)
	}
	if u.pal.open {
		u.paletteView(gtx)
	}
	if u.gpuOpen.Load() {
		u.gpuPopup(gtx)
	}
	if u.confirm != nil {
		u.confirmDialog(gtx)
	}
	return layout.Dimensions{Size: size}
}

func (u *UI) globalKeys(gtx layout.Context) {
	filters := []event.Filter{
		key.Filter{Name: "S", Required: key.ModShortcut, Optional: key.ModShift},
		key.Filter{Name: "O", Required: key.ModShortcut, Optional: key.ModShift},
		key.Filter{Name: "N", Required: key.ModShortcut},
		key.Filter{Name: "W", Required: key.ModShortcut},
		key.Filter{Name: "\\", Required: key.ModShortcut},
		key.Filter{Name: "V", Required: key.ModShortcut | key.ModShift},
		key.Filter{Name: key.NameTab, Required: key.ModShortcut, Optional: key.ModShift},
		key.Filter{Name: "F", Required: key.ModShortcut, Optional: key.ModShift},
		key.Filter{Name: "P", Required: key.ModShortcut, Optional: key.ModShift},
		key.Filter{Name: "G", Required: key.ModShortcut},
		key.Filter{Name: key.NameF2},
		key.Filter{Name: "C", Required: key.ModShortcut | key.ModShift},
		key.Filter{Name: "H", Required: key.ModShortcut},
		key.Filter{Name: key.NameF3, Optional: key.ModShift},
		key.Filter{Name: key.NameF5, Optional: key.ModShift | key.ModShortcut},
		key.Filter{Name: key.NameF6},
		key.Filter{Name: key.NameF7},
		key.Filter{Name: key.NameF8},
		key.Filter{Name: key.NameF9},
		key.Filter{Name: key.NameF10},
		key.Filter{Name: key.NameF11, Optional: key.ModShift},
		key.Filter{Name: "`", Required: key.ModShortcut, Optional: key.ModShift},
	}
	// Keys go to the first handler asking for them, and this runs before the
	// editors: leave Esc to the editor while it has a list or hint to close.
	// A notebook's cell editor takes Esc itself: it leaves the cell.
	inCell := false
	if t := u.curTab(); t != nil && t.nb != nil {
		inCell = t.nb.curEditor() != nil && t.nb.curEditor().Focused()
	}
	if ed := u.cur(); ed == nil || !ed.WantsEscape() && !inCell || u.settingsOpen || u.confirm != nil || u.about.open || u.gen.tabDrag.moved || u.pal.open {
		filters = append(filters, key.Filter{Name: key.NameEscape})
	}
	// Alt+←: back from a jump to a definition, only from the code (the
	// terminal has its own use for it)
	if ed := u.cur(); u.mode == modeGen && len(u.jumps) > 0 && ed != nil && ed.Focused() {
		filters = append(filters, key.Filter{Name: key.NameLeftArrow, Required: key.ModAlt})
	}
	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			break
		}
		k, ok := ev.(key.Event)
		if !ok || k.State != key.Press {
			continue
		}
		if k.Name == key.NameEscape && u.pal.open {
			u.pal.open = false
			if ed := u.cur(); ed != nil {
				gtx.Execute(key.FocusCmd{Tag: ed})
			}
			continue
		}
		if k.Name == "P" {
			if k.Modifiers.Contain(key.ModShift) {
				u.openPalette(">")
			} else {
				u.openPalette("")
			}
			continue
		}
		if k.Name == key.NameF2 {
			u.openRename()
			continue
		}
		if k.Name == "G" {
			u.openPalette(":")
			continue
		}
		if k.Name == key.NameEscape && u.gen.tabDrag.moved {
			u.gen.tabDrag = tabDrag{} // the dragged tab stays where it was
			continue
		}
		shift := k.Modifiers.Contain(key.ModShift)
		if k.Name == "`" {
			// Ctrl+@ (Ctrl+` on US keyboards): the terminal, as in VS Code
			if u.mode != modeGen {
				u.setMode(modeGen)
			}
			if shift {
				if s := u.newTerminal(""); s != nil {
					u.bottomTab = bottomTerminal
					gtx.Execute(key.FocusCmd{Tag: s})
				}
			} else {
				u.toggleTerminal(gtx)
			}
			continue
		}
		if u.settingsOpen || u.confirm != nil || u.about.open {
			if k.Name == key.NameEscape {
				u.settingsOpen, u.confirm, u.about.open = false, nil, false
			}
			continue
		}
		if k.Name == key.NameLeftArrow {
			u.jumpBack()
			continue
		}
		if u.mode == modeGen {
			u.genKey(k)
			continue
		}
		switch k.Name {
		case "S":
			u.saveFile()
		case "O":
			u.openFile()
		case "N":
			u.newFile()
		case "F":
			if k.Modifiers.Contain(key.ModShift) && u.mode == modeGen {
				u.openSearch()
			} else {
				u.openFind(false)
			}
		case "C":
			u.copyForSubmit(gtx)
		case "H":
			u.openFind(true)
		case key.NameF3:
			u.findStep(shift)
		case key.NameF5:
			switch {
			case shift && u.dbg.active:
				go u.eng.DebugStop()
			case u.dbg.active:
				if u.dbg.paused {
					u.debugCmd("continue")
				}
			default:
				u.runTests(nil)
			}
		case key.NameF6:
			u.runCustom()
		case key.NameF7:
			u.build()
		case key.NameF8:
			if !u.dbg.active {
				u.startDebug(nil)
			}
		case key.NameF9:
			u.ed.ToggleBreakpointAtCaret()
		case key.NameF10:
			if u.dbg.paused {
				u.debugCmd("next")
			}
		case key.NameF11:
			if u.dbg.paused {
				if shift {
					u.debugCmd("finish")
				} else {
					u.debugCmd("step")
				}
			}
		case key.NameEscape:
			if u.find.open && !u.pickOpen && !u.dbgMenuOpen {
				u.closeFind()
			}
			u.dbgMenuOpen, u.pickOpen = false, false
			if u.wait != nil {
				u.wait = nil
				u.status("コンテスト開始の待機をやめました", msgNormal)
			}
		}
	}
}

func (u *UI) handleClicks(gtx layout.Context) {
	if u.tb.logoBtn.Clicked(gtx) {
		u.tb.logoOpen = !u.tb.logoOpen
	}
	if u.tb.bModeCP.Clicked(gtx) {
		u.tb.logoOpen = false
		u.setMode(modeCP)
	}
	if u.tb.bModeGen.Clicked(gtx) {
		u.tb.logoOpen = false
		u.setMode(modeGen)
	}
	if u.tb.bAbout.Clicked(gtx) {
		u.tb.logoOpen = false
		u.about.open = true
	}
	g := &u.gen
	if g.bOpenFolder.Clicked(gtx) || g.bWFolder.Clicked(gtx) || g.bTFolder.Clicked(gtx) {
		u.tb.menuOpen = false
		u.genOpenFolder()
	}
	if g.bSaveAs.Clicked(gtx) {
		u.tb.menuOpen = false
		u.genSave(true)
	}
	if g.bCloseTab.Clicked(gtx) {
		u.tb.menuOpen = false
		u.closeTab(g.cur)
	}
	if g.bWNew.Clicked(gtx) {
		u.genNew()
	}
	if g.bWOpen.Clicked(gtx) {
		u.genOpenFile()
	}
	if u.bNew.Clicked(gtx) {
		u.tb.menuOpen = false
		if u.mode == modeGen {
			u.genNew()
		} else {
			u.newFile()
		}
	}
	if u.bOpen.Clicked(gtx) {
		u.tb.menuOpen = false
		if u.mode == modeGen {
			u.genOpenFile()
		} else {
			u.openFile()
		}
	}
	if u.bSave.Clicked(gtx) {
		u.tb.menuOpen = false
		if u.mode == modeGen {
			u.genSave(false)
		} else {
			u.saveFile()
		}
	}
	if u.bTest.Clicked(gtx) {
		u.runTests(nil)
	}
	if u.bRun.Clicked(gtx) || u.bRun2.Clicked(gtx) {
		u.runCustom()
	}
	if u.bBuild.Clicked(gtx) {
		u.build()
	}
	if u.bDebug.Clicked(gtx) {
		u.startDebug(nil)
	}
	for b, a := range map[*widget.Clickable]string{&u.bCont: "continue", &u.bNext: "next", &u.bStep: "step", &u.bFinish: "finish", &u.bPause: "pause"} {
		if b.Clicked(gtx) {
			u.debugCmd(a)
		}
	}
	if u.bStop.Clicked(gtx) {
		if u.mode == modeGen {
			u.dbgCmd("stop")
		} else {
			go u.eng.DebugStop()
		}
	}
	if u.bFetch.Clicked(gtx) {
		u.fetch()
	}
	if u.bList.Clicked(gtx) && u.S.Problem != nil {
		u.openContestList(contestOf(u.S.Problem.URL))
	}
	if u.bCog.Clicked(gtx) {
		u.openSettings()
	}
	if u.bProblem.Clicked(gtx) && u.S.Problem != nil {
		u.tab = tabProblem
	}
	if u.bProbWeb.Clicked(gtx) && u.S.Problem != nil {
		openURL(u.S.Problem.URL)
	}
	if u.bSubmit.Clicked(gtx) {
		u.tb.menuOpen = false
		u.copyForSubmit(gtx)
	}
	for i := range u.tabBtns {
		if u.tabBtns[i].Clicked(gtx) {
			u.tab = i
		}
	}
}

// ---------------------------------------------------------------- toolbar

func (u *UI) sep(gtx layout.Context) layout.Dimensions {
	h := gtx.Dp(18)
	theme.Fill(gtx, image.Rect(gtx.Dp(6), 0, gtx.Dp(6)+1, h), theme.Line2)
	return layout.Dimensions{Size: image.Pt(gtx.Dp(13), h)}
}

func (u *UI) fetchBox(gtx layout.Context) layout.Dimensions {
	if _, sub := editorChanged(gtx, &u.fetchEd); sub {
		u.fetch()
	}
	w := min(gtx.Dp(300), gtx.Constraints.Max.X)
	h := gtx.Dp(28)
	gtx.Constraints = layout.Exact(image.Pt(w, h))
	bd := theme.Line2
	if gtx.Focused(&u.fetchEd) {
		bd = theme.RGB(0x5a5850)
	}
	r := image.Rect(0, 0, w, h)
	theme.FillRound(gtx, r, gtx.Dp(4), theme.Bg1)
	layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d := theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions { return u.caption(gtx, "問題", theme.Fg3) })
			theme.At(gtx, gtx.Dp(9), (h-d.Size.Y)/2, func(gtx layout.Context) layout.Dimensions { return u.caption(gtx, "問題", theme.Fg3) })
			x := d.Size.X + gtx.Dp(18)
			theme.Fill(gtx, image.Rect(x-1, 0, x, h), theme.Line)
			return layout.Dimensions{Size: image.Pt(x, h)}
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = 0
			return layout.Inset{Left: 0, Right: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return u.field(gtx, &u.fetchEd, fieldOpt{hint: "abc300a / URL", mono: true, flat: true, size: 12, padY: 6})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if u.S.Problem == nil || contestOf(u.S.Problem.URL) == "" {
				return layout.Dimensions{}
			}
			theme.Fill(gtx, image.Rect(0, 0, 1, h), theme.Line)
			return u.button(gtx, &u.bList, btnOpt{kind: bkIcon, icon: theme.IconChevron, iconPx: 13, h: 28, off: u.busy})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			theme.Fill(gtx, image.Rect(0, 0, 1, h), theme.Line)
			return u.button(gtx, &u.bFetch, btnOpt{text: "取得", off: u.busy})
		}),
	)
	theme.StrokeRound(gtx, r, gtx.Dp(4), 1, bd)
	u.taskPicker(gtx, w, h)
	return layout.Dimensions{Size: r.Max}
}

func (u *UI) problemLink(gtx layout.Context) layout.Dimensions {
	if u.S.Problem == nil {
		return layout.Dimensions{}
	}
	gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(300))
	return u.button(gtx, &u.bProblem, btnOpt{text: u.S.Problem.Title, icon: theme.IconExt, iconPx: 13, textSz: 12})
}

// ---------------------------------------------------------------- body

func (u *UI) body(gtx layout.Context) layout.Dimensions {
	size := gtx.Constraints.Max
	u.sideMin, u.sideMax = gtx.Dp(300), max(gtx.Dp(300), size.X-gtx.Dp(360))
	w := min(max(u.sideW, u.sideMin), u.sideMax)
	u.sideShown = w
	return layout.Flex{}.Layout(gtx,
		layout.Flexed(1, u.editorArea),
		layout.Rigid(u.splitter),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints = layout.Exact(image.Pt(w, size.Y))
			theme.Fill(gtx, image.Rectangle{Max: gtx.Constraints.Max}, theme.Bg2)
			return u.side(gtx)
		}),
	)
}

func (u *UI) splitter(gtx layout.Context) layout.Dimensions {
	h := gtx.Constraints.Max.Y
	for {
		ev, ok := u.split.Update(gtx.Metric, gtx.Source, gesture.Horizontal)
		if !ok {
			break
		}
		switch ev.Kind {
		case pointer.Press:
			u.splitX = ev.Position.X
			u.sideW = u.sideShown
		case pointer.Drag:
			u.sideW = min(max(u.sideShown-int(ev.Position.X-u.splitX), u.sideMin), u.sideMax)
			u.stateDirty = true
		}
	}
	c := theme.Line
	if u.split.Dragging() {
		c = theme.Amber
	}
	theme.Fill(gtx, image.Rect(0, 0, 1, h), c)
	st := clip.Rect(image.Rect(-gtx.Dp(3), 0, gtx.Dp(4), h)).Push(gtx.Ops)
	u.split.Add(gtx.Ops)
	pointer.CursorColResize.Add(gtx.Ops)
	st.Pop()
	return layout.Dimensions{Size: image.Pt(1, h)}
}

func (u *UI) side(gtx layout.Context) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(u.tabsBar),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return hline(gtx, theme.Line) }),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			switch u.tab {
			case tabRun:
				return u.runPanel(gtx)
			case tabDebug:
				return u.debugPanel(gtx)
			case tabLog:
				return u.logPanel(gtx)
			case tabProblem:
				return u.problemPanel(gtx)
			case tabStress:
				return u.stressPanel(gtx)
			case tabViz:
				return u.vizPanel(gtx)
			}
			return u.testsPanel(gtx)
		}),
	)
}

func (u *UI) tabsBar(gtx layout.Context) layout.Dimensions {
	names := []string{tabProblem: "問題", tabTests: "テスト", tabRun: "実行", tabDebug: "デバッグ", tabLog: "ログ", tabStress: "ストレス", tabViz: "図"}
	sum, sumC := u.testSummary()
	var ch []layout.FlexChild
	for _, i := range []int{tabProblem, tabTests, tabRun, tabDebug, tabStress, tabViz, tabLog} {
		i, n := i, names[i]
		ch = append(ch, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			o := btnOpt{kind: bkTab, text: n, active: u.tab == i, h: 36}
			if i == tabTests {
				o.extra, o.extraC = sum, sumC
			}
			if i == tabDebug && u.dbg.active {
				o.extra, o.extraC = "●", theme.Amber
			}
			return u.button(gtx, &u.tabBtns[i], o)
		}), layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			// gaps shrink when the side panel is narrow, so every tab stays visible
			return layout.Dimensions{Size: image.Pt(min(gtx.Constraints.Max.X, gtx.Dp(16)), 0)}
		}))
	}
	return layout.Inset{Left: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{}.Layout(gtx, ch...)
	})
}

// ---------------------------------------------------------------- status bar

func (u *UI) statusBar(gtx layout.Context) layout.Dimensions {
	h := gtx.Dp(24)
	gtx.Constraints.Min.Y, gtx.Constraints.Max.Y = h, h
	lbl := func(s string, mono bool, col color.NRGBA) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			f, sz := u.f.UI, unit.Sp(11.5)
			if mono {
				f, sz = u.f.Mono, 11
			}
			w := func(gtx layout.Context) layout.Dimensions { return theme.Label(gtx, u.f.Shaper, f, sz, col, s) }
			d := theme.Measure(gtx, w)
			theme.At(gtx, 0, (h-d.Size.Y)/2, w)
			return layout.Dimensions{Size: image.Pt(d.Size.X, h)}
		}
	}
	mode, modeBg, modeFg := "競プロ", theme.Bg0, theme.Fg2
	if u.mode == modeGen {
		mode = "汎用"
	}
	if u.dbg.active && u.mode == modeCP {
		mode, modeBg, modeFg = "デバッグ", theme.Amber, theme.Ink
	}
	msgC := theme.Fg3
	switch u.msgKind {
	case msgBad:
		msgC = theme.WA
	case msgGood:
		msgC = theme.AC
	}
	msg := u.msg
	ed := u.cur()
	if dm, isErr := ed.DiagAtCaret(); dm != "" {
		msg, msgC = dm, theme.WA
		if !isErr {
			msg, msgC = dm, theme.TLE
		}
	}
	file := "無題"
	if u.S.Path != "" {
		file = u.S.Path
	}
	if u.S.Dirty {
		file = "● " + file
	}
	right := fmt.Sprintf("TL %d ms", u.cfg.TimeLimitMs)
	if u.mode == modeGen {
		file, right = "", ""
		if t := u.curTab(); t != nil {
			file = t.path
			if file == "" {
				file = t.name()
			}
			if t.dirty() {
				file = "● " + file
			}
			eol := "LF"
			if t.crlf {
				eol = "CRLF"
			}
			right = t.ed.Language().Name + "   " + encName(t) + "   " + eol
			if s := u.lspState(t); s != "" {
				right = t.ed.Language().Name + "   " + s + "   " + encName(t) + "   " + eol
			}
		}
	}
	ln, col := ed.CaretPos()
	pos := fmt.Sprintf("Ln %d, Col %d", ln, col)
	if u.mode == modeGen && u.curTab() == nil {
		pos = ""
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			f := u.f.UI
			if u.dbg.active {
				f = u.f.UIBold
			}
			d := theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions { return theme.Label(gtx, u.f.Shaper, f, 11.5, modeFg, mode) })
			w := d.Size.X + gtx.Dp(20)
			theme.Fill(gtx, image.Rect(0, 0, w, h), modeBg)
			if !u.dbg.active {
				theme.Fill(gtx, image.Rect(w-1, 0, w, h), theme.Line)
			}
			theme.At(gtx, gtx.Dp(10), (h-d.Size.Y)/2, func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, f, 11.5, modeFg, mode)
			})
			return layout.Dimensions{Size: image.Pt(w, h)}
		}),
		hspace(12),
		layout.Rigid(lbl(file, true, theme.Fg2)),
		hspace(16),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			d := lbl(msg, false, msgC)(gtx)
			d.Size.X = gtx.Constraints.Max.X
			return d
		}),
		hspace(12),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			s, full := u.gpuText()
			if s == "" {
				return layout.Dimensions{}
			}
			c := theme.Fg3
			if full {
				c = theme.Amber
			}
			if u.bGPU.Clicked(gtx) {
				u.gpuOpen.Store(!u.gpuOpen.Load())
			}
			d := u.bGPU.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(gtx.Ops)
				return lbl(s+" ▴", true, c)(gtx)
			})
			d.Size.X += gtx.Dp(16)
			return d
		}),
		layout.Rigid(lbl(right, true, theme.Fg3)),
		hspace(16),
		layout.Rigid(lbl(pos, true, theme.Fg3)),
		hspace(10),
	)
}
