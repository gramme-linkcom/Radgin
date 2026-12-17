package main

import (
	"image"
	"path/filepath"
	"strconv"
	"strings"

	"radgin/dap"
	"radgin/jupyter"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/widget"
	"radgin/editor"
	"radgin/theme"
)

// ---------------------------------------------------------------- debugging in the general mode
//
// F5 runs the current Python, Go, C/C++ or Java file under its debugger
// (debugger.go); the side panel shows variables and the call stack, the
// bottom panel's debug console the output and an expression prompt.

type varNode struct {
	v      dap.Var
	open   bool
	loaded bool
	kids   []*varNode
	shape  string // arrays and tensors: "(3, 224, 224) torch.float32"
	btn    widget.Clickable
}

type conLine struct {
	cat, text string
}

type genDebug struct {
	s                     *dap.Session
	active                bool
	starting              bool
	paused                bool
	thread                int
	frames                []dap.Frame
	sel                   int
	scopes                []*varNode // one node per scope
	console               []conLine
	conList               layout.List
	conEd                 widget.Editor
	status                string
	lineEd                *editor.CodeEditor // the editor showing the current line
	frameBtn              []widget.Clickable
	sideList              layout.List
	bStart                widget.Clickable
	bExplorer, bDebugView widget.Clickable
}

const (
	sideExplorer = iota
	sideDebug
	sideSearch
	sideOutline
	sideGit
	sideExt
	sideExtTab // the own tab of an extension (gen.sideExtID)
	sideViews
)

func (u *UI) dbgLog(cat, text string) {
	d := &u.gdbg
	if text == "" {
		return
	}
	// output arrives in pieces: continue the last line of the same kind
	if n := len(d.console); n > 0 && d.console[n-1].cat == cat && !strings.HasSuffix(d.console[n-1].text, "\n") {
		d.console[n-1].text += text
	} else {
		d.console = append(d.console, conLine{cat, text})
	}
	if len(d.console) > 3000 {
		d.console = append([]conLine(nil), d.console[len(d.console)-2500:]...)
	}
	d.conList.ScrollToEnd = true
}

// allBreakpoints collects the breakpoints of the open code files.
func (u *UI) allBreakpoints() map[string][]int {
	m := map[string][]int{}
	for _, t := range u.gen.tabs {
		if t.path != "" && t.nb == nil && dap.Lang(t.path) != "" {
			if b := t.ed.Breakpoints(); len(b) > 0 {
				m[t.path] = b
			}
		}
	}
	return m
}

// startGenDebug: F5.
func (u *UI) startGenDebug() {
	d := &u.gdbg
	if d.active || d.starting {
		return
	}
	t := u.curTab()
	if t == nil || t.nb != nil {
		u.status(tr("デバッグするファイルを開いてください（Python, Go, C/C++, Java）"), msgNormal)
		return
	}
	lang := dap.Lang(t.path)
	if lang == "" {
		if t.path == "" {
			u.status(tr("先にファイルを保存してください"), msgBad)
		} else {
			u.status(trf("%s のデバッグには対応していません（Python, Go, C/C++, Java）", filepath.Ext(t.path)), msgBad)
		}
		return
	}
	if t.dirty() {
		u.genSave(false)
		if t.dirty() {
			return
		}
	}
	py := ""
	if lang == "python" {
		py = u.pythonPath()
		for _, e := range jupyter.FindPythons(u.gen.root) {
			if strings.EqualFold(e.Path, py) && !e.HasDebugpy {
				u.askConfirm(trf("%s には debugpy がありません。ターミナルでインストールしますか？（pip install debugpy）", e.Label()), func() {
					u.runInTerminal(u.runCommandPip(py, "debugpy"))
					jupyter.Scan(u.gen.root, true, nil)
					u.status(tr("インストールが終わったら、もう一度 F5 を押してください"), msgNormal)
				})
				return
			}
		}
	}
	file := t.path
	bps := u.allBreakpoints()
	opt, cfgName := u.launchOptions(lang, file)
	opt.BP, opt.Funcs, opt.Exceptions = u.allBreakpointSpecs(), u.S.FuncBPs, u.S.StopOnException
	u.resetDebugView()
	u.dbgLog("console", trf("▶ %s をデバッグします\n", filepath.Base(file)))
	if cfgName != "" {
		u.dbgLog("console", trf("  launch.json の「%s」の設定（引数・作業フォルダー・環境変数）で起動します\n", cfgName))
	}
	u.beginSession(func(setup func(*dap.Session)) (*dap.Session, error) {
		return dap.StartWith(file, py, bps, opt, setup)
	})
}

