package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"slices"
	"strconv"
	"strings"

	"gioui.org/layout"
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
	s.OsuMode = u.sOsu.Value
	s.OsuSound = strings.Trim(strings.TrimSpace(u.sEd["osuSound"].Text()), `"`)
	s.OsuSoundDel = strings.Trim(strings.TrimSpace(u.sEd["osuSoundDel"].Text()), `"`)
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
	set("osuSound", u.cfg.OsuSound, true)
	set("osuSoundDel", u.cfg.OsuSoundDel, true)
	u.sOsu.Value = u.cfg.OsuMode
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
