package gpu

import (
	"hash/maphash"
	"image"
	"math"
	"os"
	"sync/atomic"

	"gioui.org/gpu/internal/driver"
	"gioui.org/internal/f32"
	"gioui.org/internal/f32color"
)

// Partial redraws. The window is drawn into a texture that is kept from one
// frame to the next; the frame is then copied to the screen. A frame is
// compared with the one before it, and only what lies in the area that
// changed is drawn again, so a tab being dragged costs the tab strip and not
// the whole window.

var damageSeed = maphash.MakeSeed()

// noDamage (RADGIN_FULLDRAW=1) draws every frame whole, as before.
var NoDamage = os.Getenv("RADGIN_DAMAGE") == "" // off by default: unstable on some machines; RADGIN_DAMAGE=1 turns it on

// opSig is what an image op looks like, so two frames can be compared. The
// keys of paths do not do: a path made again every frame has a new key, so
// the path data itself is hashed.
type opSig struct {
	clip     image.Rectangle
	mat      material
	ct       clipType
	hash     uint64
	off      f32.Point
	pclip    image.Rectangle
	lay      uint64 // the opacity layers the op is in
	volatile bool   // cannot be compared: always counts as changed
}

type retained struct {
	tex       driver.Texture
	size      image.Point
	prev      []opSig
	prevClear f32color.RGBA
	valid     bool
	cur       []opSig
	where     map[opSig][]int
	lastAreas []image.Rectangle
	lastFull  bool
	sinceFull int
	used      []bool
	todo      []imageOp
	active    []imageOp
	paths     []*pathOp
	owner     []int
	newIdx    []int
}

func (r *retained) release() {
	if r.tex != nil {
		r.tex.Release()
		r.tex = nil
	}
	r.valid = false
	r.lastFull = true
}

// hashPaths gives each new path op the hash of its data; it must run before
// the data is dropped.
func (d *drawOps) hashPaths() {
	for _, p := range d.pathOps {
		var h maphash.Hash
		h.SetSeed(damageSeed)
		h.Write(p.pathVerts)
		p.vhash = h.Sum64() ^ uint64(p.pathKey.strokeWidth*64) ^ boolBit(p.pathKey.outline)<<62 ^
			uint64(int64(p.pathKey.sx*4096))<<7 ^ uint64(int64(p.pathKey.sy*4096))<<19 ^
			uint64(int64(p.pathKey.hx*4096))<<31 ^ uint64(int64(p.pathKey.hy*4096))<<43
	}
}

func boolBit(b bool) uint64 {
	if b {
		return 1
	}
	return 0
}

func (g *gpu) signatures(ops []imageOp) []opSig {
	sigs := g.ret.cur[:0]
	for _, img := range ops {
		s := opSig{clip: img.clip, mat: img.material}
		s.mat.tex = nil
		var one *pathOp
		n := 0
		for p := img.path; p != nil; p = p.parent {
			if p.path {
				one = p
				n++
			}
		}
		switch {
		case n == 1:
			s.ct = clipTypePath
			s.hash, s.off, s.pclip = one.vhash, one.off, one.clip
		case n > 1:
			s.ct = clipTypeIntersection
			s.volatile = true
		}
		sigs = append(sigs, s)
	}
	for li, l := range g.drawOps.layers {
		for i := l.opStart; i < l.opEnd && i < len(sigs); i++ {
			sigs[i].lay = sigs[i].lay*1000003 + uint64(math.Float32bits(l.opacity)) + uint64(l.depth)<<40 + uint64(li)<<48 + 1
		}
	}
	g.ret.cur = sigs
	return sigs
}