// resetDebugView clears the state and the console and opens the debug view for a new session.
func (u *UI) resetDebugView() {
	d := &u.gdbg
	*d = genDebug{starting: true, status: tr("デバッグを開始しています…"), console: nil}
	d.conList.Axis = layout.Vertical
	d.sideList.Axis = layout.Vertical
	u.showSide(sideDebug)
	u.term.open = true
	u.bottomTab = bottomDebug
}

// beginSession runs start in the background (it launches or attaches) and
// takes the finished session over.
func (u *UI) beginSession(start func(setup func(*dap.Session)) (*dap.Session, error)) {
	d := &u.gdbg
	u.status(tr("デバッグを開始しています…"), msgNormal)
	go func() {
		s, err := start(func(s *dap.Session) {
			s.OnStopped = func(th int, reason, text string) { u.post(func() { u.dbgStopped(s, th, reason, text) }) }
			s.OnCont = func() { u.post(func() { u.dbgRunning(s) }) }
			s.OnOutput = func(cat, text string) { u.post(func() { u.dbgLog(cat, text) }) }
			s.OnExited = func(code int) {
				u.post(func() {
					u.dbgLog("console", trf("■ プログラムはコード %d で終了しました\n", code))
				})
			}
			s.OnEnd = func(err error) { u.post(func() { u.dbgEnded(s) }) }
		})
		u.post(func() {
			d.starting = false
			if err != nil {
				d.status = err.Error()
				u.dbgLog("stderr", err.Error()+"\n")
				u.status(tr("デバッグを開始できません"), msgBad)
				return
			}
			if d.s != nil && d.s != s {
				s.Stop()
				return
			}
			d.s, d.active = s, true
			if !d.paused {
				d.status = tr("実行中")
			}
			u.status(tr("デバッグ中 — F5 続行 · F10 ステップオーバー · F11 ステップイン · Shift+F5 停止"), msgNormal)
		})
	}()
}

func (u *UI) dbgStopped(s *dap.Session, th int, reason, text string) {
	d := &u.gdbg
	if d.s != nil && d.s != s {
		return
	}
	if d.s == nil {
		d.s, d.active, d.starting = s, true, false
	}
	d.paused, d.thread = true, th
	why := map[string]string{"breakpoint": tr("ブレークポイント"), "step": tr("ステップ"), "pause": tr("一時停止"),
		"exception": tr("例外"), "entry": tr("開始時"), "function breakpoint": tr("ブレークポイント")}[reason]
	if why == "" {
		why = reason
	}
	if text != "" && reason == "exception" {
		why += ": " + text
	}
	d.status = trf("停止中（%s）", why)
	s.Stack(th, func(fs []dap.Frame) {
		u.post(func() {
			if d.s != s {
				return
			}
			d.frames = fs
			d.sel = 0
			u.dbgShowFrame(0)
		})
	})
}

func (u *UI) dbgRunning(s *dap.Session) {
	d := &u.gdbg
	if d.s != s {
		return
	}
	d.paused = false
	d.status = tr("実行中")
	d.frames, d.scopes = nil, nil
	u.clearDebugLine()
}

func (u *UI) dbgEnded(s *dap.Session) {
	d := &u.gdbg
	if d.s != s && d.s != nil {
		return
	}
	d.active, d.paused, d.starting, d.s = false, false, false, nil
	d.frames, d.scopes = nil, nil
	d.status = tr("デバッグを終了しました")
	u.clearDebugLine()
	u.status(tr("デバッグを終了しました"), msgNormal)
}

