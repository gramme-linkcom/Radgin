package theme

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"sync"

	"gioui.org/font"
	"gioui.org/font/gofont"
	"gioui.org/font/opentype"
	"gioui.org/text"
	fontapi "github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"

	"radgin/core"
	"radgin/rich"
)

// Fonts used when the setting is empty, tried in order.
var (
	DefaultMono = []string{"HackGen35 Console", "HackGen Console", "UDEV Gothic 35", "Cascadia Mono", "Consolas"}
	DefaultUI   = []string{"BIZ UDPGothic", "Yu Gothic UI", "Meiryo UI"}
	// DefaultMonoCJK: the fixed-width Japanese faces for code (in Windows 10+)
	DefaultMonoCJK = []string{"BIZ UDGothic", "MS Gothic"}
)

type Fonts struct {
	Shaper *text.Shaper
	UI     font.Font // proportional, CJK capable
	UIBold font.Font
	Mono   font.Font
}

func fontDirs() []string {
	dirs := []string{filepath.Join(os.Getenv("WINDIR"), "Fonts")}
	if l := os.Getenv("LOCALAPPDATA"); l != "" {
		dirs = append(dirs, filepath.Join(l, "Microsoft", "Windows", "Fonts"))
	}
	return dirs
}

// ---------------------------------------------------------------- installed font index

type FontEntry struct {
	family string
	path   string
	index  int // face index inside a .ttc
	weight fontapi.Weight
	italic bool
}

var (
	fontScanOnce sync.Once
	fontIndex    []FontEntry
)

// installedFonts lists every face in the font folders. Only the name tables
// are read, so this is cheap compared to actually loading a font.
func InstalledFonts() []FontEntry {
	fontScanOnce.Do(func() {
		var buf []byte
		for _, d := range fontDirs() {
			ents, _ := os.ReadDir(d)
			for _, de := range ents {
				switch strings.ToLower(filepath.Ext(de.Name())) {
				case ".ttf", ".ttc", ".otf", ".otc":
				default:
					continue
				}
				p := filepath.Join(d, de.Name())
				buf = describeFile(p, buf)
			}
		}
	})
	return fontIndex
}

func describeFile(p string, buf []byte) []byte {
	defer func() { recover() }() // a broken font file must not take the editor down
	f, err := os.Open(p)
	if err != nil {
		return buf
	}
	defer f.Close()
	lds, err := ot.NewLoaders(f)
	if err != nil {
		return buf
	}
	for i, ld := range lds {
		var d fontapi.Description
		d, buf = fontapi.Describe(ld, buf)
		if d.Family != "" {
			fontIndex = append(fontIndex, FontEntry{d.Family, p, i, d.Aspect.Weight, d.Aspect.Style == fontapi.StyleItalic})
		}
	}
	return buf
}

// fontFamilies returns the sorted, de-duplicated family names.
func FontFamilies() []string {
	seen := map[string]bool{}
	var out []string
	for _, e := range InstalledFonts() {
		if !seen[e.family] {
			seen[e.family] = true
			out = append(out, e.family)
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out
}

// findFont picks the upright face of family whose weight is closest to want.
func FindFont(family string, want fontapi.Weight) (FontEntry, bool) {
	best, bestD := FontEntry{}, fontapi.Weight(1e9)
	for _, e := range InstalledFonts() {
		if e.italic || !strings.EqualFold(e.family, family) {
			continue
		}
		d := e.weight - want
		if d < 0 {
			d = -d
		}
		if d < bestD {
			best, bestD = e, d
		}
	}
	return best, bestD < 1e9
}

// ---------------------------------------------------------------- loading

type loadedFace struct{ f *fontapi.Font }

func (l loadedFace) Face() *fontapi.Face { return fontapi.NewFace(l.f) }

// memFont is a font file held in memory; the font library (patched, see
// third_party/typesetting) reads its tables in place through Bytes.
type memFont struct {
	*bytes.Reader
	b []byte
}

func (m memFont) Bytes() []byte { return m.b }

// loadEntry parses exactly one face. The file is mapped, not read: tables
// stay in the file's pages (not counted as the editor's own memory) and
// glyph outlines are parsed when first drawn, so even a CJK font with
// tens of thousands of glyphs costs little.
func loadEntry(e FontEntry) (ff font.FontFace, ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	b, err := core.MapFile(e.path)
	if err != nil {
		if b, err = os.ReadFile(e.path); err != nil {
			return ff, false
		}
	}
	lds, err := ot.NewLoaders(memFont{bytes.NewReader(b), b})
	if err != nil || e.index >= len(lds) {
		return ff, false
	}
	ft, err := fontapi.NewFont(lds[e.index])
	if err != nil {
		return ff, false
	}
	return font.FontFace{Font: opentype.DescriptionToFont(ft.Describe()), Face: loadedFace{ft}}, true
}

// LoadFonts loads the code and UI fonts named in the settings (empty = default
// list), plus extra faces (the file icons). Only three faces are kept: code, UI regular and UI bold.
func LoadFonts(monoName, uiName string, extra ...font.FontFace) *Fonts {
	var coll []font.FontFace
	load := func(names []string, w fontapi.Weight) (font.Font, bool) {
		for _, n := range names {
			if n == "" {
				continue
			}
			if e, ok := FindFont(n, w); ok {
				if ff, ok := loadEntry(e); ok {
					coll = append(coll, ff)
					return ff.Font, true
				}
			}
		}
		return font.Font{}, false
	}
	f := &Fonts{}
	var ok bool
	if f.Mono, ok = load(append([]string{monoName}, DefaultMono...), fontapi.WeightNormal); !ok {
		coll = append(coll, gofont.Collection()...)
		f.Mono = font.Font{Typeface: "Go Mono"}
	}
	// Japanese in code: a fixed-width CJK face, tried before the UI font
	// (a proportional one) when the code font has no such glyphs, so every
	// kanji and kana is the same width and fills its two cells evenly.
	// (A font already holding them, as HackGen does, is used as it is.)
	load(DefaultMonoCJK, fontapi.WeightNormal)
	if f.UI, ok = load(append([]string{uiName}, DefaultUI...), fontapi.WeightNormal); !ok {
		f.UI = font.Font{Typeface: "Go"}
	}
	// Bold is drawn from the regular face (rich.FauxBold): a CJK bold face
	// would cost another ~13 MB of glyph outlines for a few headings.
	f.UIBold = f.UI
	f.UIBold.Weight = font.Bold
	rich.FauxBold = true
	coll = append(coll, extra...)            // the file icons
	coll = append(coll, gofont.Regular()...) // last-resort glyph fallback
	f.Shaper = text.NewShaper(text.NoSystemFonts(), text.WithCollection(coll))
	// Parsing leaves a lot of garbage behind; hand it back to the OS now.
	runtime.GC()
	debug.FreeOSMemory()
	return f
}
