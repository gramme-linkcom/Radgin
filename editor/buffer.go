package editor

import (
	"bytes"
	"io"
	"sort"
	"strings"
	"unicode/utf8"
)

// buffer holds the document as a piece table: the text is a list of pieces,
// each a byte range of the original text (orig, possibly a mapped file that
// is never copied into memory) or of the text added since (add, only ever
// appended to). An edit only changes the list, so a file of gigabytes costs
// little memory, and undo can keep pieces instead of copies of the text.
//
// Offsets are in runes (that is also what Gio's IME protocol uses). Lines
// are indexed sparsely: every block of about blockLines lines records where
// it starts, and the lines inside a block are found by scanning it when
// needed (a few recent blocks are kept).
type Buffer struct {
	orig   []byte
	add    []byte
	pcs    []piece
	ps     []int // ps[k]: byte offset where piece k starts; ps[len(pcs)] == NBytes
	NBytes int   // length in bytes
	nr     int   // length in runes
	nl     int   // number of lines

	// block j starts at line bl[j], rune br[j], byte bb[j]
	bl, br, bb []int

	Version int

	blocks [8]lineBlock // recently scanned blocks
	nextB  int
	tmp    []byte // scratch for a line spanning pieces

	// the pieces the last replace removed and inserted (for undo)
	lastOld, lastNew []piece

	allVer  int // whole text as runes, for the C++ analysis of ordinary files
	all     []rune
	longVer int // last long line decoded, reused while unchanged
	longL   int
	long    []rune
}

type piece struct {
	add bool // in add, else in orig
	off int  // byte offset in its source
	n   int  // length in bytes
}

type lineBlock struct {
	ver, j int
	r, b   []int // start of each of the block's lines, in runes and bytes
}

const blockLines = 64

func (b *Buffer) setText(s string) { b.setBytes([]byte(s)) }

// setBytes takes ownership of d, turning \r\n and \r into \n.
func (b *Buffer) setBytes(d []byte) {
	if bytes.IndexByte(d, '\r') >= 0 {
		w := 0
		for i := 0; i < len(d); i++ {
			c := d[i]
			if c == '\r' {
				if i+1 < len(d) && d[i+1] == '\n' {
					continue
				}
				c = '\n'
			}
			d[w] = c
			w++
		}
		d = d[:w]
	}
	if !utf8.Valid(d) {
		d = []byte(string([]rune(string(d)))) // bad bytes become U+FFFD, as []rune(s) did
	}
	b.setOrig(d)
}

// setOrig makes d (valid UTF-8 with \n line ends, never modified) the text.
func (b *Buffer) setOrig(d []byte) {
	b.orig, b.add = d, nil
	b.pcs = b.pcs[:0]
	if len(d) > 0 {
		b.pcs = append(b.pcs, piece{off: 0, n: len(d)})
	}
	b.reindexPieces()
	b.bl, b.br, b.bb = []int{0}, []int{0}, []int{0}
	nr, nl := 0, 1
	scanLines(d, 0, func(r, at int) {
		if nl%blockLines == 0 {
			b.bl, b.br, b.bb = append(b.bl, nl), append(b.br, r), append(b.bb, at)
		}
		nl++
	}, &nr)
	b.nr, b.nl = nr, nl
	b.Version++
	b.all, b.long = nil, nil
	b.lastOld, b.lastNew = nil, nil
}

// scanLines walks p (starting at byte base, rune *nr) and calls fn with the
// rune and byte offset of each line start after a '\n'. *nr ends as the rune
// count up to the end of p.
func scanLines(p []byte, base int, fn func(r, at int), nr *int) {
	i := 0
	for i < len(p) {
		j := bytes.IndexByte(p[i:], '\n')
		if j < 0 {
			*nr += utf8.RuneCount(p[i:])
			return
		}
		*nr += utf8.RuneCount(p[i:i+j]) + 1
		i += j + 1
		fn(*nr, base+i)
	}
}

func (b *Buffer) reindexPieces() {
	b.ps = b.ps[:0]
	at := 0
	for _, p := range b.pcs {
		b.ps = append(b.ps, at)
		at += p.n
	}
	b.ps = append(b.ps, at)
	b.NBytes = at
}

func (b *Buffer) src(p piece) []byte {
	if p.add {
		return b.add[p.off : p.off+p.n]
	}
	return b.orig[p.off : p.off+p.n]
}

// pieceAt is the piece holding byte pos (len(pcs) at the end).
func (b *Buffer) pieceAt(pos int) int {
	return sort.Search(len(b.pcs), func(k int) bool { return b.ps[k+1] > pos })
}