func (u *UI) clearDebugLine() {
	if e := u.gdbg.lineEd; e != nil {
		e.SetDebugLine(0)
		u.gdbg.lineEd = nil
	}
}

// dbgShowFrame opens frame i's file at its line and loads its variables.
func (u *UI) dbgShowFrame(i int) {
	d := &u.gdbg
	if i < 0 || i >= len(d.frames) || d.s == nil {
		return
	}
	d.sel = i
	f := d.frames[i]
	u.clearDebugLine()
	if f.Source.Path != "" && f.Line > 0 {
		if fileSize(f.Source.Path) >= 0 {
			u.openPath(f.Source.Path)
			if t := u.curTab(); t != nil && t.nb == nil && strings.EqualFold(t.path, filepath.Clean(f.Source.Path)) {
				t.ed.SetDebugLine(f.Line)
				d.lineEd = t.ed
			}
		}
	}
	s := d.s
	s.Scopes(f.ID, func(sc []dap.Scope) {
		u.post(func() {
			if d.s != s {
				return
			}
			d.scopes = nil
			for k, x := range sc {
				n := &varNode{v: dap.Var{Name: x.Name, VariablesReference: x.VariablesReference}}
				d.scopes = append(d.scopes, n)
				if k == 0 && !x.Expensive {
					u.dbgExpand(n)
				}
			}
		})
	})
}

func (u *UI) dbgExpand(n *varNode) {
	d := &u.gdbg
	if n.v.VariablesReference == 0 || d.s == nil {
		return
	}
	n.open = !n.open
	if !n.open || n.loaded {
		return
	}
	s := d.s
	s.Variables(n.v.VariablesReference, func(vs []dap.Var) {
		u.post(func() {
			n.loaded = true
			n.kids = nil
			for _, v := range vs {
				if strings.HasPrefix(v.Name, "__") && strings.HasSuffix(v.Name, "__") || v.Name == "special variables" || v.Name == "function variables" {
					continue
				}
				k := &varNode{v: v}
				n.kids = append(n.kids, k)
				u.dbgShape(k)
			}
		})
	})
}

func (u *UI) dbgCmd(cmd string) {
	d := &u.gdbg
	if d.s == nil {
		return
	}
	switch cmd {
	case "stop":
		d.s.Stop()
		return
	case "pause":
		if !d.paused {
			d.s.Request("pause", map[string]any{"threadId": max(d.thread, 1)}, nil)
		}
		return
	}
	if !d.paused {
		return
	}
	th := d.thread
	d.s.Request(cmd, map[string]any{"threadId": th}, func(m *dap.Message) {
		if !m.Success {
			u.post(func() { u.status(m.Message, msgBad) })
		}
	})
}

// genDebugKey: the debugger's function keys in the general mode.
func (u *UI) genDebugKey(k key.Event) bool {
	d := &u.gdbg
	shift := k.Modifiers.Contain(key.ModShift)
	ctrl := k.Modifiers.Contain(key.ModShortcut)
	switch k.Name {
	case key.NameF5:
		switch {
		case ctrl:
			u.runActiveFile()
		case shift:
			u.dbgCmd("stop")
		case d.active && d.paused:
			u.dbgCmd("continue")
		case !d.active:
			u.startGenDebug()
		}
		return true
	case key.NameF6:
		u.dbgCmd("pause")
		return true
	case key.NameF9:
		if t := u.curTab(); t != nil && t.nb == nil {
			t.ed.ToggleBreakpointAtCaret()
		}
		return true
	case key.NameF10:
		u.dbgCmd("next")
		return true
	case key.NameF11:
		if shift {
			u.dbgCmd("stepOut")
		} else {
			u.dbgCmd("stepIn")
		}
		return true
	}
	return false
}

// ---------------------------------------------------------------- the debug side panel

