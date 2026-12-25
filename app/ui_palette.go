package main

import (
	"image"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/widget"

	"radgin/jupyter"
	"radgin/theme"
)

// ---------------------------------------------------------------- the command palette
//
// As in VS Code: Ctrl+Shift+P lists the commands (">"), Ctrl+P the folder's
// files; "@" lists the open file's functions and classes, ":" goes to a line.

type palItem struct {
	label, detail, kbd string
	run                func(gtx layout.Context)
}

type palette struct {
	open    bool
	ed      widget.Editor
	sel     int
	top     int
	focus   bool
	away    int
	rows    [14]widget.Clickable
	items   []palItem
	lastQ   string
	files   []string // relative to filesOf
	filesOf string
	walking bool
	ws      []wsSym // the "#" list: symbols of the folders (dropped when the palette closes)
	wsOf    string
	wsBusy  bool
	rename  string       // the name being renamed (F2), or ""
	weak    bool         // listing the weak problems
	askHint string       // askText: the question
	askFn   func(string) // askText: what to do with the answer
	choices []palItem    // pickFrom: the choices
}

const palRows = 14

func (u *UI) openPalette(prefix string) {
	p := &u.pal
	p.rename = ""
	p.weak = false
	p.askFn, p.askHint = nil, ""
	p.choices = nil
	p.open, p.focus, p.sel, p.top, p.lastQ = true, true, 0, 0, "\x00"
	p.ed.SingleLine, p.ed.Submit = true, true
	p.ed.SetText(prefix)
	p.ed.SetCaret(len(prefix), len(prefix))
	if prefix == "" {
		u.listFiles()
	}
}

// listFiles gathers the folder's files once (in the background).
func (u *UI) listFiles() {
	p := &u.pal
	roots := u.roots()
	key := u.rootsKey()
	if len(roots) == 0 || p.walking || p.filesOf == key {
		return
	}
	p.walking = true
	go func() {
		var out []string
		for ri, root := range roots {
			filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				if d.IsDir() {
					if path != root && skipDir(d.Name()) {
						return filepath.SkipDir
					}
					return nil
				}
				if len(out) >= 50000 {
					return filepath.SkipAll
				}
				if ri > 0 {
					out = append(out, path) // another folder of the workspace: the whole path
				} else if rel, err := filepath.Rel(root, path); err == nil {
					out = append(out, rel)
				}
				return nil
			})
		}
		u.post(func() {
			p.files, p.filesOf, p.walking, p.lastQ = out, key, false, "\x00"
		})
	}()
}

// skipDir: folders no one searches (tools' caches, dependencies, builds).
func skipDir(name string) bool {
	switch name {
	case ".git", ".hg", ".svn", "node_modules", "__pycache__", ".venv", "venv", ".mypy_cache", ".pytest_cache",
		".ruff_cache", ".idea", ".vscode", "target", "dist", "build", ".next", ".cache", "_backup":
		return true
	}
	return false
}

// fuzzy scores how well q's letters appear in order in s (higher is
// better); ok is false when they do not all appear.
func fuzzy(s, q string) (int, bool) {
	if q == "" {
		return 0, true
	}
	ls, lq := []rune(strings.ToLower(s)), []rune(strings.ToLower(q))
	score, j, last := 0, 0, -2
	for i := 0; i < len(ls) && j < len(lq); i++ {
		if ls[i] != lq[j] {
			continue
		}
		switch {
		case i == last+1:
			score += 5 // runs of letters
		case i == 0 || !unicode.IsLetter(ls[i-1]) && !unicode.IsDigit(ls[i-1]):
			score += 4 // the start of a word
		default:
			score++
		}
		last = i
		j++
	}
	if j < len(lq) {
		return 0, false
	}
	return score*100 - len(ls), true
}

