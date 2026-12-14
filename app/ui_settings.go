package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"math"
	"radgin/i18n"
	"slices"
	"strconv"
	"strings"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"

	"radgin/core"
	"radgin/sense"
	"radgin/theme"
)

func snippetsJSON(s []core.Snippet) string { return prettyJSON(s) }

func lintToolsJSON(ts []core.LintTool) string {
	if len(ts) == 0 {
		return "[]"
	}
	return prettyJSON(ts)
}

func lspServersJSON(ss []core.LSPServer) string {
	if len(ss) == 0 {
		return "[]"
	}
	return prettyJSON(ss)
}

// lspOpt is a language's checkbox in the settings.
type lspOpt struct {
	lang  core.LSPLang
	on    widget.Bool
	found string // its server, or which to install
}

// lspRow is the checkboxes turning the language servers on.
func (u *UI) lspRow(gtx layout.Context) layout.Dimensions {
	var kids []layout.FlexChild
	for _, o := range u.sLSP {
		kids = append(kids, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return u.checkbox(gtx, &o.on, o.lang.Name+"　— "+o.found)
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
}

func prettyJSON(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	enc.Encode(v)
	return strings.TrimSpace(b.String())
}

func (u *UI) saveSettings() {
	s := u.cfg
	s.Compiler = strings.TrimSpace(u.sEd["compiler"].Text())
	s.Flags = u.sEd["flags"].Text()
	s.DebugFlags = u.sEd["debugFlags"].Text()
	s.GDB = strings.TrimSpace(u.sEd["gdb"].Text())
	s.DotnetConfig = strings.TrimSpace(u.sEd["dotnetConfig"].Text())
	tl, err := strconv.Atoi(strings.TrimSpace(u.sEd["tl"].Text()))
	if err != nil || tl < 100 {
		u.sErr = tr("時間制限は 100 以上の整数で指定してください")
		return
	}
	fs, err := strconv.Atoi(strings.TrimSpace(u.sEd["font"].Text()))
	if err != nil || fs < 8 || fs > 40 {
		u.sErr = tr("フォントサイズは 8〜40 で指定してください")
		return
	}
	tfs, err := strconv.Atoi(strings.TrimSpace(u.sEd["termFont"].Text()))
	if err != nil || tfs < 8 || tfs > 40 {
		u.sErr = tr("ターミナルの文字の大きさは 8〜40 で指定してください")
		return
	}
	s.TimeLimitMs, s.FontSize, s.TermFontSize = tl, fs, tfs
	s.CodeFont = strings.TrimSpace(u.sEd["codeFont"].Text())
	s.UIFont = strings.TrimSpace(u.sEd["uiFont"].Text())
	for _, n := range []string{s.CodeFont, s.UIFont} {
		if _, ok := theme.FindFont(n, 400); n != "" && !ok {
			u.sErr = trf("フォント「%s」が見つかりません", n)
			return
		}
	}
	fontChanged := s.CodeFont != u.cfg.CodeFont || s.UIFont != u.cfg.UIFont
	s.Template = u.sEd["template"].Text()
	var sn []core.Snippet
	if err := json.Unmarshal([]byte(u.sEd["snippets"].Text()), &sn); err != nil {
		u.sErr = tr("スニペットの JSON が読めません: ") + err.Error()
		return
	}
	s.Snippets = sn
	var lt []core.LintTool
	if err := json.Unmarshal([]byte(u.sEd["lintTools"].Text()), &lt); err != nil {
		u.sErr = tr("外部チェッカーの JSON が読めません: ") + err.Error()
		return
	}
	if err := core.CheckLintTools(lt); err != nil {
		u.sErr = tr("外部チェッカー: ") + err.Error()
		return
	}
	if len(lt) == 0 {
		lt = nil
	}
	s.LintTools = lt
	var ls []core.LSPServer
	if err := json.Unmarshal([]byte(u.sEd["lspServers"].Text()), &ls); err != nil {
		u.sErr = tr("言語サーバーの JSON が読めません: ") + err.Error()
		return
	}
	if err := core.CheckLSPServers(ls); err != nil {
		u.sErr = tr("言語サーバー: ") + err.Error()
		return
	}
	if len(ls) == 0 {
		ls = nil
	}
	s.LSPServers = ls
	s.LSPOn = nil
	for _, o := range u.sLSP {
		if o.on.Value {
			s.LSPOn = append(s.LSPOn, o.lang.ID)
		}
	}
	s.UsePCH = u.sPCH.Value
	s.UseClangd = u.sClangd.Value
	s.NoLiveCheck = !u.sLive.Value
	s.Radgix = u.sRadgix.Value
	s.Language = u.sLang
	s.NoDiscord = !u.sDiscord.Value
	s.NoGPU = !u.sGPU.Value
	s.NoNotify = !u.sNotify.Value
	s.ExpandACL = u.sACL.Value
	s.NoMinimap = !u.sMinimap.Value
	s.NoAutoImport = !u.sAutoImport.Value
	s.FormatOnSave = u.sFormatSave.Value
	s.NoSticky = !u.sSticky.Value
	s.NoBracketColors, s.NoIndentGuides, s.NoRefLens = !u.sBracket.Value, !u.sGuides.Value, !u.sLens.Value
	s.WordWrap = u.sWrap.Value
	s.NoLiveMarkdown = !u.sLiveMD.Value
	s.NoUpdateCheck = !u.sUpdate.Value
	s.AutoSave = u.sAutoSave.Value
	s.Clangd = strings.TrimSpace(u.sEd["clangd"].Text())
	if s.UseClangd && core.FindClangd(s.Clangd) == "" {
		u.sErr = tr("clangd が見つかりません。LLVM をインストールするか、clangd.exe のパスを指定してください")
		return
	}
	clangdChanged := s.UseClangd != u.cfg.UseClangd || s.Clangd != u.cfg.Clangd || s.Flags != u.cfg.Flags
	s.AtCoderSession = cleanSession(u.sEd["session"].Text())
	if err := u.eng.SaveSettings(s); err != nil {
		u.sErr = err.Error()
		return
	}
	u.cfg = s
	sense.SetConfiguration(s.DotnetConfig)
	if clangdChanged {
		u.stopClangd()
		u.applyClangdSetting()
	}
	if !u.liveCheckOn() && !s.UseClangd {
		u.ed.SetLiveDiagnostics(nil)
	}
	u.lintGen++ // choose the external checkers again
	u.lspGen++  // and the language servers; one that failed may start now
	for _, in := range u.lsps {
		in.failed, in.crashes = false, 0
	}
	for _, t := range u.gen.tabs {
		u.attachLSP(t)
	}
	if s.NoLiveCheck {
		for _, t := range u.gen.tabs {
			u.stopTabLint(t)
		}
	}
	u.lc.doneVer = -1 // check again with the new flags
	u.applyFontSize()
	u.settingsOpen = false
	u.applyLanguage(s.Language)
	u.status(tr("設定を保存しました"), msgNormal)
	if s.Radgix != (u.rgx != nil) {
		u.status(tr("設定を保存しました。Radgix（拡張機能）の設定は、Radgin を再起動すると反映されます"), msgNormal)
	}
	if fontChanged {
		u.reloadFonts(s.CodeFont, s.UIFont)
	}
}

func (u *UI) openSettings() {
	u.cfg = u.eng.GetSettings()
	u.sEd = map[string]*widget.Editor{}
	set := func(k, v string, single bool) {
		e := &widget.Editor{SingleLine: single}
		e.SetText(v)
		u.sEd[k] = e
	}
	set("compiler", u.cfg.Compiler, true)
	set("flags", u.cfg.Flags, true)
	set("debugFlags", u.cfg.DebugFlags, true)
	set("gdb", u.cfg.GDB, true)
	set("dotnetConfig", u.cfg.DotnetConfig, true)
	set("tl", fmt.Sprint(u.cfg.TimeLimitMs), true)
	set("font", fmt.Sprint(u.cfg.FontSize), true)
	set("termFont", fmt.Sprint(u.termSize()), true)
	set("codeFont", u.cfg.CodeFont, true)
	set("uiFont", u.cfg.UIFont, true)
	set("session", u.cfg.AtCoderSession, true)
	u.sEd["session"].Mask = '•'
	u.sWho = ""
	u.fontSugSlot = 0
	if u.fontFams == nil {
		go func() {
			fams := theme.FontFamilies()
			u.post(func() { u.fontFams = fams })
		}()
	}
	set("template", u.cfg.Template, false)
	set("snippets", snippetsJSON(u.cfg.Snippets), false)
	set("lintTools", lintToolsJSON(u.cfg.LintTools), false)
	set("lspServers", lspServersJSON(u.cfg.LSPServers), false)
	u.sLSP = nil
	for _, l := range core.LSPLangs {
		o := &lspOpt{lang: l, found: tr("探しています…")}
		o.on.Value = slices.Contains(u.cfg.LSPOn, l.ID)
		u.sLSP = append(u.sLSP, o)
	}
	opts := u.sLSP
	go func() {
		found := u.eng.LSPFound()
		u.post(func() {
			for _, o := range opts {
				if o.found = found[o.lang.ID]; o.found == "" {
					o.found = trf("見つかりません（%s）", strings.Join(core.LSPCandidates(o.lang.ID), " / "))
				}
			}
		})
	}()
	u.sLintFound = tr("（探しています…）")
	go func() {
		found := strings.Join(u.eng.LintToolsFound(), "、")
		if found == "" {
			found = tr("なし")
		}
		u.post(func() { u.sLintFound = found })
	}()
	u.sPCH.Value = u.cfg.UsePCH
	u.sClangd.Value = u.cfg.UseClangd
	u.sLive.Value = !u.cfg.NoLiveCheck
	u.sRadgix.Value = u.cfg.Radgix
	u.sLang = u.cfg.Language
	u.sDiscord.Value = !u.cfg.NoDiscord
	u.sGPU.Value = !u.cfg.NoGPU
	u.sNotify.Value = !u.cfg.NoNotify
	u.sACL.Value = u.cfg.ExpandACL
	u.sMinimap.Value = !u.cfg.NoMinimap
	u.sAutoImport.Value = !u.cfg.NoAutoImport
	u.sFormatSave.Value = u.cfg.FormatOnSave
	u.sSticky.Value = !u.cfg.NoSticky
	u.sBracket.Value, u.sGuides.Value, u.sLens.Value = !u.cfg.NoBracketColors, !u.cfg.NoIndentGuides, !u.cfg.NoRefLens
	u.sWrap.Value = u.cfg.WordWrap
	u.sLiveMD.Value = !u.cfg.NoLiveMarkdown
	u.sUpdate.Value = !u.cfg.NoUpdateCheck
	u.sAutoSave.Value = u.cfg.AutoSave
	set("clangd", u.cfg.Clangd, true)
	u.sDef = u.eng.DefaultSettings()
	u.sSearch.SingleLine = true
	u.sSearch.SetText("")
	u.sCat, u.sFocus = 0, true
	u.sList.Axis, u.sList.Position = layout.Vertical, layout.Position{}
	u.sErr, u.sInfo = "", false
	u.settingsOpen = true
}

// reloadFonts parses the new fonts off the UI goroutine, then swaps them in.
// Every widget holds the same *fonts, so replacing its contents is enough.
func (u *UI) reloadFonts(code, ui string) {
	u.status(tr("フォントを読み込み中…"), msgNormal)
	go func() {
		nf := loadFonts(code, ui)
		u.post(func() {
			*u.f = *nf
			u.ed.ResetMetrics()
			u.st.gen.ResetMetrics()
			u.st.brute.ResetMetrics()
			u.status(tr("フォントを変更しました"), msgNormal)
		})
	}()
}

// fontPicker is a text field for a font family name with a short list of
// matching installed families underneath while it is being edited.
func (u *UI) fontPicker(gtx layout.Context, k string, slot int, hint string) layout.Widget {
	ed := u.sEd[k]
	for i := range u.fontSug[slot] {
		if u.fontSug[slot][i].Clicked(gtx) && i < len(u.fontSugNames[slot]) {
			ed.SetText(u.fontSugNames[slot][i])
			ed.SetCaret(ed.Len(), ed.Len())
			u.fontSugSlot = 0
		}
	}
	if gtx.Focused(ed) {
		u.fontSugSlot = slot + 1
	} else if u.fontSugSlot == slot+1 {
		for _, other := range u.sEd {
			if other != ed && gtx.Focused(other) {
				u.fontSugSlot = 0
			}
		}
	}
	var names []string
	q := strings.ToLower(strings.TrimSpace(ed.Text()))
	if u.fontSugSlot == slot+1 && q != "" {
		for _, n := range u.fontFams {
			ln := strings.ToLower(n)
			if ln == q {
				names = nil
				break
			}
			if strings.Contains(ln, q) && len(names) < len(u.fontSug[slot]) {
				names = append(names, n)
			}
		}
	}
	u.fontSugNames[slot] = names
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.field(gtx, ed, fieldOpt{mono: true, size: 12, hint: hint})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if len(names) == 0 {
					return layout.Dimensions{}
				}
				return layout.Inset{Top: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					rowH := gtx.Dp(24)
					w := gtx.Constraints.Max.X
					h := rowH*len(names) + gtx.Dp(4)
					theme.FillRound(gtx, image.Rect(0, 0, w, h), gtx.Dp(3), theme.Bg3)
					theme.StrokeRound(gtx, image.Rect(0, 0, w, h), gtx.Dp(3), 1, theme.Line2)
					for i, n := range names {
						y := gtx.Dp(2) + i*rowH
						c := &u.fontSug[slot][i]
						theme.At(gtx, 0, y, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints = layout.Exact(image.Pt(w, rowH))
							return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								if c.Hovered() {
									theme.Fill(gtx, image.Rect(gtx.Dp(2), 0, w-gtx.Dp(2), rowH), theme.Line2)
								}
								d := theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions {
									return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg, n)
								})
								theme.At(gtx, gtx.Dp(8), (rowH-d.Size.Y)/2, func(gtx layout.Context) layout.Dimensions {
									return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg, n)
								})
								return layout.Dimensions{Size: image.Pt(w, rowH)}
							})
						})
					}
					return layout.Dimensions{Size: image.Pt(w, h)}
				})
			}),
		)
	}
}