func (u *UI) genDebugPanel(gtx layout.Context) layout.Dimensions {
	d := &u.gdbg
	if d.bStart.Clicked(gtx) {
		u.startGenDebug()
	}
	for len(d.frameBtn) < len(d.frames) {
		d.frameBtn = append(d.frameBtn, widget.Clickable{})
	}
	for i := range d.frames {
		if d.frameBtn[i].Clicked(gtx) {
			u.dbgShowFrame(i)
		}
	}
	var visit func(n *varNode)
	visit = func(n *varNode) {
		if n.btn.Clicked(gtx) {
			u.dbgExpand(n)
		}
		if n.open {
			for _, k := range n.kids {
				visit(k)
			}
		}
	}
	for _, s := range d.scopes {
		visit(s)
	}
	d.sideList.Axis = layout.Vertical
	var rows []layout.Widget
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: 12, Right: 10, Top: 8, Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if !d.active && !d.starting {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return u.button(gtx, &d.bStart, btnOpt{kind: bkKey, icon: theme.IconPlay, text: tr("実行とデバッグ"), kbd: "F5", h: 28})
					}),
					vspace(8),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						s := d.status
						if s == "" {
							s = tr("Python・Go・C/C++・Java のファイルを開いて F5。行番号の左をクリック（F9）でブレークポイント。")
						}
						return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg3, s)
					}),
				)
			}
			col := theme.Fg2
			if d.paused {
				col = theme.Amber
			}
			return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, 12, col, d.status)
		})
	})
	if d.active || d.starting {
		rows = append(rows, u.dbgCaption(tr("変数")))
		if len(d.scopes) == 0 {
			rows = append(rows, u.dbgDim(map[bool]string{true: "—", false: tr("（実行中）")}[d.paused]))
		}
		for _, s := range d.scopes {
			rows = u.varRows(rows, s, 0)
		}
		rows = append(rows, u.dbgCaption(tr("コール スタック")))
		if len(d.frames) == 0 {
			rows = append(rows, u.dbgDim("—"))
		}
		for i, f := range d.frames {
			i, f := i, f
			rows = append(rows, func(gtx layout.Context) layout.Dimensions {
				return u.frameRowDAP(gtx, &d.frameBtn[i], f, i == d.sel)
			})
		}
	}
	return d.sideList.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions { return rows[i](gtx) })
}

func (u *UI) dbgCaption(s string) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: 12, Top: 10, Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UIBold, 11, theme.Fg3, s)
		})
	}
}

func (u *UI) dbgDim(s string) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: 20, Bottom: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.Mono, 12, theme.Fg4, s)
		})
	}
}

func (u *UI) varRows(rows []layout.Widget, n *varNode, depth int) []layout.Widget {
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		w := gtx.Constraints.Max.X
		h := gtx.Dp(22)
		sz := image.Pt(w, h)
		gtx.Constraints = layout.Exact(sz)
		return n.btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if n.btn.Hovered() {
				theme.Fill(gtx, image.Rectangle{Max: sz}, theme.Bg3)
			}
			x := gtx.Dp(10) + depth*gtx.Dp(12)
			if n.v.VariablesReference != 0 {
				drawChevron(gtx, x, h, n.open)
				pointer.CursorPointer.Add(gtx.Ops)
			}
			x += gtx.Dp(14)
			name := n.v.Name
			if depth == 0 && n.v.Value == "" {
				return func() layout.Dimensions {
					d := theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions {
						return theme.Label(gtx, u.f.Shaper, u.f.UIBold, 12, theme.Fg2, name)
					})
					theme.At(gtx, x, (h-d.Size.Y)/2, func(gtx layout.Context) layout.Dimensions {
						return theme.Label(gtx, u.f.Shaper, u.f.UIBold, 12, theme.Fg2, name)
					})
					return layout.Dimensions{Size: sz}
				}()
			}
			nw := func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.Mono, 12, theme.RGB(0xc5a0dc), name+":")
			}
			nd := theme.Measure(gtx, nw)
			theme.At(gtx, x, (h-nd.Size.Y)/2, nw)
			val := strings.ReplaceAll(n.v.Value, "\n", " ")
			if n.shape != "" {
				val = n.shape + "  " + val
			}
			theme.At(gtx, x+nd.Size.X+gtx.Dp(6), (h-nd.Size.Y)/2, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Max.X = max(w-x-nd.Size.X-gtx.Dp(10), 0)
				return theme.Label(gtx, u.f.Shaper, u.f.Mono, 12, theme.Fg, val)
			})
			return layout.Dimensions{Size: sz}
		})
	})
	if n.open {
		for _, k := range n.kids {
			rows = u.varRows(rows, k, depth+1)
		}
	}
	return rows
}