// each calls fn with the bytes [lo, hi) in pieces, as they are stored.
func (b *Buffer) each(lo, hi int, fn func([]byte)) {
	for k := b.pieceAt(lo); lo < hi && k < len(b.pcs); k++ {
		s := b.src(b.pcs[k])
		off := lo - b.ps[k]
		m := min(len(s)-off, hi-lo)
		fn(s[off : off+m])
		lo += m
	}
}

// view returns the bytes [lo, hi): stored ones when they lie in one piece,
// else a copy in b.tmp (valid until the next view). Do not modify.
func (b *Buffer) view(lo, hi int) []byte {
	if lo >= hi {
		return nil
	}
	k := b.pieceAt(lo)
	if k < len(b.pcs) && hi <= b.ps[k+1] {
		s := b.src(b.pcs[k])
		return s[lo-b.ps[k] : hi-b.ps[k]]
	}
	b.tmp = b.tmp[:0]
	b.each(lo, hi, func(p []byte) { b.tmp = append(b.tmp, p...) })
	return b.tmp
}

func (b *Buffer) String() string {
	var sb strings.Builder
	sb.Grow(b.NBytes)
	b.each(0, b.NBytes, func(p []byte) { sb.Write(p) })
	return sb.String()
}

// WriteTo writes the text (\n line ends).
func (b *Buffer) WriteTo(w io.Writer) (int64, error) { return b.Snapshot().WriteTo(w) }

// bufSnap is the text at one moment; it stays valid while the buffer
// changes, so it can be written out on another goroutine.
type Snapshot struct {
	orig, add []byte
	pcs       []piece
}

func (b *Buffer) Snapshot() *Snapshot {
	return &Snapshot{b.orig, b.add, append([]piece(nil), b.pcs...)}
}

