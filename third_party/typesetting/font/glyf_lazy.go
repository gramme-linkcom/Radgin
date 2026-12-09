// SPDX-License-Identifier: Unlicense OR BSD-3-Clause

package font

import (
	"sync"

	"github.com/go-text/typesetting/font/opentype/tables"
)

// Radgin patch: the 'glyf' table is parsed one glyph at a time, when the
// glyph is first used, instead of all at once when the font is loaded. A CJK
// font has tens of thousands of glyphs of which an editor draws a few
// hundred, and the parsed outlines of all of them took ~10 MB.
type lazyGlyf struct {
	raw  []byte
	loca []uint32

	mu    sync.Mutex
	cache map[tables.GlyphID]tables.Glyph
}

func newLazyGlyf(raw []byte, loca []uint32) *lazyGlyf {
	if len(loca) == 0 {
		return nil
	}
	return &lazyGlyf{raw: raw, loca: loca, cache: map[tables.GlyphID]tables.Glyph{}}
}

func (g *lazyGlyf) len() int {
	if g == nil {
		return 0
	}
	return len(g.loca) - 1
}

// at returns glyph i (the zero glyph if it has no outline or is malformed).
func (g *lazyGlyf) at(i tables.GlyphID) tables.Glyph {
	if int(i) >= g.len() {
		return tables.Glyph{}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if gl, ok := g.cache[i]; ok {
		return gl
	}
	var gl tables.Glyph
	start, end := g.loca[i], g.loca[i+1]
	if start < end && int(end) <= len(g.raw) {
		if p, _, err := tables.ParseGlyph(g.raw[start:end]); err == nil {
			gl = p
		}
	}
	g.cache[i] = gl
	return gl
}