// palCommands: every menu command, and a few more.
func (u *UI) palCommands() []palItem {
	var out []palItem
	for _, m := range u.barMenus() {
		for _, it := range m.items {
			if it.off {
				continue
			}
			it := it
			run := it.do
			if run == nil {
				c := it.c
				run = func(gtx layout.Context) { u.clickAction(gtx, c) }
			}
			out = append(out, palItem{label: m.title + ": " + it.text, kbd: it.kbd, run: run})
		}
	}
	out = append(out, u.extraCommands()...)
	return out
}

// clickAction does what pressing a menu item that has no action of its own does.
func (u *UI) clickAction(gtx layout.Context, c *widget.Clickable) {
	g := &u.gen
	gen := u.mode == modeGen
	switch c {
	case &u.bNew:
		if gen {
			u.genNew()
		} else {
			u.newFile()
		}
	case &u.bOpen:
		if gen {
			u.genOpenFile()
		} else {
			u.openFile()
		}
	case &u.bSave:
		if gen {
			u.genSave(false)
		} else {
			u.saveFile()
		}
	case &g.bOpenFolder:
		u.genOpenFolder()
	case &g.bSaveAs:
		u.genSave(true)
	case &g.bCloseTab:
		u.closeTab(g.cur)
	case &u.bSubmit:
		u.copyForSubmit(gtx)
	}
}

