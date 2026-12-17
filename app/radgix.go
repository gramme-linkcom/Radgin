package main

import (
	"os"
	"path/filepath"
	"strings"

	"gioui.org/layout"
	"gioui.org/widget"

	"radgin/radgix"
)

// ---------------------------------------------------------------- Radgix: user extensions
//
// Off by default. With the setting off (or before the restart that follows
// turning it on) u.rgx is nil, nothing in package radgix has run, and the
// extensions folder is never touched. With it on, the enabled extensions run
// inside Radgin (goja), each call under a time limit (radgix/host.go). What
// they may do is what the user accepted when installing (radgix/manifest.go).

// rgxDisabledMsg is what is shown when Radgix is off.
const rgxDisabledMsg = "この機能は無効化されています。"

type rgxState struct {
	store  *radgix.Store
	host   *radgix.Host
	safe   bool              // started without the extensions (--radgix-safe)
	status map[string]string // the status bar texts, by extension id
	tip    map[string]string
	sel    string // the extension whose details are open
	list   widget.List
	bInst  widget.Clickable
	bNew   widget.Clickable
	bSafe  widget.Clickable
	ui     map[string]*rgxWidgets // per extension (and per part of its panel)
	tab    *rgxTabUI
	items  []radgix.Installed // what is on disk (read again when dirty)
	dirty  bool
}

// rgxEnv is what extensions may do to the editor.
type rgxEnv struct{ u *UI }

func (e rgxEnv) Notify(ext, msg string) { e.u.status("["+e.u.rgxName(ext)+"] "+msg, msgNormal) }
func (e rgxEnv) Status(ext, text, tip string) {
	if text == "" {
		delete(e.u.rgx.status, ext)
		delete(e.u.rgx.tip, ext)
		return
	}
	e.u.rgx.status[ext], e.u.rgx.tip[ext] = text, tip
}
func (e rgxEnv) EditorPath() string {
	if e.u.mode == modeGen {
		if t := e.u.curTab(); t != nil {
			return t.path
		}
		return ""
	}
	return e.u.S.Path
}
func (e rgxEnv) EditorText() string      { return e.u.cur().Text() }
func (e rgxEnv) EditorSelection() string { return e.u.cur().SelectedText() }
func (e rgxEnv) ReplaceSelection(s string) {
	ed := e.u.cur()
	a, b := ed.Selection()
	r := []rune(ed.Text())
	ed.ReplaceText(string(r[:a]) + s + string(r[b:]))
}
func (e rgxEnv) SetText(s string)     { e.u.cur().ReplaceText(s) }
func (e rgxEnv) WorkspaceDir() string { return e.u.gen.root }
func (e rgxEnv) Post(fn func())       { e.u.post(fn) }
func (e rgxEnv) OpenURL(u string)     { openURL(u) }
func (e rgxEnv) Redraw() {
	if e.u.w != nil {
		e.u.w.Invalidate()
	}
}

func (u *UI) rgxName(id string) string {
	if u.rgx != nil && u.rgx.host != nil {
		if e := u.rgx.host.Ext(id); e != nil {
			return e.Manifest.Name
		}
	}
	return id
}

// initRadgix starts Radgix when the setting is on (at startup only: the
// setting takes effect after a restart).
func (u *UI) initRadgix() {
	if !u.cfg.Radgix {
		return
	}
	u.rgx = &rgxState{
		store:  radgix.NewStore(),
		status: map[string]string{},
		tip:    map[string]string{},
		ui:     map[string]*rgxWidgets{},
		safe:   os.Getenv("RADGIX_SAFE") == "1" || hasArg("--radgix-safe"),
	}
	u.rgx.list.Axis = layout.Vertical
	u.rgx.host = &radgix.Host{Env: rgxEnv{u}}
	u.rgxReload()
}

func hasArg(a string) bool {
	for _, x := range os.Args[1:] {
		if x == a {
			return true
		}
	}
	return false
}

