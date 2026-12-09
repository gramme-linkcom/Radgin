package main

import (
	"strings"
	"testing"

	"radgin/core"
	"radgin/editor"
)

// The presence is laid out as VS Code's: the language's picture large with
// Radgin's small in its corner, the file, the folder.
func TestDiscordPresence(t *testing.T) {
	u := &UI{mode: modeGen, cfg: core.Settings{}}
	u.gen.root = `C:\work\cpeditor`
	p := u.presenceNow()
	a := p.activity(100)["assets"].(map[string]any)
	if p.details != "ファイルを選んでいます" || p.state != "ワークスペース: cpeditor" || a["large_image"] != "radgin" || a["small_image"] != nil {
		t.Fatalf("no file: %+v %v", p, a)
	}
	tab := &genTab{path: `C:\work\cpeditor\core_test.go`, ed: editor.NewCodeEditor(nil)}
	tab.ed.Lang = editor.LangFor(tab.path)
	u.gen.tabs = []*genTab{tab}
	p = u.presenceNow()
	act := p.activity(100)
	a = act["assets"].(map[string]any)
	if act["details"] != "core_test.go を編集中" || act["state"] != "ワークスペース: cpeditor" {
		t.Fatalf("texts: %v", act)
	}
	if !strings.HasSuffix(a["large_image"].(string), "/go.png") || a["large_text"] != "Go" || a["small_image"] != "radgin" {
		t.Fatalf("pictures: %v", a)
	}
	tab.ed.Lang = editor.LangPlain
	tab.path = `C:\work\notes.weird`
	if p := u.presenceNow(); p.icon != "text" {
		t.Fatal("an unknown language:", p.icon)
	}
	u.cfg.NoDiscord = true
	if p := u.presenceNow(); !p.off || p.details != "" {
		t.Fatal("still shown when off")
	}
}