// damage is the area that differs from the previous frame. full tells that
// the whole window has to be drawn.
func (g *gpu) damage(sigs []opSig, viewport image.Point) (areas []image.Rectangle, full bool) {
	r := &g.ret
	all := image.Rectangle{Max: viewport}
	if NoDamage || !r.valid || r.prevClear != g.drawOps.clearColor || !g.drawOps.clear {
		return []image.Rectangle{all}, true
	}
	var rects []image.Rectangle
	add := func(c image.Rectangle) {
		if c = c.Intersect(all); !c.Empty() {
			rects = append(rects, c)
		}
	}
	prev := r.prev
	if r.where == nil {
		r.where = map[opSig][]int{}
	}
	clear(r.where)
	for i, s := range prev {
		if !s.volatile {
			r.where[s] = append(r.where[s], i)
		}
	}
	used := r.used[:0]
	for range prev {
		used = append(used, false)
	}
	r.used = used
	last := -1
	for _, s := range sigs {
		if s.volatile {
			add(s.clip)
			continue
		}
		idx := r.where[s]
		for len(idx) > 0 && used[idx[0]] {
			idx = idx[1:]
		}
		if len(idx) == 0 {
			add(s.clip)
			continue
		}
		j := idx[0]
		used[j] = true
		r.where[s] = idx[1:]
		if j < last { // drawn in another order than before
			return []image.Rectangle{all}, true
		}
		last = j
	}
	for i, s := range prev {
		if s.volatile || !used[i] {
			add(s.clip)
		}
	}
	if len(rects) > 120 {
		return []image.Rectangle{all}, true
	}
	rects = mergeRects(rects, 8)
	total := 0
	for _, c := range rects {
		total += c.Dx() * c.Dy()
	}
	if total*10 > all.Dx()*all.Dy()*6 {
		return []image.Rectangle{all}, true
	}
	return rects, false
}

// mergeRects joins rectangles that overlap, then the ones nearest each other
// until at most n are left.
func mergeRects(r []image.Rectangle, n int) []image.Rectangle {
	for again := true; again; {
		again = false
	outer:
		for i := 0; i < len(r); i++ {
			for j := i + 1; j < len(r); j++ {
				if r[i].Overlaps(r[j]) {
					r[i] = r[i].Union(r[j])
					r = append(r[:j], r[j+1:]...)
					again = true
					break outer
				}
			}
		}
	}
	for len(r) > n {
		bi, bj, best := 0, 1, -1
		for i := 0; i < len(r); i++ {
			for j := i + 1; j < len(r); j++ {
				u := r[i].Union(r[j])
				grow := u.Dx()*u.Dy() - r[i].Dx()*r[i].Dy() - r[j].Dx()*r[j].Dy()
				if best < 0 || grow < best {
					bi, bj, best = i, j, grow
				}
			}
		}
		r[bi] = r[bi].Union(r[bj])
		r = append(r[:bj], r[bj+1:]...)
	}
	return r
}

// drawRetained draws the frame into the kept texture, only where it
// changed, and copies that to the window.
func (g *gpu) drawRetained(defFBO driver.Texture, load driver.LoadDesc, viewport image.Point, sigs []opSig, areas []image.Rectangle, full bool) {
	r := &g.ret
	rd := g.renderer
	if r.tex == nil || r.size != viewport {
		r.release()
		tex, err := g.ctx.NewTexture(driver.TextureFormatSRGBA, viewport.X, viewport.Y,
			driver.FilterNearest, driver.FilterNearest,
			driver.BufferBindingTexture|driver.BufferBindingFramebuffer)
		if err != nil {
			panic(err)
		}
		r.tex, r.size = tex, viewport
	}
	if len(areas) > 0 {
		ld := driver.LoadDesc{Action: driver.LoadActionKeep}
		if full {
			ld = driver.LoadDesc{Action: driver.LoadActionClear, ClearColor: g.drawOps.clearColor}
		}
		g.ctx.BeginRenderPass(r.tex, ld)
		for _, area := range areas {
			todo := r.todo[:0]
			if !full {
				todo = append(todo, imageOp{clip: area, material: material{
					material: materialColor, opaque: true, color: g.drawOps.clearColor}})
			}
			for all, i := g.drawOps.imageOps, 0; i < len(all); i++ {
				img := all[i]
				i += img.layerOps // what is in a layer is already drawn into it
				img.layerOps = 0
				if full || !img.clip.Intersect(area).Empty() {
					todo = append(todo, img)
				}
			}
			r.todo = todo
			g.ctx.Viewport(area.Min.X, area.Min.Y, area.Dx(), area.Dy())
			rd.drawOps(true, area.Min.Mul(-1), area.Size(), todo)
		}
		g.ctx.EndRenderPass()
		g.ctx.PrepareTexture(r.tex)
	}
	r.prev, r.cur = sigs, r.prev[:0]
	r.prevClear = g.drawOps.clearColor
	r.valid = true

	full2 := image.Rectangle{Max: viewport}
	// The window's buffer holds the frame from two presents ago when
	// BufferAge2: then what changed in the last two frames is enough.
	var comp []image.Rectangle
	if BufferAge2 && !full && !r.lastFull && r.sinceFull < 180 {
		comp = mergeRects(append(append([]image.Rectangle(nil), areas...), r.lastAreas...), 8)
	} else {
		comp = []image.Rectangle{full2}
		r.sinceFull = 0
	}
	r.sinceFull++
	if full {
		dmgFull.Add(1)
	} else {
		dmgPart.Add(1)
	}
	for _, a := range areas {
		dmgArea.Add(uint64(a.Dx() * a.Dy()))
	}
	for _, a := range comp {
		dmgComp.Add(uint64(a.Dx() * a.Dy()))
	}
	r.lastAreas = append(r.lastAreas[:0], areas...)
	r.lastFull = full
	load.Action = driver.LoadActionKeep
	g.ctx.BeginRenderPass(defFBO, load)
	for _, c := range comp {
		uvScale, uvOffset := texSpaceTransform(f32.FRect(c), viewport)
		uvTrans := f32.AffineId().Scale(f32.Point{}, uvScale).Offset(uvOffset)
		g.ctx.Viewport(c.Min.X, c.Min.Y, c.Dx(), c.Dy())
		rd.drawOps(false, c.Min.Mul(-1), c.Size(), []imageOp{{
			clip: c,
			material: material{
				material: materialTexture,
				tex:      r.tex,
				uvTrans:  uvTrans,
				opacity:  1,
			},
		}})
	}
	g.ctx.EndRenderPass()
}

