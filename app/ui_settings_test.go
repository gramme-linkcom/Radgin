package main

import (
	"image"
	"strings"
	"testing"
	"time"

	"gioui.org/app"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"radgin/core"
	"radgin/editor"
	"radgin/i18n"
)

// The settings screen: よく使う first, a category shows its own settings,
// the search finds them in every category, a change gets its mark, and
// saving keeps the values.
func TestSettingsScreen(t *testing.T) {
	eng := core.New()
	u := &UI{mode: modeGen, w: new(app.Window), eng: eng, f: loadFonts("", "")}
	u.cfg = eng.GetSettings()
	u.ed, u.st.gen, u.st.brute = editor.NewCodeEditor(u.f), editor.NewCodeEditor(u.f), editor.NewCodeEditor(u.f)
	u.openSettings()
	draw := func(gtx layout.Context) { u.settingsDialog(gtx) }
	frame := func() {
		var ops op.Ops
		draw(layout.Context{Ops: &ops, Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(1280, 800))})
		u.drain()
	}
	frame()
	titles := func() (s []string) {
		var ops op.Ops
		gtx := layout.Context{Ops: &ops, Constraints: layout.Exact(image.Pt(1280, 800))}
		q := strings.TrimSpace(u.sSearch.Text())
		for _, it := range u.setItems(gtx) {
			if q != "" && strings.Contains(it.title+it.desc+setCats[it.cat], q) || q == "" && (u.sCat == 0 && it.common || u.sCat == it.cat) {
				s = append(s, it.title)
			}
		}
		return s
	}
	if got := titles(); len(got) < 5 || got[0] != "コンパイルのフラグ" {
		t.Fatalf("よく使う: %v", got)
	}
	u.sCat = 4
	if got := titles(); len(got) != 2 || got[0] != "AtCoder セッション" {
		t.Fatalf("AtCoder: %v", got)
	}
	u.sSearch.SetText("フォント")
	if got := titles(); len(got) != 3 {
		t.Fatalf("search: %v", got)
	}
	u.sSearch.SetText("")
	u.sEd["font"].SetText("18")
	var ops op.Ops
	for _, it := range u.setItems(layout.Context{Ops: &ops}) {
		if it.title == "フォントサイズ" && !it.changed {
			t.Fatal("not marked as changed")
		}
	}
	u.sCat = 0
	frame()
	shot(t, "settings", image.Pt(1280, 800), func(gtx layout.Context) {
		gtx.Metric = unit.Metric{PxPerDp: 1, PxPerSp: 1}
		u.settingsDialog(gtx)
	})
	u.saveSettings()
	if u.settingsOpen || eng.GetSettings().FontSize != 18 {
		t.Fatalf("not saved: %q", u.sErr)
	}
}

// The language setting: choosing English changes the screen's texts at
// once on save, "" follows the system, and it is kept in the settings.
func TestSettingsLanguage(t *testing.T) {
	t.Setenv("RADGIN_LANG_DIR", t.TempDir())
	defer i18n.Set("ja")
	eng := core.New()
	u := &UI{mode: modeGen, w: new(app.Window), eng: eng, f: loadFonts("", "")}
	u.cfg = eng.GetSettings()
	u.ed, u.st.gen, u.st.brute = editor.NewCodeEditor(u.f), editor.NewCodeEditor(u.f), editor.NewCodeEditor(u.f)
	u.openSettings()
	title := func() string {
		var ops op.Ops
		for _, it := range u.setItems(layout.Context{Ops: &ops}) {
			if it.cat == 1 && it.common {
				return it.title
			}
		}
		return ""
	}
	i18n.Set("ja")
	if title() != "コンパイルのフラグ" {
		t.Fatalf("ja: %q", title())
	}
	u.sLang = "en"
	u.saveSettings()
	if title() != "Compile flags" || tr(setCats[0]) != "Common" {
		t.Errorf("en: %q %q", title(), tr(setCats[0]))
	}
	if got := eng.GetSettings().Language; got != "en" {
		t.Errorf("not kept: %q", got)
	}
	u.openSettings()
	if u.sLang != "en" {
		t.Errorf("not shown again: %q", u.sLang)
	}
	u.sLang = ""
	u.saveSettings()
	if eng.GetSettings().Language != "" {
		t.Error("system language not kept")
	}
	i18n.Set("en")
	u.openSettings()
	shot(t, "settings_en", image.Pt(1100, 700), func(gtx layout.Context) { u.settingsDialog(gtx) })
}