// ---------------------------------------------------------------- the settings screen
//
// As VS Code's, made easier to read: a search box on top, the categories on
// the left, and on the right each setting as a name in bold, a line saying
// what it does and its control. A setting changed from its default has an
// amber bar on its left. Searching shows the matches of every category.

var setCats = []string{i18n.N("よく使う"), i18n.N("実行とデバッグ"), i18n.N("エディター"), i18n.N("エラーと補完"), "AtCoder", i18n.N("連携")}

// setItem is one setting on the screen.
type setItem struct {
	cat     int  // its category (setCats)
	common  bool // also under よく使う
	title   string
	desc    string
	ctl     layout.Widget
	changed bool // differs from the default
}

func (u *UI) setItems(gtx layout.Context) []setItem {
	d := u.sDef
	txt := func(k string) string { return u.sEd[k].Text() }
	fld := func(k string, w unit.Dp, hint string) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(w))
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return u.field(gtx, u.sEd[k], fieldOpt{mono: true, size: 12, hint: hint})
		}
	}
	big := func(k string, lines int, hint string) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			return u.field(gtx, u.sEd[k], fieldOpt{mono: true, size: 12, minLines: lines, maxLines: lines * 2, hint: hint})
		}
	}
	check := func(b *widget.Bool, text string) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions { return u.checkbox(gtx, b, text) }
	}
	clangdHint := tr("自動（PATH → C:\\Program Files\\LLVM）")
	if p := core.FindClangd(""); p != "" {
		clangdHint = tr("自動: ") + p
	}
	lspOn := 0
	for _, o := range u.sLSP {
		if o.on.Value {
			lspOn++
		}
	}
	return []setItem{
		{cat: 1, title: tr("コンパイラ"), desc: tr("C++ のコンパイラ（g++）の場所。空なら PATH から探します。"),
			ctl: fld("compiler", 520, "g++"), changed: txt("compiler") != d.Compiler},
		{cat: 1, common: true, title: tr("コンパイルのフラグ"), desc: tr("テストの実行と提出前のビルドで g++ に渡すフラグです。"),
			ctl: fld("flags", 620, ""), changed: txt("flags") != d.Flags},
		{cat: 1, title: tr("デバッグ用のフラグ"), desc: tr("デバッガで動かす時のビルドに使うフラグです。"),
			ctl: fld("debugFlags", 620, ""), changed: txt("debugFlags") != d.DebugFlags},
		{cat: 1, title: tr("gdb の場所"), desc: tr("デバッガ。空なら PATH から探します。"),
			ctl: fld("gdb", 520, "gdb"), changed: txt("gdb") != d.GDB},
		{cat: 1, title: tr("C# のビルド構成"), desc: tr("C# の .csproj の Condition を読むときの Configuration（Debug、Release など）。空なら、bin に最後にできたほうです。"),
			ctl: fld("dotnetConfig", 220, "Debug"), changed: txt("dotnetConfig") != d.DotnetConfig},
		{cat: 1, common: true, title: tr("時間制限（ミリ秒）"), desc: tr("テストケースの実行をこの時間で打ち切り、TLE と表示します。"),
			ctl: fld("tl", 140, ""), changed: strings.TrimSpace(txt("tl")) != fmt.Sprint(d.TimeLimitMs)},
		{cat: 1, title: tr("プリコンパイル済みヘッダー"), desc: tr("最初の一度だけ時間がかかり、以後のコンパイルが数秒速くなります。"),
			ctl: check(&u.sPCH, tr("bits/stdc++.h をプリコンパイルする")), changed: u.sPCH.Value != d.UsePCH},
		{cat: 1, title: tr("テンプレート"), desc: tr("新しいファイルの初めの中身です。$0 がカーソルの位置になります。"),
			ctl: big("template", 6, ""), changed: txt("template") != d.Template},

		{cat: 2, common: true, title: tr("フォントサイズ"), desc: tr("コードの文字の大きさです（8〜40）。"),
			ctl: fld("font", 120, ""), changed: strings.TrimSpace(txt("font")) != fmt.Sprint(d.FontSize)},
		{cat: 2, title: tr("ターミナルの文字の大きさ"), desc: tr("下のパネルのターミナルの文字の大きさです（8〜40）。"),
			ctl: fld("termFont", 120, ""), changed: strings.TrimSpace(txt("termFont")) != fmt.Sprint(d.TermFontSize)},
		{cat: 2, common: true, title: tr("言語 / Language"), desc: tr("画面の言語です。「システムの言語」は Windows の表示言語に合わせます。翻訳ファイル（.po）を言語のフォルダーに入れると、ここに増えます。"),
			ctl: u.languageButton(), changed: u.sLang != d.Language},
		{cat: 2, title: tr("コードのフォント"), desc: tr("等幅フォントの名前。入力すると候補が出ます。空なら自動で選びます。"),
			ctl: u.fontPicker(gtx, "codeFont", 0, tr("自動（HackGen35 Console → Cascadia Mono → Consolas）")), changed: txt("codeFont") != d.CodeFont},
		{cat: 2, title: tr("UI のフォント"), desc: tr("メニューやボタンの文字のフォントです。空なら自動で選びます。"),
			ctl: u.fontPicker(gtx, "uiFont", 1, tr("自動（BIZ UDPGothic → Yu Gothic UI → Meiryo UI）")), changed: txt("uiFont") != d.UIFont},
		{cat: 2, common: true, title: tr("自動保存"), desc: tr("名前の付いたファイルだけが対象です。"),
			ctl: check(&u.sAutoSave, tr("変更するとすぐ自動で保存する")), changed: u.sAutoSave.Value != d.AutoSave},
		{cat: 2, title: tr("スニペット（JSON）"), desc: tr("${name} が入力欄（同じ名前は連動）、${} が最後のカーソル位置です。\"lang\": \"java\" のように書くとその言語だけで出ます（cpp・c・java・python・go・rust・javascript・typescript など。カンマで複数可）。"),
			ctl: big("snippets", 6, ""), changed: txt("snippets") != snippetsJSON(d.Snippets)},

		{cat: 3, common: true, title: tr("入力中のエラー表示"), desc: tr("Ruff・gofmt・g++ などが入っていれば使い、なければ内蔵のチェックを使います。波線にマウスを置くと原因が出ます。"),
			ctl: check(&u.sLive, tr("入力中にエラー・警告を表示する")), changed: u.sLive.Value == d.NoLiveCheck},
		{cat: 3, title: tr("Radgix（拡張機能）"), desc: tr("実験的な機能です。チェックを入れて保存し、Radgin を再起動すると、拡張機能（.rep）を入れて使えます。切っているあいだは、拡張機能の仕組みは何も読み込まれず、メモリも増えません（入れると、数 MB 増えます）。拡張機能は第三者が作ったプログラムで、その動作について Radgin の開発者は責任を負いません。"),
			ctl: check(&u.sRadgix, tr("Radgix（拡張機能）を有効にする")), changed: u.sRadgix.Value != d.Radgix},
		{cat: 3, common: true, title: tr("言語サーバー"), desc: tr("定義へ移動（F12・Ctrl+クリック、戻るは Alt+←）、型に基づく補完、エラー表示。その言語のファイルを開いた時だけ起動し、3 分使わないと止まります（動いている間は 1 つで数百 MB 使います）。"),
			ctl: u.lspRow, changed: lspOn > 0},
		{cat: 3, title: tr("clangd（競プロモード）"), desc: tr("通常は不要です。内蔵の補完で足りない時に使います（約 300 MB 使います）。"),
			ctl: check(&u.sClangd, tr("競プロモードで clangd を使う")), changed: u.sClangd.Value != d.UseClangd},
		{cat: 3, title: tr("clangd の場所"), desc: tr("空なら自動で探します。"),
			ctl: fld("clangd", 520, clangdHint), changed: txt("clangd") != d.Clangd},
		{cat: 3, title: tr("外部チェッカーの追加（JSON）"), desc: tr("拡張子ごとに内蔵の表へ足す・置き換えます。${file} はファイルのパス、\"stdin\": true なら入力中にも動きます。見つかった内蔵チェッカー: ") + u.sLintFound,
			ctl: big("lintTools", 3, `[{"ext": ["lua"], "cmd": "luacheck", "args": ["--formatter", "plain", "-"], "stdin": true}]`), changed: txt("lintTools") != lintToolsJSON(d.LintTools)},
		{cat: 3, title: tr("言語サーバーの追加（JSON）"), desc: tr("ここに書いたものは常に使います。拡張子ごとに内蔵の表を置き換え、\"cmd\": \"\" でその拡張子には使いません。"),
			ctl: big("lspServers", 3, `[{"ext": ["lua"], "cmd": "lua-language-server"}]`), changed: txt("lspServers") != lspServersJSON(d.LSPServers)},

		{cat: 4, title: tr("AtCoder セッション"), desc: tr("問題の取得と提出に使うログイン情報（REVEL_SESSION の値）です。ブラウザの Cookie からコピーします。"),
			ctl: u.sessionRow, changed: strings.TrimSpace(txt("session")) != ""},

		{cat: 5, title: "Discord", desc: tr("言語のアイコン、開いているファイルとフォルダの名前、経過時間を VS Code と同じように表示します。"),
			ctl: check(&u.sDiscord, tr("開いているファイルを Discord のプロフィールに表示する")), changed: u.sDiscord.Value == d.NoDiscord},
		{cat: 5, title: tr("GPU の表示"), desc: tr("ステータスバーに GPU の使用率・メモリ（VRAM）・温度を出します。NVIDIA の GPU（nvidia-smi）が必要です。ウィンドウが前にあるときだけ 3 秒ごとに調べます。"),
			ctl: check(&u.sGPU, tr("GPU の状態をステータスバーに表示する")), changed: u.sGPU.Value == d.NoGPU},
		{cat: 5, title: tr("終わったときの通知"), desc: tr("ターミナルのコマンドや Notebook のセルが 10 秒以上かかって終わったとき、Radgin が前にないなら Windows の通知を出し、タスクバーを点滅させます。"),
			ctl: check(&u.sNotify, tr("長い処理が終わったら知らせる")), changed: u.sNotify.Value == d.NoNotify},
		{cat: 0, title: tr("更新の確認"), desc: tr("起動時に 1 日 1 回、新しい版がないか GitHub を確認します（インストーラで入れた場合）。"),
			ctl: check(&u.sUpdate, tr("新しい版を確認する")), changed: u.sUpdate.Value == d.NoUpdateCheck},
		{cat: 2, title: tr("ミニマップ"), desc: tr("エディターの右端に、ファイル全体の縮図を出します。押したところへスクロールします。"),
			ctl: check(&u.sMinimap, tr("ミニマップを表示する")), changed: u.sMinimap.Value == d.NoMinimap},
		{cat: 2, title: tr("import の自動追加"), desc: tr("補完を確定したとき、まだ読み込まれていないライブラリの名前なら、ファイルの先頭に #include・import・using・use を足します（C/C++・Python・Java・Go・Rust・C#・JavaScript・TypeScript）。Ctrl+. からも足せます。"),
			ctl: check(&u.sAutoImport, tr("補完の確定で import を足す")), changed: u.sAutoImport.Value == d.NoAutoImport},
		{cat: 2, title: tr("保存時に整形"), desc: tr("Ctrl+S で保存するとき、先に言語の整形ツールで整えます（Go と JSON は Radgin の中で、C/C++・Java・C# は clang-format、Python は ruff か black、Rust は rustfmt、JS/TS・CSS・HTML・Markdown・YAML は prettier が PATH にあれば使います）。自動保存では整形しません。Shift+Alt+F でいつでも整形できます。"),
			ctl: check(&u.sFormatSave, tr("手動の保存で整形する")), changed: u.sFormatSave.Value != d.FormatOnSave},
		{cat: 2, title: tr("スティッキー スクロール"), desc: tr("スクロールして見えなくなったクラス・関数・ループなどの先頭の行を、エディターの上端に最大 3 行まで固定して見せます。クリックするとその行へ移動します。"),
			ctl: check(&u.sSticky, tr("ブロックの先頭行を上に固定する")), changed: u.sSticky.Value == d.NoSticky},
		{cat: 2, title: tr("括弧の色分け"), desc: tr("対応する括弧 ( ) [ ] { } を、入れ子の深さで 3 色に塗り分けます。対応する相手がない閉じ括弧は赤くなります。"),
			ctl: check(&u.sBracket, tr("括弧を深さごとに色分けする")), changed: u.sBracket.Value == d.NoBracketColors},
		{cat: 2, title: tr("インデント ガイド"), desc: tr("字下げの深さごとに、縦の細い線を引きます。2 スペース・4 スペースの字下げは、ファイルの中身から見分けます。"),
			ctl: check(&u.sGuides, tr("字下げの縦線を表示する")), changed: u.sGuides.Value == d.NoIndentGuides},
		{cat: 2, title: tr("参照の数"), desc: tr("関数・クラス・メソッドなどの定義の行の右端に、「N 個の参照」と出します（そのファイルの中で、名前が使われている数）。押すと参照の一覧が開きます。大きなファイル（512 KB 超）では出しません。"),
			ctl: check(&u.sLens, tr("定義の横に参照の数を表示する")), changed: u.sLens.Value == d.NoRefLens},
		{cat: 2, title: tr("折り返し"), desc: tr("長い行をウィンドウの幅で折り返して、横スクロールせずに読めるようにします。ファイルの中身は変わりません。メニューの 表示 > 折り返し でも切り替えられます。"),
			ctl: check(&u.sWrap, tr("長い行をウィンドウ内で折り返す")), changed: u.sWrap.Value != d.WordWrap},
		{cat: 2, title: tr("Markdown のライブ表示"), desc: tr("Markdown ファイルで、カーソルのない行を整形して表示します（# 見出し、**太字**、- 箇条書きなど）。カーソルのある行は原文のままです。メニューの 表示 > Markdown のライブ表示 でも切り替えられます。"),
			ctl: check(&u.sLiveMD, tr("Markdown を書いたそばから整形して表示する")), changed: u.sLiveMD.Value == d.NoLiveMarkdown},
		{cat: 4, title: tr("ACL の展開"), desc: tr("提出用にコピーするとき、#include <atcoder/...> を AtCoder Library の中身に置き換えます。ACL のない他のジャッジ向けです（AtCoder には ACL があるので不要です）。ライブラリの場所はビルドオプションの -I から探します。"),
			ctl: check(&u.sACL, tr("提出用コピーで ACL を展開する")), changed: u.sACL.Value != d.ExpandACL},
	}
}