func (u *UI) frameRowDAP(gtx layout.Context, b *widget.Clickable, f dap.Frame, sel bool) layout.Dimensions {
	return b.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		w := gtx.Constraints.Max.X
		h := gtx.Dp(22)
		if b.Hovered() {
			theme.Fill(gtx, image.Rect(0, 0, w, h), theme.Bg3)
		}
		if sel {
			theme.Fill(gtx, image.Rect(0, 0, gtx.Dp(2), h), theme.Amber)
		}
		loc := f.Source.Name
		if loc == "" {
			loc = filepath.Base(f.Source.Path)
		}
		if f.Line > 0 {
			loc += ":" + strconv.Itoa(f.Line)
		}
		lw := func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.Mono, 11, theme.Fg3, loc)
		}
		d := theme.Measure(gtx, lw)
		fc := theme.Fg2
		if sel {
			fc = theme.Fg
		}
		theme.At(gtx, gtx.Dp(12), (h-d.Size.Y)/2, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = max(w-d.Size.X-gtx.Dp(30), 0)
			return theme.Label(gtx, u.f.Shaper, u.f.Mono, 12, fc, f.Name)
		})
		theme.At(gtx, w-d.Size.X-gtx.Dp(8), (h-d.Size.Y)/2, lw)
		pointer.CursorPointer.Add(gtx.Ops)
		return layout.Dimensions{Size: image.Pt(w, h)}
	})
}

// ---------------------------------------------------------------- the debug console

func (u *UI) genDebugConsole(gtx layout.Context) {
	d := &u.gdbg
	d.conEd.SingleLine, d.conEd.Submit = true, true
	size := gtx.Constraints.Max
	if _, sub := editorChanged(gtx, &d.conEd); sub {
		expr := strings.TrimSpace(d.conEd.Text())
		d.conEd.SetText("")
		if expr != "" {
			u.dbgLog("input", "> "+expr+"\n")
			if d.s == nil || !d.paused {
				u.dbgLog("stderr", tr("一時停止中だけ式を評価できます\n"))
			} else {
				fid := 0
				if d.sel < len(d.frames) {
					fid = d.frames[d.sel].ID
				}
				d.s.Evaluate(expr, fid, "repl", func(res string, ref int, e string) {
					u.post(func() {
						if e != "" {
							u.dbgLog("stderr", e+"\n")
						} else {
							u.dbgLog("result", res+"\n")
						}
					})
				})
			}
		}
	}
	inH := gtx.Dp(30)
	listH := size.Y - inH
	func() {
		gtx := gtx
		gtx.Constraints = layout.Exact(image.Pt(size.X, listH))
		st := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
		defer st.Pop()
		if len(d.console) == 0 {
			theme.At(gtx, gtx.Dp(14), gtx.Dp(8), func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg3, tr("F5 でデバッグを開始すると、ここにプログラムの出力が表示されます"))
			})
			return
		}
		d.conList.Axis = layout.Vertical
		d.conList.Layout(gtx, len(d.console), func(gtx layout.Context, i int) layout.Dimensions {
			l := d.console[i]
			col := theme.Fg
			switch l.cat {
			case "stderr":
				col = theme.RGB(0xe08a74)
			case "console", "important":
				col = theme.Fg3
			case "input":
				col = theme.Amber
			case "result":
				col = theme.RGB(0x9cc7e8)
			}
			return layout.Inset{Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return theme.WrapLabel(gtx, u.f.Shaper, u.f.Mono, 12.5, col, strings.TrimRight(l.text, "\n"))
			})
		})
	}()
	theme.Fill(gtx, image.Rect(0, listH, size.X, listH+1), theme.Line)
	defer op.Offset(image.Pt(gtx.Dp(8), listH+gtx.Dp(3))).Push(gtx.Ops).Pop()
	gtx.Constraints = layout.Exact(image.Pt(size.X-gtx.Dp(16), inH-gtx.Dp(6)))
	hint := tr("式を入力して Enter（一時停止中）")
	u.field(gtx, &d.conEd, fieldOpt{hint: hint, mono: true, size: 12, flat: true})
}