// extraCommands are commands with no menu item.
func (u *UI) extraCommands() []palItem {
	var out []palItem
	add := func(label, kbd string, f func()) {
		out = append(out, palItem{label: label, kbd: kbd, run: func(layout.Context) { f() }})
	}
	add(tr("表示: 設定を開く"), "", u.openSettings)
	add(tr("Radgin: 更新を確認"), "", u.checkUpdateNow)
	add(tr("表示: エディターを左右に分割"), "Ctrl+\\", func() { u.splitAs(false) })
	add(tr("表示: エディターを上下に分割"), "", func() { u.splitAs(true) })
	if u.splitEd.on {
		add(tr("表示: エディターの分割を閉じる"), "Ctrl+\\", u.closeSplit)
	}
	add(tr("表示: ログを表示"), "", u.showLog)
	add(tr("Python: インタープリターのパスを指定…"), "", func() {
		u.pickPythonPath(func(e jupyter.PyEnv) {
			u.S.PyEnv, u.stateDirty = e.Path, true
			u.status(trf("実行とデバッグに使う Python: %s", e.Label()), msgNormal)
		})
	})
	add(tr("Python: 手動で追加したパスを消す"), "", u.clearPyPaths)
	add(tr("Markdown: プレビューを横に表示"), "Ctrl+Shift+V", u.toggleMDPreview)
	add(tr("Typst: PDF のライブ プレビューを横に表示"), "Ctrl+Shift+V", u.toggleTypstPreview)
	add(tr("Typst: ライブ プレビューを固定（他のファイルに移っても残す）"), "", u.toggleTypstPin)
	add(tr("Typst: PDF に書き出す"), "", u.typstExport)
	add(tr("Typst: PNG に書き出す（1 ページ 1 枚）"), "", func() { u.typstExportAs(u.curTab(), "png") })
	add(tr("Typst: HTML に書き出す（試験中）"), "", func() { u.typstExportAs(u.curTab(), "html") })
	add(tr("Typst: Typst を入れる・最新版にする"), "", func() { u.askTypstInstall(nil) })
	add(tr("Typst: フォントを追加（ファイルを選ぶ）"), "", u.typstAddFontFile)
	add(tr("Typst: フォントを追加（フォルダーから）"), "", u.typstAddFontFolder)
	add(tr("Typst: 使えるフォントの一覧"), "", u.typstListFonts)
	add(tr("Typst: 追加したフォントのフォルダーを開く"), "", u.typstOpenFontDir)
	add(tr("表示: 折り返しの切り替え"), "", u.toggleWrap)
	add(tr("ファイル: 文字コードを指定して開き直す・保存"), "", u.chooseEncoding)
	add(tr("表示: Markdown のライブ表示の切り替え"), "", u.toggleLiveMD)
	add(tr("表示: 滑らかな描画（ディスプレイと同じ fps）の切り替え"), "", u.toggleSmoothFrames)
	add(tr("比較: 現在のファイルを最後のコミットと比較"), "", func() {
		if t := u.curTab(); t != nil && t.path != "" {
			u.diffWithHead(t.path)
		}
	})
	add(tr("比較: 現在のファイルを別のファイルと比較…"), "", u.diffWithChosen)
	add(tr("ファイル: ファイル名で開く"), "Ctrl+P", func() { u.openPalette("") })
	add(tr("移動: 行へ移動"), "Ctrl+G", func() { u.openPalette(":") })
	add(tr("ファイル: ワークスペースにフォルダーを追加"), "", u.genAddFolder)
	add(tr("ファイル: ワークスペースを保存"), "", u.saveWorkspace)
	add(tr("タスク: ビルドタスクを実行"), "Ctrl+Shift+B", u.runBuildTask)
	add(tr("ソリューション: ビルド"), "", u.buildSolution)
	add(tr("ソリューション: スタートアップ プロジェクトを選ぶ"), "", u.pickStartup)
	add(tr("タスク: タスクを実行…"), "", u.pickTaskToRun)
	add(tr("タスク: tasks.json を開く（なければ作る）"), "", u.openTasksFile)
	add(tr("デバッグ: 起動構成を選ぶ（launch.json）"), "", u.pickLaunch)
	add(tr("デバッグ: 条件付きブレークポイント…"), "", func() { u.editBreakpoint("cond") })
	add(tr("デバッグ: ログポイント…"), "", func() { u.editBreakpoint("log") })
	add(tr("デバッグ: ヒット回数…"), "", func() { u.editBreakpoint("hit") })
	add(tr("デバッグ: 関数ブレークポイント…"), "", u.pickFuncBreakpoints)
	add(tr("デバッグ: 例外で停止の切り替え"), "", u.toggleStopOnException)
	add(tr("デバッグ: プロセスにアタッチ"), "Ctrl+Alt+P", u.attachProcess)
	add(tr("デバッグ: launch.json を開く（なければ作る）"), "", u.openLaunchFile)
	add(tr("移動: 参照を検索"), "Shift+F12", u.findRefs)
	add(tr("移動: 次の問題へ"), "Alt+F8", func() { u.nextProblem(1) })
	add(tr("移動: 前の問題へ"), "Shift+Alt+F8", func() { u.nextProblem(-1) })
	add(tr("移動: 進む"), "Alt+→", u.jumpForward)
	add(tr("移動: 戻る"), "Alt+←", u.jumpBack)
	add(tr("移動: 最後の編集位置へ"), "", u.goLastEdit)
	add(tr("編集: コードの整理（未使用 import・行末の空白・整形）"), "", u.cleanupCmd)
	add(tr("編集: ローカル履歴（保存した版を見る・戻す）"), "", u.showHistory)
	add(tr("編集: 最後の一括置換を元に戻す"), "", u.undoBatch)
	add(tr("移動: C# の型ブラウザー（DLL の型を開く）"), "", u.pickType)
	add(tr("表示: Zen モードの切り替え"), "Ctrl+K Z", u.toggleZen)
	add(tr("表示: エディターを中央に寄せる"), "", u.toggleCentered)
	add(tr("表示: ズームを大きく"), "Ctrl+=", func() { u.zoom(1) })
	add(tr("表示: ズームを小さく"), "Ctrl+-", func() { u.zoom(-1) })
	add(tr("表示: ズームをもとに戻す"), "Ctrl+0", func() { u.zoom(0) })
	add(tr("表示: 問題パネルを開く"), "Ctrl+Shift+M", u.showProblems)
	add(tr("選択: 選択範囲を拡大"), "Shift+Alt+→", func() { u.cur().ExpandSelection() })
	add(tr("選択: 選択範囲を縮小"), "Shift+Alt+←", func() { u.cur().ShrinkSelection() })
	add(tr("移動: ファイル内の関数・クラスへ移動"), "", func() { u.openPalette("@") })
	add(tr("移動: フォルダー内の関数・クラスへ移動"), "Ctrl+T", func() { u.openPalette("#") })
	add(tr("表示: タスク一覧（TODO・FIXME）"), "", u.openTaskList)
	add(tr("表示: フォルダー内を検索"), "Ctrl+Shift+F", u.openSearch)
	add(tr("表示: アウトライン"), "", func() { u.showSide(sideOutline) })
	add(tr("表示: ソース管理"), "", func() { u.showSide(sideGit) })
	add(tr("編集: 名前の変更"), "F2", u.openRename)
	add(tr("編集: クイック フィックス（import を追加）"), "Ctrl+.", u.quickFix)
	add(tr("編集: ドキュメントの整形"), "Shift+Alt+F", u.formatCmd)
	add(tr("表示: 折りたたむ"), "Ctrl+Shift+[", func() { u.foldCmd(true) })
	add(tr("表示: 展開する"), "Ctrl+Shift+]", func() { u.foldCmd(false) })
	add(tr("表示: すべて折りたたむ"), "", func() { u.foldAll(true) })
	add(tr("表示: すべて展開する"), "", func() { u.foldAll(false) })
	add(tr("ML: Python の環境チェック（バージョン・CUDA・GPU）"), "", u.envCheck)
	add(tr("AtCoder: 苦手な問題の一覧"), "", func() { u.openPalette(""); u.pal.weak = true; u.pal.lastQ = "\x00" })
	out = append(out, u.sshCommands()...)
	out = append(out, u.rgxCommands()...)
	return out
}