func (u *UI) settingsDialog(gtx layout.Context) {
	if u.bSCancel.Clicked(gtx) || u.bSClose.Clicked(gtx) {
		u.settingsOpen = false
		return
	}
	if u.bSSave.Clicked(gtx) {
		u.saveSettings()
		if !u.settingsOpen {
			return
		}
	}
	if u.bSWho.Clicked(gtx) {
		u.checkLogin()
	}
	if u.bSReset.Clicked(gtx) {
		u.loadDefaults()
	}
	for i := range setCats {
		if u.sCatBtn[i].Clicked(gtx) {
			u.sCat = i
			u.sSearch.SetText("")
			u.sList.Position = layout.Position{}
		}
	}
	if u.sFocus {
		u.sFocus = false
		gtx.Execute(key.FocusCmd{Tag: &u.sSearch})
	}
	q := strings.ToLower(strings.TrimSpace(u.sSearch.Text()))
	all := u.setItems(gtx)
	var shown []setItem
	for _, it := range all {
		switch {
		case q != "":
			if strings.Contains(strings.ToLower(it.title+" "+it.desc+" "+tr(setCats[it.cat])), q) {
				shown = append(shown, it)
			}
		case u.sCat == 0 && it.common || u.sCat == it.cat:
			shown = append(shown, it)
		}
	}
	u.modal(gtx, 1040, func(gtx layout.Context) layout.Dimensions {
		w := gtx.Constraints.Max.X
		h := min(gtx.Constraints.Max.Y, gtx.Dp(700))
		gtx.Constraints = layout.Exact(image.Pt(w, h))
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.setHeader(gtx) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return hline(gtx, theme.Line) }),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.setNav(gtx, all, q != "") }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						sz := image.Pt(1, gtx.Constraints.Max.Y)
						theme.Fill(gtx, image.Rectangle{Max: sz}, theme.Line)
						return layout.Dimensions{Size: sz}
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return u.setPane(gtx, shown, q) }),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return hline(gtx, theme.Line) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.setFooter(gtx) }),
		)
	})
}

