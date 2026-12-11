// SPDX-License-Identifier: Unlicense OR MIT

package gpu

// Radgin: a cache of path coverage across frames.
//
// Gio renders the coverage of every clip path (each run of text, each
// rounded rectangle) into an atlas again on every frame. For an editor
// that redraws on each pointer move at the display's rate, that is most
// of the GPU's work, though the paths rarely change. Here a path seen in
// two frames running at the same size and sub-pixel offset keeps its
// coverage in a separate, persistent atlas, and later frames only sample
// it. Paths recorded anew each frame (their keys change) never get in, so
// they cannot fill the cache with entries that are never used again.
//
// The cache atlas is filled from fresh (cleared) space only; when it is
// full, everything is dropped and the next frames fill it again.

import (
	"image"
	"sync/atomic"

	"gioui.org/gpu/internal/driver"
)

const (
	cacheBase     = 1 << 20 // placement.Idx of the cache's pages starts here
	cachePageSize = 1024
	cacheMaxPages = 4
	cacheMaxDim   = 512 // larger paths are drawn every frame, as before
)

// PathStats counts, since the start, every clip path that was to be drawn
// (total), those found in the cache (hit), those entered into it (added)
// and those too large or not paths at all (skipped).
var pathTotal, pathHit, pathAdded, pathSkipped atomic.Uint64

func PathStats() (total, hit, added, skipped uint64) {
	return pathTotal.Load(), pathHit.Load(), pathAdded.Load(), pathSkipped.Load()
}

type stencilKey struct {
	key    opKey
	w, h   int
	dx, dy float32 // the path's offset within its clip area
}

type stencilCache struct {
	pack    packer
	entries map[stencilKey]placement
	seen    map[stencilKey]struct{} // last frame's paths
	now     map[stencilKey]struct{} // this frame's
	draw    []*pathOp               // new entries, to render this frame
	fresh   []bool                  // pages to clear before drawing
	reset   bool
}

func stencilKeyOf(p *pathOp) stencilKey {
	return stencilKey{key: p.pathKey, w: p.clip.Dx(), h: p.clip.Dy(),
		dx: p.off.X - float32(p.clip.Min.X), dy: p.off.Y - float32(p.clip.Min.Y)}
}

// place finds p in the cache or adds it; false means draw it this frame
// in the per-frame atlas.
func (c *stencilCache) place(p *pathOp) bool {
	if c.entries == nil {
		c.entries = map[stencilKey]placement{}
		c.seen = map[stencilKey]struct{}{}
		c.now = map[stencilKey]struct{}{}
		c.pack.maxDims = image.Pt(cachePageSize, cachePageSize)
	}
	pathTotal.Add(1)
	if !p.path || p.clip.Dx() > cacheMaxDim || p.clip.Dy() > cacheMaxDim {
		pathSkipped.Add(1)
		return false
	}
	k := stencilKeyOf(p)
	if pl, ok := c.entries[k]; ok {
		pathHit.Add(1)
		p.place = pl
		return true
	}
	c.now[k] = struct{}{}
	if _, ok := c.seen[k]; !ok || c.reset {
		return false // new this frame: maybe not stable
	}
	pl, ok := c.pack.add(p.clip.Size())
	if !ok || pl.Idx >= cacheMaxPages {
		c.reset = true // full: start again next frame
		return false
	}
	for len(c.fresh) <= pl.Idx {
		c.fresh = append(c.fresh, true)
	}
	pl.Idx += cacheBase
	c.entries[k] = pl
	pathAdded.Add(1)
	p.place = pl
	c.draw = append(c.draw, p)
	return true
}

// begin starts a frame: drop everything if the atlas filled up.
func (c *stencilCache) begin() {
	c.draw = c.draw[:0]
	c.seen, c.now = c.now, c.seen
	clear(c.now)
	if c.reset {
		c.reset = false
		c.pack.clear()
		clear(c.entries)
		c.fresh = c.fresh[:0]
	}
}

// render draws this frame's new entries into the cache's pages.
func (r *renderer) renderStencilCache(pathCache *opCache) {
	c := &r.scache
	s := r.pather.stenciler
	sizes := make([]image.Point, len(c.pack.sizes))
	for i := range sizes {
		sizes[i] = image.Pt(cachePageSize, cachePageSize)
	}
	before := len(s.cache.fbos)
	s.cache.resize(s.ctx, driver.TextureFormatFloat, sizes)
	for i := before; i < len(s.cache.fbos) && i < len(c.fresh); i++ {
		c.fresh[i] = true // a new texture: clear it first
	}
	if len(c.draw) == 0 {
		return
	}
	page := -1
	for _, p := range c.draw {
		if idx := p.place.Idx - cacheBase; idx != page {
			if page != -1 {
				s.ctx.EndRenderPass()
			}
			page = idx
			d := driver.LoadDesc{Action: driver.LoadActionKeep}
			if c.fresh[idx] {
				d.Action, c.fresh[idx] = driver.LoadActionClear, false
			}
			s.ctx.BeginRenderPass(s.cache.fbos[idx].tex, d)
			s.ctx.BindPipeline(s.pipeline.pipeline.pipeline)
			s.ctx.BindIndexBuffer(s.indexBuf)
		}
		v, _ := pathCache.get(p.pathKey)
		s.stencilPath(p.clip, p.off, p.place.Pos, v.data)
	}
	s.ctx.EndRenderPass()
}