// BufferAge2 tells that the window's buffers keep their pictures and are
// presented in turn, so the one drawn next shows the frame of two presents ago.
var BufferAge2 bool

// cullToDamage keeps the ops that touch the changed areas, and the paths
// they use; nothing else has to be prepared. An opacity layer stays or goes
// whole.
func (g *gpu) cullToDamage(areas []image.Rectangle) {
	r := &g.ret
	d := &g.drawOps
	d.markGen++
	hits := func(c image.Rectangle) bool {
		for _, a := range areas {
			if !c.Intersect(a).Empty() {
				return true
			}
		}
		return false
	}
	n := len(d.imageOps)
	// the outermost layer each op is in
	owner := r.owner[:0]
	for range n {
		owner = append(owner, -1)
	}
	r.owner = owner
	outer := func(li int) int {
		for d.layers[li].parent != -1 {
			li = d.layers[li].parent
		}
		return li
	}
	unit := make([]image.Rectangle, len(d.layers))
	for li, l := range d.layers {
		if l.parent != -1 {
			continue
		}
		for i := l.opStart; i < l.opEnd && i < n; i++ {
			owner[i] = li
			unit[li] = unit[li].Union(d.imageOps[i].clip)
		}
	}
	ops := r.active[:0]
	paths := r.paths[:0]
	newIdx := r.newIdx[:0]
	for i, img := range d.imageOps {
		newIdx = append(newIdx, len(ops))
		keep := false
		if owner[i] == -1 {
			keep = hits(img.clip)
		} else {
			keep = hits(unit[owner[i]])
		}
		if !keep {
			if img.material.material == materialTexture {
				g.renderer.texHandle(g.cache, img.material.data) // keep it alive
			}
			continue
		}
		ops = append(ops, img)
		for p := img.path; p != nil; p = p.parent {
			if p.path && p.mark != d.markGen {
				p.mark = d.markGen
				paths = append(paths, p)
			}
		}
	}
	newIdx = append(newIdx, len(ops))
	r.active, r.paths, r.newIdx = ops, paths, newIdx
	if len(d.layers) > 0 {
		lnew := make([]int, len(d.layers))
		var layers []opacityLayer
		for li, l := range d.layers {
			if o := outer(li); !hits(unit[o]) {
				lnew[li] = -1
				continue
			}
			lnew[li] = len(layers)
			l.opStart, l.opEnd = newIdx[min(l.opStart, n)], newIdx[min(l.opEnd, n)]
			layers = append(layers, l)
		}
		for i := range layers {
			if layers[i].parent != -1 {
				layers[i].parent = lnew[layers[i].parent]
			}
		}
		d.layers = layers
	}
	d.imageOps, d.pathOps = ops, paths
}

var dmgFull, dmgPart, dmgArea, dmgComp atomic.Uint64

// DamageStats: frames drawn whole, frames drawn in part, the pixels drawn in
// those, and the pixels copied to the window.
func DamageStats() (full, part, area, comp uint64) {
	return dmgFull.Load(), dmgPart.Load(), dmgArea.Load(), dmgComp.Load()
}