// setHeader: the title, the search box and the close button.
func (u *UI) setHeader(gtx layout.Context) layout.Dimensions {
	return layout.Inset{Left: 20, Right: 12, Top: 12, Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				d := theme.Label(gtx, u.f.Shaper, u.f.UIBold, 15, theme.Fg, tr("設定"))
				d.Size.X = max(d.Size.X, gtx.Dp(176))
				return d
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(520))
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				d := u.field(gtx, &u.sSearch, fieldOpt{size: 13, padX: 30, padY: 7, hint: tr("設定を検索（例: フォント、エラー、clangd）")})
				theme.At(gtx, gtx.Dp(10), (d.Size.Y-gtx.Dp(14))/2, func(gtx layout.Context) layout.Dimensions {
					searchIcon(gtx, gtx.Dp(14), theme.Fg3)
					return layout.Dimensions{}
				})
				return d
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.button(gtx, &u.bSClose, btnOpt{kind: bkIcon, icon: theme.IconX})
			}),
		)
	})
}

// setNav is the list of categories, with how many settings each has (and
// in each, while searching, how many match).
func (u *UI) setNav(gtx layout.Context, all []setItem, searching bool) layout.Dimensions {
	w := gtx.Dp(196)
	gtx.Constraints = layout.Exact(image.Pt(w, gtx.Constraints.Max.Y))
	theme.Fill(gtx, image.Rectangle{Max: gtx.Constraints.Max}, theme.Bg1)
	q := strings.ToLower(strings.TrimSpace(u.sSearch.Text()))
	y := gtx.Dp(10)
	rowH := gtx.Dp(34)
	for i, name := range setCats {
		n, changed := 0, false
		for _, it := range all {
			in := it.cat == i || i == 0 && it.common
			if searching {
				in = in && strings.Contains(strings.ToLower(it.title+" "+it.desc+" "+tr(setCats[it.cat])), q)
			}
			if in {
				n++
				changed = changed || it.changed
			}
		}
		sel := !searching && u.sCat == i
		btn := &u.sCatBtn[i]
		theme.At(gtx, 0, y, func(gtx layout.Context) layout.Dimensions {
			sz := image.Pt(w, rowH)
			gtx.Constraints = layout.Exact(sz)
			return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				r := image.Rect(gtx.Dp(8), gtx.Dp(2), w-gtx.Dp(8), rowH-gtx.Dp(2))
				switch {
				case sel:
					theme.FillRound(gtx, r, gtx.Dp(5), theme.Bg3)
					theme.FillRound(gtx, image.Rect(r.Min.X, r.Min.Y+gtx.Dp(6), r.Min.X+gtx.Dp(3), r.Max.Y-gtx.Dp(6)), gtx.Dp(2), theme.Amber)
				case btn.Hovered():
					theme.FillRound(gtx, r, gtx.Dp(5), theme.Bg2)
				}
				pointer.CursorPointer.Add(gtx.Ops)
				col, font := theme.Fg2, u.f.UI
				if sel {
					col, font = theme.Fg, u.f.UIBold
				}
				if searching && n == 0 {
					col = theme.Fg4
				}
				d := theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, u.f.Shaper, font, 13, col, tr(name))
				})
				theme.At(gtx, gtx.Dp(22), (rowH-d.Size.Y)/2, func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, u.f.Shaper, font, 13, col, tr(name))
				})
				// the count, and an amber dot when something in it was changed
				cnt := fmt.Sprint(n)
				cd := theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, u.f.Shaper, u.f.UI, 11, theme.Fg3, cnt)
				})
				cx := r.Max.X - gtx.Dp(10) - cd.Size.X
				theme.At(gtx, cx, (rowH-cd.Size.Y)/2, func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, u.f.Shaper, u.f.UI, 11, theme.Fg3, cnt)
				})
				if changed && i != 0 {
					dr := gtx.Dp(3)
					c := image.Pt(cx-gtx.Dp(9), rowH/2)
					theme.FillRound(gtx, image.Rect(c.X-dr, c.Y-dr, c.X+dr, c.Y+dr), dr, theme.Amber)
				}
				return layout.Dimensions{Size: sz}
			})
		})
		y += rowH
	}
	return layout.Dimensions{Size: gtx.Constraints.Max}
}