// sidePanel is the left panel: the explorer, or the debugger's view.
func (u *UI) sidePanel(gtx layout.Context) layout.Dimensions {
	g := &u.gen
	size := gtx.Constraints.Max
	tabH := gtx.Dp(30)
	// the view's name, as VS Code titles its side bar (the activity bar
	// at the left switches views)
	title := tr("エクスプローラー")
	switch g.sideView {
	case sideDebug:
		title = tr("実行とデバッグ")
	case sideSearch:
		title = tr("検索")
	case sideOutline:
		title = tr("アウトライン")
	case sideGit:
		title = tr("ソース管理")
	case sideExt:
		title = tr("拡張機能")
	case sideExtTab:
		if e := u.rgxTabExt(); e != nil {
			title = e.PanelTitle()
		} else { // the extension stopped or went away
			g.sideView, g.sideExtID = sideExplorer, ""
		}
	}
	d := theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, u.f.Shaper, u.f.UI, 11.5, theme.Fg2, title)
	})
	theme.At(gtx, gtx.Dp(12), (tabH-d.Size.Y)/2, func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, u.f.Shaper, u.f.UI, 11.5, theme.Fg2, title)
	})
	defer op.Offset(image.Pt(0, tabH)).Push(gtx.Ops).Pop()
	gtx.Constraints = layout.Exact(image.Pt(size.X, size.Y-tabH))
	if g.sideView == sideDebug {
		u.gdbg.conEd.SingleLine, u.gdbg.conEd.Submit = true, true
		u.genDebugPanel(gtx)
		return layout.Dimensions{Size: size}
	}
	switch g.sideView {
	case sideSearch:
		u.searchPanel(gtx)
		return layout.Dimensions{Size: size}
	case sideOutline:
		u.outlinePanel(gtx)
		return layout.Dimensions{Size: size}
	case sideGit:
		u.gitPanel(gtx)
		return layout.Dimensions{Size: size}
	case sideExt:
		if u.rgx != nil {
			u.rgxPanel(gtx)
			return layout.Dimensions{Size: size}
		}
	case sideExtTab:
		if e := u.rgxTabExt(); e != nil {
			u.rgxTabPanel(gtx, e)
			return layout.Dimensions{Size: size}
		}
	}
	// the tree places drops by window position: it starts lower now
	u.bodyTop += tabH
	defer func() { u.bodyTop -= tabH }()
	u.treePanel(gtx)
	return layout.Dimensions{Size: size}
}

// tensorTypes are the types whose shape is worth showing.
var tensorTypes = map[string]bool{"Tensor": true, "Parameter": true, "ndarray": true, "DataFrame": true, "Series": true, "Array": true, "ArrayImpl": true}

// dbgShape asks the debugger for a tensor's shape and dtype (Python).
func (u *UI) dbgShape(n *varNode) {
	d := &u.gdbg
	if !tensorTypes[n.v.Type] || d.s == nil || d.sel < 0 || d.sel >= len(d.frames) || !isIdentName(n.v.Name) {
		return
	}
	expr := "str(tuple(" + n.v.Name + ".shape)) + ' ' + str(getattr(" + n.v.Name + ", 'dtype', getattr(" + n.v.Name + ", 'dtypes', '')))"
	if n.v.Type == "DataFrame" {
		expr = "str(" + n.v.Name + ".shape)"
	}
	s := d.s
	s.Evaluate(expr, d.frames[d.sel].ID, "watch", func(res string, _ int, err string) {
		if err != "" {
			return
		}
		u.post(func() { n.shape = strings.Trim(res, `'"`) })
	})
}

func isIdentName(s string) bool {
	for i, r := range s {
		if !(r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || i > 0 && r >= '0' && r <= '9') {
			return false
		}
	}
	return s != ""
}