// refreshPalette works out the items for the query when it changed.
func (u *UI) refreshPalette() {
	p := &u.pal
	q := p.ed.Text()
	if q == p.lastQ {
		return
	}
	p.lastQ, p.sel, p.top = q, 0, 0
	type scored struct {
		it palItem
		s  int
	}
	var all []scored
	addAll := func(items []palItem, query string) {
		for _, it := range items {
			if s, ok := fuzzy(it.label, query); ok {
				all = append(all, scored{it, s})
			}
		}
	}
	if p.rename != "" {
		old, nw := p.rename, strings.TrimSpace(q)
		if ed := u.cur(); ed != nil && nw != "" {
			n := ed.RenameCount(old)
			all = append(all, scored{palItem{label: trf("「%s」を「%s」に変更（%d か所）", old, nw, n), run: func(layout.Context) { ed.Rename(old, nw) }}, 0})
		}
	}
	if p.askFn != nil {
		if s := strings.TrimSpace(q); s != "" {
			fn := p.askFn
			all = append(all, scored{palItem{label: tr("決定: ") + s, run: func(layout.Context) { fn(s) }}, 0})
		}
	}
	switch {
	case p.rename != "":
	case p.askFn != nil:
	case p.choices != nil:
		addAll(p.choices, strings.TrimSpace(q))
	case p.weak:
		addAll(u.weakItems(), strings.TrimSpace(q))
	case strings.HasPrefix(q, ">"):
		addAll(u.palCommands(), strings.TrimSpace(q[1:]))
	case strings.HasPrefix(q, ":"):
		n, err := strconv.Atoi(strings.TrimSpace(q[1:]))
		if ed := u.cur(); ed != nil {
			label := tr("行番号を入力してください")
			if err == nil {
				label = trf("%d 行目へ移動", n)
			}
			all = append(all, scored{palItem{label: label, run: func(layout.Context) {
				if err == nil {
					u.pushJump()
					ed.JumpTo(n-1, 0)
				}
			}}, 0})
		}
	case strings.HasPrefix(q, "@"):
		addAll(u.symbolItems(), strings.TrimSpace(q[1:]))
	case strings.HasPrefix(q, "#"):
		addAll(u.workspaceSymbolItems(), strings.TrimSpace(q[1:]))
	default:
		u.listFiles()
		root := u.gen.root
		qq := strings.TrimSpace(q)
		for _, f := range p.files {
			// the name counts most; the folder helps
			s, ok := fuzzy(filepath.Base(f), qq)
			if !ok {
				s2, ok2 := fuzzy(f, qq)
				if !ok2 {
					continue
				}
				s = s2 - 1000
			}
			f := f
			detail := filepath.Dir(f)
			if filepath.IsAbs(f) {
				detail = u.shortPath(filepath.Dir(f))
			}
			all = append(all, scored{palItem{label: filepath.Base(f), detail: detail, run: func(layout.Context) {
				if filepath.IsAbs(f) {
					u.openPath(f)
					return
				}
				u.openPath(filepath.Join(root, f))
			}}, s})
			if qq == "" && len(all) >= 200 {
				break
			}
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].s > all[j].s })
	if len(all) > 500 {
		all = all[:500]
	}
	p.items = p.items[:0]
	for _, a := range all {
		p.items = append(p.items, a.it)
	}
}