// setPane shows the settings of the category, or the matches of the search
// under their categories' names.
func (u *UI) setPane(gtx layout.Context, items []setItem, q string) layout.Dimensions {
	size := gtx.Constraints.Max
	gtx.Constraints = layout.Exact(size)
	var rows []layout.Widget
	title := tr(setCats[u.sCat])
	if q != "" {
		title = fmt.Sprintf(tr("「%s」の検索結果　%d 件"), strings.TrimSpace(u.sSearch.Text()), len(items))
	}
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UIBold, 17, theme.Fg, title)
		})
	})
	if q == "" && u.sCat == 0 {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg3, tr("よく変える設定を集めています。左の一覧から分類ごとに、上の検索から名前で探せます。"))
			})
		})
	}
	if len(items) == 0 {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 18}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.UI, 13, theme.Fg3, tr("見つかりませんでした"))
			})
		})
	}
	lastCat := -1
	for _, it := range items {
		if q != "" && it.cat != lastCat {
			lastCat = it.cat
			name := tr(setCats[it.cat])
			rows = append(rows, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, u.f.Shaper, u.f.UIBold, 12, theme.Fg3, name)
				})
			})
		}
		rows = append(rows, func(gtx layout.Context) layout.Dimensions { return u.setRow(gtx, it, q != "") })
	}
	d := u.sList.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		return layout.Inset{Left: 28, Right: 28, Top: unit.Dp(map[bool]float32{true: 20, false: 0}[i == 0])}.Layout(gtx, rows[i])
	})
	scrollIndicator(gtx, &u.sList, size)
	d.Size = size
	return d
}

