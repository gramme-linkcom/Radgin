package main

import (
	"time"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
	"radgin/editor"
)

// The menu bar in the title bar, laid out like VS Code's: ファイル, 編集,
// 選択, 表示, 実行, ヘルプ. Once one menu is open, hovering another title
// switches to it.

type barMenu struct {
	title string
	items []menuItem
}

// activeEditor is the editor that menu commands act on.
func (u *UI) activeEditor() *editor.CodeEditor {
	if u.mode == modeGen {
		return u.cur()
	}
	return u.ed
}

// btn gives the clickable kept for one menu item.
func (u *UI) btn(id string) *widget.Clickable {
	tb := &u.tb
	if tb.itemBtns == nil {
		tb.itemBtns = map[string]*widget.Clickable{}
	}
	c := tb.itemBtns[id]
	if c == nil {
		c = new(widget.Clickable)
		tb.itemBtns[id] = c
	}
	return c
}

func (u *UI) barMenus() []barMenu {
	ed := u.activeEditor()
	act := func(f func()) func(layout.Context) {
		return func(gtx layout.Context) {
			f()
			if ed != nil {
				gtx.Execute(key.FocusCmd{Tag: ed})
			}
		}
	}
	// the editor's own commands, as in its right-click menu
	edItem := func(menu, text string, sep bool) menuItem {
		it := menuItem{c: u.btn(menu + text), text: text, sep: sep, off: true}
		if ed == nil {
			return it
		}
		for _, m := range ed.MenuItems() {
			if m.Text == text {
				do := m.Do
				it.kbd, it.off = m.Kbd, !m.Enabled
				it.do = func(gtx layout.Context) {
					do(gtx)
					gtx.Execute(key.FocusCmd{Tag: ed})
				}
			}
		}
		return it
	}
	item := func(menu, text, kbd string, sep bool, f func()) menuItem {
		return menuItem{c: u.btn(menu + text), text: text, kbd: kbd, sep: sep, do: act(f)}
	}
	quit := item("f", "終了", "Alt+F4", true, func() { u.w.Perform(system.ActionClose) })
	quit.do = func(layout.Context) { u.w.Perform(system.ActionClose) }
	autoSave := item("f", "自動保存", "", false, u.toggleAutoSave)
	autoSave.check = u.cfg.AutoSave
	wrapItem := item("v", "折り返し", "", true, u.toggleWrap)
	wrapItem.check = u.cfg.WordWrap
	zenItem := item("v", "Zen モード", "Ctrl+K Z", true, u.toggleZen)
	zenItem.check = u.zen
	centerItem := item("v", "エディターを中央に寄せる", "", false, u.toggleCentered)
	centerItem.check = u.S.Centered
	cpMode := item("v", "競プロモード", "", true, func() { u.setMode(modeCP) })
	cpMode.check = u.mode == modeCP
	genMode := item("v", "汎用モード", "", false, func() { u.setMode(modeGen) })
	genMode.check = u.mode == modeGen
	liveItem := item("v", "Markdown のライブ表示", "", false, u.toggleLiveMD)
	liveItem.check = !u.cfg.NoLiveMarkdown

	var file []menuItem
	if u.mode == modeGen {
		g := &u.gen
		file = []menuItem{
			{c: &u.bNew, text: "新しいファイル", kbd: "Ctrl+N"},
			item("f", "新しい Jupyter Notebook…", "", false, u.newNotebook),
			item("f", "新規プロジェクト…", "", false, u.newProject),
			{c: &u.bOpen, text: "ファイルを開く…", kbd: "Ctrl+O", sep: true},
			{c: &g.bOpenFolder, text: "フォルダーを開く…", kbd: "Ctrl+Shift+O"},
			item("f", "ワークスペースにフォルダーを追加…", "", false, u.genAddFolder),
			item("f", "ワークスペースを保存…", "", false, u.saveWorkspace),
			{c: &u.bSave, text: "保存", kbd: "Ctrl+S", sep: true},
			{c: &g.bSaveAs, text: "名前を付けて保存…", kbd: "Ctrl+Shift+S"},
			item("f", "文字コード…", "", false, u.chooseEncoding),
			item("f", "既定のアプリに設定…", "", false, u.setDefaultApp),
			autoSave,
			{c: &g.bCloseTab, text: "エディターを閉じる", kbd: "Ctrl+W", sep: true},
			item("f", "設定", "", true, u.openSettings),
			quit,
		}
	} else {
		file = []menuItem{
			{c: &u.bNew, text: "新規", kbd: "Ctrl+N"},
			{c: &u.bOpen, text: "開く…", kbd: "Ctrl+O"},
			{c: &u.bSave, text: "保存", kbd: "Ctrl+S", sep: true},
			autoSave,
			{c: &u.bSubmit, text: "提出用にコピー", kbd: "Ctrl+Shift+C"},
			item("f", "設定", "", true, u.openSettings),
			quit,
		}
	}
	menus := []barMenu{
		{"ファイル", file},
		{"編集", []menuItem{
			edItem("e", "元に戻す", false),
			edItem("e", "やり直し", false),
			edItem("e", "切り取り", true),
			edItem("e", "コピー", false),
			edItem("e", "貼り付け", false),
			item("e", "検索", "Ctrl+F", true, func() { u.openFind(false) }),
			item("e", "置換", "Ctrl+H", false, func() { u.openFind(true) }),
			edItem("e", "行コメントの切り替え", true),
			item("e", "クイック フィックス（import を追加）", "Ctrl+.", false, u.quickFix),
			item("e", "ドキュメントの整形", "Shift+Alt+F", false, u.formatCmd),
			item("e", "コードの整理（未使用 import・行末の空白）", "", false, u.cleanupCmd),
			item("e", "ローカル履歴…", "", true, u.showHistory),
			item("e", "最後の一括置換を元に戻す", "", false, u.undoBatch),
		}},
		{"選択", []menuItem{
			edItem("s", "すべて選択", false),
			edItem("s", "行を複製", true),
			item("s", "選択範囲を拡大", "Shift+Alt+→", true, func() { u.cur().ExpandSelection() }),
			item("s", "選択範囲を縮小", "Shift+Alt+←", false, func() { u.cur().ShrinkSelection() }),
		}},
		{"表示", []menuItem{
			item("v", "検索", "Ctrl+F", false, func() { u.openFind(false) }),
			item("v", "折りたたむ", "Ctrl+Shift+[", true, func() { u.foldCmd(true) }),
			item("v", "展開する", "Ctrl+Shift+]", false, func() { u.foldCmd(false) }),
			item("v", "すべて折りたたむ", "", false, func() { u.foldAll(true) }),
			item("v", "すべて展開する", "", false, func() { u.foldAll(false) }),
			item("v", "問題", "Ctrl+Shift+M", true, u.showProblems),
			item("v", "次の問題へ", "Alt+F8", false, func() { u.nextProblem(1) }),
			item("v", "前の問題へ", "Shift+Alt+F8", false, func() { u.nextProblem(-1) }),
			item("v", "最後の編集位置へ", "", false, u.goLastEdit),
			item("v", "C# の型ブラウザー…", "", false, u.pickType),
			item("v", "フォルダー内のシンボルへ移動", "Ctrl+T", false, func() { u.openPalette("#") }),
			item("v", "タスク一覧（TODO・FIXME）", "", false, u.openTaskList),
			zenItem,
			centerItem,
			item("v", "ズームを大きく", "Ctrl+=", true, func() { u.zoom(1) }),
			item("v", "ズームを小さく", "Ctrl+-", false, func() { u.zoom(-1) }),
			item("v", "ズームをもとに戻す", "Ctrl+0", false, func() { u.zoom(0) }),
			cpMode,
			genMode,
			wrapItem,
			liveItem,
		}},
	}
	if u.mode == modeGen {
		lr := item("v", "エディターを左右に分割", "Ctrl+\\", true, func() { u.splitAs(false) })
		lr.check = u.splitEd.on && !u.S.SplitVert
		tb := item("v", "エディターを上下に分割", "", false, func() { u.splitAs(true) })
		tb.check = u.splitEd.on && u.S.SplitVert
		menus[3].items = append(menus[3].items, lr, tb, item("v", "ログ", "", true, u.showLog))
	}
	if u.mode == modeGen {
		gd := u.gdbg.active
		gp := gd && u.gdbg.paused
		exc := item("r", "例外で停止", "", false, u.toggleStopOnException)
		exc.check = u.S.StopOnException
		run := []menuItem{
			item("r", "デバッグの開始", "F5", false, u.startGenDebug),
			item("r", "デバッグなしで実行", "Ctrl+F5", false, u.runActiveFile),
			item("r", "プロセスにアタッチ…", "Ctrl+Alt+P", false, u.attachProcess),
			item("r", "デバッグの停止", "Shift+F5", false, func() { u.dbgCmd("stop") }),
			item("r", "続行", "F5", true, func() { u.dbgCmd("continue") }),
			item("r", "ステップ オーバー", "F10", false, func() { u.dbgCmd("next") }),
			item("r", "ステップ イン", "F11", false, func() { u.dbgCmd("stepIn") }),
			item("r", "ステップ アウト", "Shift+F11", false, func() { u.dbgCmd("stepOut") }),
			item("r", "一時停止", "F6", false, func() { u.dbgCmd("pause") }),
			item("r", "ブレークポイントの切り替え", "F9", true, func() {
				if t := u.curTab(); t != nil && t.nb == nil {
					t.ed.ToggleBreakpointAtCaret()
				}
			}),
			item("r", "条件付きブレークポイント…", "", false, func() { u.editBreakpoint("cond") }),
			item("r", "ログポイント…", "", false, func() { u.editBreakpoint("log") }),
			item("r", "ヒット回数…", "", false, func() { u.editBreakpoint("hit") }),
			item("r", "関数ブレークポイント…", "", false, u.pickFuncBreakpoints),
			exc,
			item("r", "プロジェクトをビルド", "", true, u.buildProject),
			item("r", "ビルドタスクを実行（tasks.json）", "Ctrl+Shift+B", false, u.runBuildTask),
			item("r", "タスクを実行…", "", false, u.pickTaskToRun),
			item("r", "起動構成を選ぶ（launch.json）", "", true, u.pickLaunch),
		}
		run[0].off, run[2].off = gd || u.gdbg.starting, !gd
		run[3].off, run[4].off, run[5].off, run[6].off, run[7].off = !gp, !gp, !gp, !gp, !gd || gp
		menus = append(menus, barMenu{"実行", run})
	}
	if u.mode == modeCP {
		d := u.dbg.active
		run := []menuItem{
			item("r", "テスト", "F5", false, func() { u.runTests(nil) }),
			item("r", "実行", "F6", false, u.runCustom),
			item("r", "ビルド", "F7", false, u.build),
			item("r", "デバッグの開始", "F8", true, func() { u.startDebug(nil) }),
			item("r", "デバッグの停止", "Shift+F5", false, func() { go u.eng.DebugStop() }),
			item("r", "ブレークポイントの切り替え", "F9", true, func() { u.ed.ToggleBreakpointAtCaret() }),
			item("r", "条件付きブレークポイント…", "", false, func() { u.editBreakpoint("cond") }),
			item("r", "ログポイント…", "", false, func() { u.editBreakpoint("log") }),
			item("r", "ヒット回数…", "", false, func() { u.editBreakpoint("hit") }),
		}
		run[0].off, run[1].off, run[3].off, run[4].off = d, d, d, !d
		menus = append(menus, barMenu{"実行", run})
	}
	menus = append(menus, barMenu{"ターミナル", []menuItem{
		{c: u.btn("t新しいターミナル"), text: "新しいターミナル", kbd: "Ctrl+Shift+@", do: func(gtx layout.Context) {
			if u.mode != modeGen {
				u.setMode(modeGen)
			}
			u.bottomTab = bottomTerminal
			if s := u.newTerminal(""); s != nil {
				gtx.Execute(key.FocusCmd{Tag: s})
			}
		}},
		{c: u.btn("tターミナルの表示切替"), text: "ターミナルの表示切り替え", kbd: "Ctrl+@", do: func(gtx layout.Context) {
			if u.mode != modeGen {
				u.setMode(modeGen)
			}
			u.toggleTerminal(gtx)
		}},
		{c: u.btn("tアクティブなファイルの実行"), text: "アクティブなファイルの実行", kbd: "Ctrl+F5", sep: true, off: u.mode != modeGen || u.curTab() == nil, do: func(layout.Context) { u.runActiveFile() }},
	}})
	menus = append(menus, barMenu{"ヘルプ", []menuItem{
		item("h", "更新を確認…", "", false, u.checkUpdateNow),
		item("h", "バージョン情報", "", false, func() { u.about.open = true }),
	}})
	return menus
}

