package font

type glyphExtents struct {
	valid   bool
	extents GlyphExtents
}

// extentsCache is allocated in pages of 256 glyphs as they are used (Radgin
// patch): a CJK font has 20,000 glyphs or more, and a full table cost about
// half a megabyte per face up front, while an editor shows a few hundred.
type extentsCache struct {
	n     int
	pages [][]glyphExtents
}

func newExtentsCache(n int) extentsCache {
	return extentsCache{n: n, pages: make([][]glyphExtents, (n+255)/256)}
}

func (ec *extentsCache) get(gid GID) (GlyphExtents, bool) {
	if int(gid) >= ec.n {
		return GlyphExtents{}, false
	}
	p := ec.pages[gid>>8]
	if p == nil {
		return GlyphExtents{}, false
	}
	ge := p[gid&255]
	return ge.extents, ge.valid
}

func (ec *extentsCache) set(gid GID, extents GlyphExtents) {
	if int(gid) >= ec.n {
		return
	}
	p := ec.pages[gid>>8]
	if p == nil {
		p = make([]glyphExtents, 256)
		ec.pages[gid>>8] = p
	}
	p[gid&255] = glyphExtents{valid: true, extents: extents}
}

func (ec *extentsCache) reset() {
	for i := range ec.pages {
		ec.pages[i] = nil
	}
}

func (f *Face) GlyphExtents(glyph GID) (GlyphExtents, bool) {
	if e, ok := f.extentsCache.get(glyph); ok {
		return e, ok
	}
	e, ok := f.glyphExtentsRaw(glyph)
	if ok {
		f.extentsCache.set(glyph, e)
	}
	return e, ok
}
