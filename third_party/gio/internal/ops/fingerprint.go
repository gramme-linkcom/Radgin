package ops

import (
	"encoding/binary"
	"hash/maphash"
)

// ---------------------------------------------------------------- what a frame's operations amount to
//
// Two frames whose operations are byte for byte the same, with the same
// references, draw the same picture: the window then need not draw and
// present it again.

var fpSeed = maphash.MakeSeed()

// Fingerprint is what an Ops list held, calls into other lists included,
// when Take read it.
type Fingerprint struct {
	sum  uint64
	ok   bool  // Take has run since the last Clear
	refs []any // the references that are neither strings nor lists
}

// fpWalk is one Take in progress.
type fpWalk struct {
	h    maphash.Hash
	seen []*Ops // the lists read so far (a list may call itself)
	refs []any
}

// Take records o into f, reusing f's memory.
func (f *Fingerprint) Take(o *Ops) {
	w := fpWalk{refs: f.refs[:0], seen: make([]*Ops, 0, 8)}
	w.h.SetSeed(fpSeed)
	w.ops(o)
	f.refs = w.refs
	f.sum, f.ok = w.h.Sum64(), true
}

func (w *fpWalk) uint(v int) {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], uint64(v))
	w.h.Write(b[:])
}

func (w *fpWalk) ops(o *Ops) {
	w.seen = append(w.seen, o)
	w.uint(len(o.data))
	w.h.Write(o.data)
	w.uint(len(o.refs))
	for _, r := range o.refs {
		switch r := r.(type) {
		case *string:
			// strings live in a buffer that is reused: the pointer says
			// nothing, the text does
			w.h.WriteByte(1)
			w.uint(len(*r))
			w.h.WriteString(*r)
		case *Ops:
			// a list called from this one, recorded elsewhere, and maybe
			// recorded again under the same pointer: read what it holds
			w.h.WriteByte(2)
			at := -1
			for i, s := range w.seen {
				if s == r {
					at = i
					break
				}
			}
			if at >= 0 {
				w.uint(at)
			} else {
				w.uint(-1)
				w.ops(r)
			}
		default:
			// kept as it is, and compared by identity
			w.h.WriteByte(3)
			w.refs = append(w.refs, r)
		}
	}
}

// Clear forgets what f held: it equals nothing.
func (f *Fingerprint) Clear() {
	f.refs = f.refs[:0]
	f.sum, f.ok = 0, false
}

// Equal reports whether f and g were taken from the same operations. A
// reference that cannot be compared counts as different.
func (f *Fingerprint) Equal(g *Fingerprint) (eq bool) {
	if !f.ok || !g.ok || f.sum != g.sum || len(f.refs) != len(g.refs) {
		return false
	}
	defer func() {
		if recover() != nil {
			eq = false
		}
	}()
	for i, r := range f.refs {
		if r != g.refs[i] {
			return false
		}
	}
	return true
}

// IsClear reports whether f holds nothing (Clear ran, or Take never did).
func (f *Fingerprint) IsClear() bool { return !f.ok }