// menuBar draws the menu titles and the open menu.
func (u *UI) menuBar(gtx layout.Context) layout.Dimensions {
	tb := &u.tb
	menus := u.barMenus()
	if len(menus) > len(tb.barBtns) {
		menus = menus[:len(tb.barBtns)]
	}
	// While a menu is open, the area that takes presses outside it covers
	// the titles too: it closes the menu on a press, and moving over
	// another title switches to that title's menu.
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &tb.menuAway, Kinds: pointer.Press | pointer.Move})
		if !ok {
			break
		}
		pe, ok := ev.(pointer.Event)
		if !ok || !tb.menuOpen {
			continue
		}
		if pe.Kind == pointer.Press {
			u.closeBarMenu(gtx)
			continue
		}
		// the area is placed at the open title's corner
		x, y := tb.titleX[tb.bar]+int(pe.Position.X), int(pe.Position.Y)
		if y < 0 || y >= tb.titleH {
			continue
		}
		for j := range menus {
			if x >= tb.titleX[j] && x < tb.titleX[j]+tb.titleW[j] && j != tb.bar {
				tb.bar = j
				gtx.Execute(op.InvalidateCmd{})
			}
		}
	}
	u.barMenuKeys(gtx, len(menus))
	var children []layout.FlexChild
	titleX := 0
	for i, m := range menus {
		i, m := i, m
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			b := &tb.barBtns[i]
			if b.Clicked(gtx) {
				tb.menuOpen = !(tb.menuOpen && tb.bar == i) && !(tb.bar == i && gtx.Now.Sub(tb.closedAt) < 600*time.Millisecond)
				tb.bar = i
				if tb.menuOpen { // keys go to the menu: Esc, ← →
					gtx.Execute(key.FocusCmd{Tag: &tb.menuAway})
				}
			}
			open := tb.menuOpen && tb.bar == i
			dims := u.button(gtx, b, btnOpt{text: m.title, h: 26, textSz: 12.5, active: open})
			// the children are laid out left to right, one after another
			tb.titleX[i], tb.titleW[i], tb.titleH = titleX, dims.Size.X, dims.Size.Y
			titleX += dims.Size.X
			if open {
				w := gtx.Dp(200)
				for _, it := range m.items {
					w = max(w, gtx.Dp(80)+gtx.Dp(unit.Dp(len([]rune(it.text))*13+len(it.kbd)*7)))
				}
				u.dropdown(gtx, dims, &tb.menuAway, w, m.items)
			}
			return dims
		}))
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
}