// rgxReload starts the enabled extensions again (after an install, a switch).
func (u *UI) rgxReload() {
	r := u.rgx
	if r == nil {
		return
	}
	clear(r.status)
	clear(r.tip)
	clear(r.ui)
	r.dirty = true
	if r.safe {
		r.host.Load(nil)
		return
	}
	r.host.Load(r.store.List())
}

// rgxEmit tells the extensions about an event.
func (u *UI) rgxEmit(event, path string) {
	if u.rgx == nil || u.rgx.safe {
		return
	}
	u.rgx.host.Emit(event, map[string]any{"path": path})
}

// rgxCommands are the palette's Radgix commands and those of the extensions.
func (u *UI) rgxCommands() []palItem {
	var out []palItem
	add := func(label string, f func()) {
		out = append(out, palItem{label: label, run: func(layout.Context) { f() }})
	}
	add(tr("Radgix: 拡張パックをインストール…"), u.rgxPickPack)
	if u.rgx == nil {
		return out
	}
	add(tr("Radgix: 拡張機能の管理"), func() { u.showSide(sideExt) })
	add(tr("Radgix: 新しい拡張を作る"), u.rgxNewExtension)
	add(tr("Radgix: 拡張を .rep に書き出す"), u.rgxExport)
	add(tr("Radgix: 拡張機能を再読み込み"), func() { u.rgxReload(); u.status(tr("拡張機能を読み込み直しました"), msgNormal) })
	for _, c := range u.rgx.host.Commands() {
		c := c
		add(u.rgxName(c.Ext)+": "+c.Title, func() { u.rgx.host.RunCommand(c.Ext, c.ID) })
	}
	return out
}

// rgxPickPack asks for a .rep file and starts the install.
func (u *UI) rgxPickPack() {
	if u.rgx == nil {
		u.rgxOffer("")
		return
	}
	u.pickOrType(false, tr("拡張パック（.rep）を選ぶ"), tr("拡張パック (*.rep)"), "*.rep", tr("拡張パック（.rep）のパス"), u.rgxOffer)
}

// rgxNewExtension makes a new extension folder from the template.
func (u *UI) rgxNewExtension() {
	u.askText(tr("新しい拡張の id（英小文字・数字・. _ - の 2〜64 文字）"), "", func(id string) {
		id = strings.TrimSpace(id)
		dir, err := radgix.WriteScaffold(u.rgx.store.Root, id, id)
		switch {
		case os.IsExist(err):
			u.status(tr("その id の拡張機能は、すでにあります: ")+id, msgBad)
			return
		case err != nil:
			u.status(tr("作れませんでした（id は英小文字・数字・. _ - の 2〜64 文字）: ")+id, msgBad)
			return
		}
		u.rgx.store.Update(id, func(s *radgix.State) { s.Enabled, s.Approved = true, []string{"ui"} })
		u.rgxReload()
		u.openPath(filepath.Join(dir, "main.js"))
		u.showSide(sideExt)
		u.status(trf("拡張機能「%s」を作りました。main.js を保存すると、パネルとコマンドに出ます（「拡張機能を再読み込み」）", id), msgGood)
	})
}

// rgxExport makes a .rep from an extension in the extensions folder, beside
// the folder's parent ("Documents" is not guessed): in the opened folder, or
// else next to the extensions folder.
func (u *UI) rgxExport() {
	var ids []palItem
	for _, it := range u.rgx.store.List() {
		it := it
		ids = append(ids, palItem{label: it.Manifest.Name + "  " + it.Manifest.Version, detail: it.Manifest.ID, run: func(layout.Context) {
			dir := u.gen.root
			if dir == "" {
				dir = filepath.Dir(u.rgx.store.Root)
			}
			out := filepath.Join(dir, it.Manifest.ID+"-"+it.Manifest.Version+radgix.PackExt)
			if _, err := radgix.Build(it.Dir, out); err != nil {
				u.status(tr("書き出せませんでした: ")+err.Error(), msgBad)
				return
			}
			u.status(tr("書き出しました: ")+out, msgGood)
		}})
	}
	if len(ids) == 0 {
		u.status(tr("書き出せる拡張機能がありません"), msgBad)
		return
	}
	u.pickFrom(tr("書き出す拡張機能（.rep）"), ids)
}