func (s *Snapshot) WriteTo(w io.Writer) (int64, error) {
	var n int64
	for _, p := range s.pcs {
		src := s.orig
		if p.add {
			src = s.add
		}
		m, err := w.Write(src[p.off : p.off+p.n])
		n += int64(m)
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

func (b *Buffer) Len() int       { return b.nr }
func (b *Buffer) lineCount() int { return b.nl }

// blockOf is the block holding line i.
func (b *Buffer) blockOf(i int) int {
	return sort.Search(len(b.bl), func(k int) bool { return b.bl[k] > i }) - 1
}

// block returns the line starts of block j, scanning it if needed.
func (b *Buffer) block(j int) *lineBlock {
	for k := range b.blocks {
		if c := &b.blocks[k]; c.ver == b.Version && c.j == j && c.r != nil {
			return c
		}
	}
	c := &b.blocks[b.nextB]
	b.nextB = (b.nextB + 1) % len(b.blocks)
	c.ver, c.j = b.Version, j
	c.r, c.b = append(c.r[:0], b.br[j]), append(c.b[:0], b.bb[j])
	lines := b.nl - b.bl[j]
	hi := b.NBytes
	if j+1 < len(b.bl) {
		lines, hi = b.bl[j+1]-b.bl[j], b.bb[j+1]
	}
	nr := b.br[j]
	pos := b.bb[j]
	for k := b.pieceAt(pos); len(c.r) < lines && k < len(b.pcs); k++ {
		s := b.src(b.pcs[k])
		off := pos - b.ps[k]
		m := min(len(s)-off, hi-pos)
		base := pos
		scanLines(s[off:off+m], base, func(r, at int) {
			if len(c.r) < lines {
				c.r, c.b = append(c.r, r), append(c.b, at)
			}
		}, &nr)
		pos += m
	}
	return c
}

func (b *Buffer) lineStart(i int) int {
	j := b.blockOf(i)
	return b.block(j).r[i-b.bl[j]]
}

func (b *Buffer) lineByteStart(i int) int {
	j := b.blockOf(i)
	return b.block(j).b[i-b.bl[j]]
}

// lineEnd is the offset of the line's '\n' (or len for the last line).
func (b *Buffer) lineEnd(i int) int {
	if i+1 < b.nl {
		return b.lineStart(i+1) - 1
	}
	return b.nr
}

func (b *Buffer) lineByteEnd(i int) int {
	if i+1 < b.nl {
		return b.lineByteStart(i+1) - 1
	}
	return b.NBytes
}

// lineBytes is line i without its '\n' (see view).
func (b *Buffer) lineBytes(i int) []byte { return b.view(b.lineByteStart(i), b.lineByteEnd(i)) }

// line returns line i as runes. The slice is the caller's (or, for a very
// long line, shared and never modified).
func (b *Buffer) line(i int) []rune {
	n := b.lineEnd(i) - b.lineStart(i)
	if n > 4096 {
		if b.long != nil && b.longVer == b.Version && b.longL == i {
			return b.long
		}
		b.long, b.longVer, b.longL = decodeInto(nil, b.lineBytes(i), n), b.Version, i
		return b.long
	}
	return decodeInto(nil, b.lineBytes(i), n)
}

// lineInto decodes line i into dst's storage; for loops over many lines.
func (b *Buffer) lineInto(i int, dst []rune) []rune {
	return decodeInto(dst[:0], b.lineBytes(i), b.lineEnd(i)-b.lineStart(i))
}

func decodeInto(dst []rune, p []byte, n int) []rune {
	if cap(dst) < n {
		dst = make([]rune, 0, n)
	}
	dst = dst[:n]
	if len(p) == n {
		for i, c := range p {
			dst[i] = rune(c)
		}
		return dst
	}
	k := 0
	for _, r := range string(p) {
		if k == n {
			break
		}
		dst[k] = r
		k++
	}
	return dst
}

// lineOf returns the 0-based line containing offset off.
func (b *Buffer) lineOf(off int) int {
	j := sort.Search(len(b.br), func(k int) bool { return b.br[k] > off }) - 1
	if j < 0 {
		return 0
	}
	c := b.block(j)
	return b.bl[j] + sort.Search(len(c.r), func(k int) bool { return c.r[k] > off }) - 1
}

// byteOf turns a rune offset into a byte offset.
func (b *Buffer) byteOf(off int) int {
	off = b.clamp(off)
	l := b.lineOf(off)
	col := off - b.lineStart(l)
	lo, hi := b.lineByteStart(l), b.lineByteEnd(l)
	if hi-lo == b.lineEnd(l)-b.lineStart(l) {
		return lo + col
	}
	p := b.view(lo, hi)
	i := 0
	for ; col > 0 && i < len(p); col-- {
		_, w := utf8.DecodeRune(p[i:])
		i += w
	}
	return lo + i
}

// at returns the rune at off (0 outside the text).
func (b *Buffer) at(off int) rune {
	if off < 0 || off >= b.nr {
		return 0
	}
	i := b.byteOf(off)
	r, _ := utf8.DecodeRune(b.view(i, min(i+utf8.UTFMax, b.NBytes)))
	return r
}

// slice returns the runes in [start, end).
func (b *Buffer) slice(start, end int) []rune {
	start, end = b.clamp(start), b.clamp(end)
	if start >= end {
		return nil
	}
	return decodeInto(nil, b.view(b.byteOf(start), b.byteOf(end)), end-start)
}

func (b *Buffer) str(start, end int) string {
	start, end = b.clamp(start), b.clamp(end)
	if start >= end {
		return ""
	}
	return string(b.view(b.byteOf(start), b.byteOf(end)))
}

// runes is the whole text as runes, kept until the next change. Only the
// C++ analysis needs it, and only for files of ordinary size.
func (b *Buffer) runes() []rune {
	if b.all == nil || b.allVer != b.Version {
		b.all, b.allVer = decodeInto(nil, b.view(0, b.NBytes), b.nr), b.Version
	}
	return b.all
}

func (b *Buffer) clamp(off int) int {
	if off < 0 {
		return 0
	}
	if off > b.nr {
		return b.nr
	}
	return off
}

// replace substitutes [start,end) with s and returns the number of
// newlines added minus removed.
func (b *Buffer) replace(start, end int, s []rune) int {
	var ins []piece
	if len(s) > 0 {
		enc := string(s)
		ins = []piece{{add: true, off: len(b.add), n: len(enc)}}
		b.add = append(b.add, enc...)
	}
	return b.replaceP(start, end, ins, len(s))
}

// replaceP substitutes [start,end) with pieces (of nr runes) of this
// buffer's sources. lastOld and lastNew are set to what was taken out and
// put in.
func (b *Buffer) replaceP(start, end int, ins []piece, nr int) int {
	start, end = b.clamp(start), b.clamp(end)
	if start > end {
		start, end = end, start
	}
	ba, be := b.byteOf(start), b.byteOf(end)
	j0 := sort.Search(len(b.br), func(k int) bool { return b.br[k] > start }) - 1

	// pieces: the parts before ba, the insertion, the parts after be
	var out, old, after []piece
	for k, p := range b.pcs {
		ps, pe := b.ps[k], b.ps[k+1]
		if ps < ba {
			out = append(out, piece{p.add, p.off, min(pe, ba) - ps})
		}
		if lo, hi := max(ps, ba), min(pe, be); lo < hi {
			old = append(old, piece{p.add, p.off + lo - ps, hi - lo})
		}
		if pe > be {
			lo := max(ps, be)
			after = append(after, piece{p.add, p.off + lo - ps, pe - lo})
		}
	}
	out = appendPieces(out, ins)
	out = append(out, after...)

	removed, added, nbIns := 0, 0, 0
	for _, p := range old {
		removed += bytes.Count(b.src(p), []byte{'\n'})
	}
	for _, p := range ins {
		added += bytes.Count(b.src(p), []byte{'\n'})
		nbIns += p.n
	}
	b.pcs = out
	b.reindexPieces()

	// line blocks: drop the ones whose first line started in the removed
	// text, move the rest along
	k1 := j0 + 1
	for k1 < len(b.br) && b.br[k1] <= end {
		k1++
	}
	if k1 > j0+1 {
		b.bl = append(b.bl[:j0+1], b.bl[k1:]...)
		b.br = append(b.br[:j0+1], b.br[k1:]...)
		b.bb = append(b.bb[:j0+1], b.bb[k1:]...)
	}
	dl, dr, db := added-removed, nr-(end-start), nbIns-(be-ba)
	for k := j0 + 1; k < len(b.bl); k++ {
		b.bl[k] += dl
		b.br[k] += dr
		b.bb[k] += db
	}
	b.nl += dl
	b.nr += dr
	b.Version++
	b.lastOld, b.lastNew = old, ins
	if lines := b.blockLen(j0); lines > 4*blockLines {
		b.splitBlock(j0)
	}
	return dl
}

func appendPieces(out, ins []piece) []piece {
	for _, p := range ins {
		if p.n == 0 {
			continue
		}
		// typing extends the piece it continues
		if n := len(out); n > 0 && out[n-1].add == p.add && out[n-1].off+out[n-1].n == p.off {
			out[n-1].n += p.n
			continue
		}
		out = append(out, p)
	}
	return out
}

func (b *Buffer) blockLen(j int) int {
	if j+1 < len(b.bl) {
		return b.bl[j+1] - b.bl[j]
	}
	return b.nl - b.bl[j]
}

// splitBlock cuts an overgrown block (after a large paste) into normal ones.
func (b *Buffer) splitBlock(j int) {
	// scanned directly, not through block(): that would keep the starts of
	// all its lines (millions, after undoing the removal of a huge text)
	lines, hi := b.blockLen(j), b.NBytes
	if j+1 < len(b.bl) {
		hi = b.bb[j+1]
	}
	var nl, nr, nb []int
	i, r := 1, b.br[j]
	pos := b.bb[j]
	b.each(b.bb[j], hi, func(p []byte) {
		scanLines(p, pos, func(rs, at int) {
			if i < lines && i%blockLines == 0 {
				nl, nr, nb = append(nl, b.bl[j]+i), append(nr, rs), append(nb, at)
			}
			i++
		}, &r)
		pos += len(p)
	})
	b.bl = append(b.bl[:j+1], append(nl, b.bl[j+1:]...)...)
	b.br = append(b.br[:j+1], append(nr, b.br[j+1:]...)...)
	b.bb = append(b.bb[:j+1], append(nb, b.bb[j+1:]...)...)
	b.Version++ // block numbers moved: drop the scanned ones
}

// piecesLen is the length in bytes of a piece list.
func piecesLen(ps []piece) int {
	n := 0
	for _, p := range ps {
		n += p.n
	}
	return n
}

// ---------------------------------------------------------------- columns

func isWide(r rune) bool {
	return r >= 0x1100 && (r <= 0x115f || r == 0x2329 || r == 0x232a ||
		(r >= 0x2e80 && r <= 0xa4cf && r != 0x303f) ||
		(r >= 0xac00 && r <= 0xd7a3) ||
		(r >= 0xf900 && r <= 0xfaff) ||
		(r >= 0xfe30 && r <= 0xfe4f) ||
		(r >= 0xff00 && r <= 0xff60) ||
		(r >= 0xffe0 && r <= 0xffe6) ||
		(r >= 0x1f300 && r <= 0x1faff) ||
		(r >= 0x20000 && r <= 0x3fffd))
}

const tabWidth = 4

func runeCols(r rune, col int) int {
	switch {
	case r == '\t':
		return tabWidth - col%tabWidth
	case isWide(r):
		return 2
	}
	return 1
}

// colOf is the visual column of rune index idx within line.
func colOf(line []rune, idx int) int {
	c := 0
	for i := 0; i < idx && i < len(line); i++ {
		c += runeCols(line[i], c)
	}
	return c
}

// idxAtCol is the rune boundary nearest to visual column col (fractional).
func idxAtCol(line []rune, col float32) int {
	c := 0
	for i, r := range line {
		w := runeCols(r, c)
		if float32(c)+float32(w)/2 > col {
			return i
		}
		c += w
	}
	return len(line)
}

func leadingWS(line []rune) []rune {
	i := 0
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	return line[:i]
}