func (u *UI) runPalette(gtx layout.Context, i int) {
	p := &u.pal
	if i < 0 || i >= len(p.items) {
		return
	}
	it := p.items[i]
	p.open = false
	if ed := u.cur(); ed != nil {
		gtx.Execute(key.FocusCmd{Tag: ed})
	}
	it.run(gtx)
}

func (u *UI) paletteView(gtx layout.Context) {
	p := &u.pal
	closeOnAway(gtx, &p.away, &p.open)
	if !p.open {
		return
	}
	for {
		ev, ok := gtx.Event(
			key.Filter{Focus: &p.ed, Name: key.NameUpArrow},
			key.Filter{Focus: &p.ed, Name: key.NameDownArrow},
			key.Filter{Focus: &p.ed, Name: key.NamePageUp},
			key.Filter{Focus: &p.ed, Name: key.NamePageDown},
		)
		if !ok {
			break
		}
		if k, ok := ev.(key.Event); ok && k.State == key.Press {
			switch k.Name {
			case key.NameUpArrow:
				p.sel--
			case key.NameDownArrow:
				p.sel++
			case key.NamePageUp:
				p.sel -= palRows
			case key.NamePageDown:
				p.sel += palRows
			}
		}
	}
	if _, submitted := editorChanged(gtx, &p.ed); submitted {
		if u.osuPalette(p.ed.Text()) {
			p.open = false
			return
		}
		u.refreshPalette()
		u.runPalette(gtx, p.sel)
		return
	}
	u.refreshPalette()
	p.sel = min(max(p.sel, 0), max(len(p.items)-1, 0))
	if p.sel < p.top {
		p.top = p.sel
	} else if p.sel >= p.top+palRows {
		p.top = p.sel - palRows + 1
	}
	for i := range p.rows {
		if p.rows[i].Clicked(gtx) {
			u.runPalette(gtx, p.top+i)
			return
		}
	}
	size := gtx.Constraints.Max
	// presses outside close it
	st := clip.Rect{Max: size}.Push(gtx.Ops)
	eventArea(gtx, &p.away)
	st.Pop()

	w := min(gtx.Dp(620), size.X-gtx.Dp(40))
	x := (size.X - w) / 2
	y := u.bodyTop + gtx.Dp(6)
	rowH := gtx.Dp(28)
	n := min(len(p.items)-p.top, palRows)
	h := gtx.Dp(44) + max(n, 1)*rowH + gtx.Dp(6)
	defer op.Offset(image.Pt(x, y)).Push(gtx.Ops).Pop()
	r := image.Rect(0, 0, w, h)
	theme.FillRound(gtx, r.Add(image.Pt(0, gtx.Dp(2))), gtx.Dp(6), theme.Alpha(theme.RGB(0), 0x60))
	theme.FillRound(gtx, r, gtx.Dp(6), theme.Bg2)
	theme.StrokeRound(gtx, r, gtx.Dp(6), 1, theme.Line2)
	// clicks inside stay inside
	inner := clip.Rect(r).Push(gtx.Ops)
	eventArea(gtx, p)
	inner.Pop()
	if p.focus {
		p.focus = false
		gtx.Execute(key.FocusCmd{Tag: &p.ed})
	}
	hint := tr("ファイル名で探す（> コマンド、@ 関数・クラス、: 行番号）")
	if p.rename != "" {
		hint = tr("新しい名前")
	} else if p.askFn != nil || p.choices != nil {
		hint = p.askHint
	}
	theme.At(gtx, gtx.Dp(8), gtx.Dp(7), func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Max.X = w - gtx.Dp(16)
		return u.field(gtx, &p.ed, fieldOpt{size: 13, hint: hint})
	})
	if len(p.items) == 0 {
		msg := tr("見つかりません")
		if p.walking {
			msg = tr("ファイルを集めています…")
		} else if u.gen.root == "" && !strings.HasPrefix(p.ed.Text(), ">") && !strings.HasPrefix(p.ed.Text(), "@") && !strings.HasPrefix(p.ed.Text(), "#") && !strings.HasPrefix(p.ed.Text(), ":") {
			msg = tr("フォルダーを開くと、ファイル名で探せます（> でコマンド）")
		}
		theme.At(gtx, gtx.Dp(14), gtx.Dp(44)+gtx.Dp(6), func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg3, msg)
		})
		return
	}
	for i := 0; i < n; i++ {
		it := p.items[p.top+i]
		ry := gtx.Dp(44) + i*rowH
		row := image.Rect(gtx.Dp(4), ry, w-gtx.Dp(4), ry+rowH)
		theme.At(gtx, row.Min.X, row.Min.Y, func(gtx layout.Context) layout.Dimensions {
			return p.rows[i].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				sz := row.Size()
				if p.top+i == p.sel {
					theme.FillRound(gtx, image.Rectangle{Max: sz}, gtx.Dp(4), theme.RGB(0x2c3446))
				} else if p.rows[i].Hovered() {
					theme.FillRound(gtx, image.Rectangle{Max: sz}, gtx.Dp(4), theme.Bg3)
				}
				d := theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, u.f.Shaper, u.f.UI, 13, theme.Fg, it.label)
				})
				ty := (sz.Y - d.Size.Y) / 2
				theme.At(gtx, gtx.Dp(10), ty, func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, u.f.Shaper, u.f.UI, 13, theme.Fg, it.label)
				})
				if it.detail != "" && it.detail != "." {
					theme.At(gtx, gtx.Dp(10)+d.Size.X+gtx.Dp(10), ty+gtx.Dp(1), func(gtx layout.Context) layout.Dimensions {
						return theme.Label(gtx, u.f.Shaper, u.f.UI, 11.5, theme.Fg3, it.detail)
					})
				}
				if it.kbd != "" {
					kd := theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions {
						return theme.Label(gtx, u.f.Shaper, u.f.Mono, 11.5, theme.Fg3, it.kbd)
					})
					theme.At(gtx, sz.X-kd.Size.X-gtx.Dp(10), (sz.Y-kd.Size.Y)/2, func(gtx layout.Context) layout.Dimensions {
						return theme.Label(gtx, u.f.Shaper, u.f.Mono, 11.5, theme.Fg3, it.kbd)
					})
				}
				pointer.CursorPointer.Add(gtx.Ops)
				return layout.Dimensions{Size: sz}
			})
		})
	}
}

// eventArea makes the current clip area deliver pointer events to tag.
func eventArea(gtx layout.Context, tag event.Tag) { event.Op(gtx.Ops, tag) }

// openRename asks for a new name for the name at the caret (F2).
func (u *UI) openRename() {
	ed := u.cur()
	if ed == nil {
		return
	}
	name := ed.IdentAtCaret()
	if name == "" {
		return
	}
	u.openPalette(name)
	u.pal.rename = name
	u.pal.ed.SetCaret(len(name), 0)
}

// askText asks for a line of text in the palette's box.
func (u *UI) askText(hint, initial string, fn func(string)) {
	u.openPalette(initial)
	u.pal.askHint, u.pal.askFn = hint, fn
}

// pickFrom shows a list of choices in the palette.
func (u *UI) pickFrom(hint string, items []palItem) {
	u.openPalette("")
	u.pal.askHint, u.pal.choices = hint, items
}