// setRow is one setting: an amber bar when changed, the name, what it does
// and its control.
func (u *UI) setRow(gtx layout.Context, it setItem, crumbs bool) layout.Dimensions {
	m := op.Record(gtx.Ops)
	d := layout.Inset{Left: 14, Top: 12, Bottom: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if !crumbs {
							return layout.Dimensions{}
						}
						return theme.Label(gtx, u.f.Shaper, u.f.UI, 13.5, theme.Fg3, tr(setCats[it.cat])+" › ")
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return theme.Label(gtx, u.f.Shaper, u.f.UIBold, 13.5, theme.Fg, it.title)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if !it.changed {
							return layout.Dimensions{}
						}
						return layout.Inset{Left: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return theme.Label(gtx, u.f.Shaper, u.f.UI, 11, theme.Amber, tr("変更済み"))
						})
					}),
				)
			}),
			vspace(4),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(720))
				return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg3, it.desc)
			}),
			vspace(8),
			layout.Rigid(it.ctl),
		)
	})
	call := m.Stop()
	if it.changed {
		theme.FillRound(gtx, image.Rect(0, gtx.Dp(12), gtx.Dp(3), d.Size.Y-gtx.Dp(14)), gtx.Dp(2), theme.Amber)
	}
	call.Add(gtx.Ops)
	return d
}

