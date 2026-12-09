package main

import (
	_ "embed"
	"path/filepath"
	"strings"

	"gioui.org/font"
	"gioui.org/font/opentype"
	"gioui.org/layout"
	"radgin/editor"
	"radgin/theme"
)

// ---------------------------------------------------------------- file icons
//
// File icons are VS Code's default ones: glyphs of the Seti icon font (MIT,
// (c) 2014 Jesse Weed), coloured as Seti does. gen_icons_data.go maps names,
// extensions and languages to them. One small font, no images.

//go:embed assets/seti.ttf
var setiTTF []byte

type setiIcon struct {
	r rune
	c uint32
}

var setiFont = font.Font{Typeface: "seti"}

func setiFace() (font.FontFace, bool) {
	f, err := opentype.Parse(setiTTF)
	if err != nil {
		return font.FontFace{}, false
	}
	return font.FontFace{Font: setiFont, Face: f}, true
}

// vscodeLang is the VS Code language id of a language.
func vscodeLang(L *editor.LangDef) string {
	switch L {
	case editor.LangCpp:
		return "cpp"
	case editor.LangC:
		return "c"
	case editor.LangGo:
		return "go"
	case editor.LangPy:
		return "python"
	case editor.LangJS:
		return "javascript"
	case editor.LangTS:
		return "typescript"
	case editor.LangCS:
		return "csharp"
	case editor.LangJava:
		return "java"
	case editor.LangRust:
		return "rust"
	case editor.LangHTML:
		return "html"
	case editor.LangXML:
		return "xml"
	case editor.LangCSS:
		return "css"
	case editor.LangJSON:
		return "json"
	case editor.LangYAML:
		return "yaml"
	case editor.LangShell:
		return "shellscript"
	case editor.LangPS:
		return "powershell"
	case editor.LangBat:
		return "bat"
	case editor.LangSQL:
		return "sql"
	case editor.LangMarkdown:
		return "markdown"
	}
	return ""
}

// fileIcon picks the icon for a file the way VS Code does: by its name,
// then its extension (the longest first), then its language.
func fileIcon(name string, L *editor.LangDef) setiIcon {
	n := strings.ToLower(filepath.Base(name))
	if ic, ok := setiNames[n]; ok {
		return ic
	}
	for i := 0; i < len(n); i++ {
		if n[i] == '.' {
			if ic, ok := setiExts[n[i+1:]]; ok {
				return ic
			}
		}
	}
	if ic, ok := setiLangs[vscodeLang(L)]; ok {
		return ic
	}
	return setiDefault
}

// drawFileIcon draws a file's icon in a 16dp wide box at x.
func (u *UI) drawFileIcon(gtx layout.Context, x, rowH int, name string, L *editor.LangDef) {
	ic := fileIcon(name, L)
	c := theme.RGB(ic.c)
	lw := func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, u.f.Shaper, setiFont, 18, c, string(ic.r))
	}
	d := theme.Measure(gtx, lw)
	w := gtx.Dp(17)
	theme.At(gtx, x+(w-d.Size.X)/2, (rowH-d.Size.Y)/2, lw)
}

// loadFonts loads the code and UI fonts, with the file-icon font added.
func loadFonts(monoName, uiName string) *theme.Fonts {
	var extra []font.FontFace
	if ff, ok := setiFace(); ok {
		extra = append(extra, ff)
	}
	return theme.LoadFonts(monoName, uiName, extra...)
}
