package main

import (
	"strconv"
	"strings"

	"gioui.org/layout"

	"radgin/core"
	"radgin/sense"
)

// ---------------------------------------------------------------- code clean-up

// cleanupCmd takes out unused imports and trailing blanks, then formats.
func (u *UI) cleanupCmd() {
	ed := u.cur()
	if ed == nil {
		return
	}
	path, t := "main.cpp", u.textTab()
	if u.mode == modeGen {
		if t == nil {
			return
		}
		path = t.path
		if path == "" {
			path = "untitled" + langExt[t.ed.Language().Name]
		}
	}
	out, removed := core.Cleanup(path, ed.Text())
	changed := ed.ReplaceText(out)
	finish := func() {
		msg := "コードを整えました"
		switch {
		case len(removed) > 0:
			msg += "（使われていない import を " + strconv.Itoa(len(removed)) + " 件消しました: " + strings.Join(removed, ", ") + "）"
		case !changed:
			msg = "整えるところはありませんでした"
		}
		u.status(msg, msgGood)
	}
	if u.mode == modeGen && core.CanFormat(path) {
		u.formatTab(t, true, finish)
		return
	}
	finish()
}

// ---------------------------------------------------------------- type browser

// pickType lists the namespaces of the C# project's DLLs, then the types of
// the one chosen, and opens the chosen type as C# declarations.
func (u *UI) pickType() {
	if !sense.ExtActive() {
		u.status("C# のファイルを開くと、そのプロジェクトの DLL の型を一覧できます", msgNormal)
		return
	}
	var items []palItem
	for _, ns := range sense.ExtNamespaces() {
		ns := ns
		label := ns
		if ns == "" {
			label = "（名前空間なし）"
		}
		items = append(items, palItem{label: label, run: func(layout.Context) { u.pickTypeIn(ns) }})
	}
	if len(items) == 0 {
		u.status("DLL の型はまだ読み込めていません（少し待ってからもう一度）", msgNormal)
		return
	}
	u.pickFrom("型ブラウザー: 名前空間を選ぶ（"+strconv.Itoa(len(items))+"）", items)
}

func (u *UI) pickTypeIn(ns string) {
	var items []palItem
	for _, name := range sense.ExtTypes(ns) {
		name := name
		full := name
		if ns != "" {
			full = ns + "." + name
		}
		items = append(items, palItem{label: name, detail: ns, run: func(layout.Context) {
			path, line, ok := sense.ExtStub(full, "")
			if !ok {
				u.status(full+" を開けませんでした", msgBad)
				return
			}
			u.pushJump()
			u.openPath(path)
			if t := u.curTab(); t != nil && t.nb == nil && t.big == nil && samePath(t.path, path) {
				t.ed.JumpTo(line, 0)
			}
		}})
	}
	if len(items) == 0 {
		u.status("この名前空間に公開の型はありません", msgNormal)
		return
	}
	u.pickFrom("型ブラウザー: "+ns+"（"+strconv.Itoa(len(items))+" 型）", items)
}