// setFooter: the message of the last save, and the buttons.
func (u *UI) setFooter(gtx layout.Context) layout.Dimensions {
	return layout.Inset{Left: 20, Right: 16, Top: 10, Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.button(gtx, &u.bSReset, btnOpt{text: tr("初期値を読み込む"), subtle: true})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if u.sErr == "" {
					return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 0)}
				}
				return layout.Inset{Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					col := theme.WA
					if u.sInfo {
						col = theme.Fg2
					}
					return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, 12, col, u.sErr)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.button(gtx, &u.bSCancel, btnOpt{text: tr("キャンセル")})
			}),
			hspace(6),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.button(gtx, &u.bSSave, btnOpt{kind: bkSolid, text: tr("保存"), minW: 80})
			}),
		)
	})
}

// loadDefaults puts the defaults in the controls (saved only with 保存).
func (u *UI) loadDefaults() {
	d := u.sDef
	u.sEd["compiler"].SetText(d.Compiler)
	u.sEd["flags"].SetText(d.Flags)
	u.sEd["debugFlags"].SetText(d.DebugFlags)
	u.sEd["gdb"].SetText(d.GDB)
	u.sEd["dotnetConfig"].SetText(d.DotnetConfig)
	u.sEd["tl"].SetText(fmt.Sprint(d.TimeLimitMs))
	u.sEd["font"].SetText(fmt.Sprint(d.FontSize))
	u.sEd["termFont"].SetText(fmt.Sprint(d.TermFontSize))
	u.sEd["codeFont"].SetText(d.CodeFont)
	u.sEd["uiFont"].SetText(d.UIFont)
	u.sEd["template"].SetText(d.Template)
	u.sEd["snippets"].SetText(snippetsJSON(d.Snippets))
	u.sEd["lintTools"].SetText(lintToolsJSON(d.LintTools))
	u.sEd["lspServers"].SetText(lspServersJSON(d.LSPServers))
	for _, o := range u.sLSP {
		o.on.Value = slices.Contains(d.LSPOn, o.lang.ID)
	}
	u.sPCH.Value = d.UsePCH
	u.sClangd.Value = d.UseClangd
	u.sLive.Value = !d.NoLiveCheck
	u.sRadgix.Value = d.Radgix
	u.sLang = d.Language
	u.sDiscord.Value = !d.NoDiscord
	u.sGPU.Value = !d.NoGPU
	u.sNotify.Value = !d.NoNotify
	u.sACL.Value = d.ExpandACL
	u.sMinimap.Value = !d.NoMinimap
	u.sAutoImport.Value = !d.NoAutoImport
	u.sFormatSave.Value = d.FormatOnSave
	u.sSticky.Value = !d.NoSticky
	u.sBracket.Value, u.sGuides.Value, u.sLens.Value = !d.NoBracketColors, !d.NoIndentGuides, !d.NoRefLens
	u.sWrap.Value = d.WordWrap
	u.sLiveMD.Value = !d.NoLiveMarkdown
	u.sUpdate.Value = !d.NoUpdateCheck
	u.sAutoSave.Value = d.AutoSave
	u.sEd["clangd"].SetText(d.Clangd)
	u.sErr, u.sInfo = tr("初期値を読み込みました（保存するまで反映されません）"), true
}

// searchIcon is a magnifying glass s wide.
func searchIcon(gtx layout.Context, s int, c color.NRGBA) {
	f := float32(s)
	theme.StrokePath(gtx, c, f*0.12, func(p *clip.Path) {
		r := f * 0.32
		cx, cy := f*0.42, f*0.42
		p.MoveTo(f32.Pt(cx+r, cy))
		for i := 1; i <= 24; i++ {
			a := float64(i) / 24 * 2 * math.Pi
			p.LineTo(f32.Pt(cx+r*float32(math.Cos(a)), cy+r*float32(math.Sin(a))))
		}
		p.MoveTo(f32.Pt(cx+r*0.72, cy+r*0.72))
		p.LineTo(f32.Pt(f*0.94, f*0.94))
	})
}