// closeBarMenu closes the open menu and gives the keys back to the editor.
func (u *UI) closeBarMenu(gtx layout.Context) {
	tb := &u.tb
	tb.menuOpen = false
	tb.closedAt = gtx.Now // a press on the open menu's own title only closes it
	if ed := u.activeEditor(); ed != nil {
		gtx.Execute(key.FocusCmd{Tag: ed})
	}
	gtx.Execute(op.InvalidateCmd{})
}

// barMenuKeys: while a menu is open, Esc closes it and ← → move to the
// menu beside it, as in VS Code.
func (u *UI) barMenuKeys(gtx layout.Context, n int) {
	tb := &u.tb
	for {
		ev, ok := gtx.Event(
			key.Filter{Focus: &tb.menuAway, Name: key.NameEscape},
			key.Filter{Focus: &tb.menuAway, Name: key.NameLeftArrow},
			key.Filter{Focus: &tb.menuAway, Name: key.NameRightArrow},
		)
		if !ok {
			break
		}
		ke, ok := ev.(key.Event)
		if !ok || ke.State != key.Press || !tb.menuOpen || n == 0 {
			continue
		}
		switch ke.Name {
		case key.NameEscape:
			u.closeBarMenu(gtx)
		case key.NameLeftArrow:
			tb.bar = (tb.bar + n - 1) % n
		case key.NameRightArrow:
			tb.bar = (tb.bar + 1) % n
		}
		gtx.Execute(op.InvalidateCmd{})
	}
	// closed some other way (a shortcut, a menu item) while it had the keys
	if !tb.menuOpen && gtx.Focused(&tb.menuAway) {
		if ed := u.activeEditor(); ed != nil {
			gtx.Execute(key.FocusCmd{Tag: ed})
		}
	}
}
