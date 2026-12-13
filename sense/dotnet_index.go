package sense

import (
	"encoding/binary"
	"hash/fnv"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// ---------------------------------------------------------------- the index of an assembly
//
// A small file per DLL in the user's cache folder lists its public types by
// the hash of their names, so a type is found by reading a few bytes of the
// index and one row of the DLL, and nothing stays in memory.

// extMaxCache: the index files are kept while they stay under this much.
const extMaxCache = 64 << 20

const (
	ixMagic = "RDXI3\n\x00\x00"
	ixHead  = 32
	ixRec   = 16
)

type extIndex struct {
	f    *os.File
	n, m int64 // records by name, by namespace
}

func hash64(s string) uint64 {
	h := fnv.New64a()
	h.Write([]byte(s))
	return h.Sum64()
}

func indexPath(a *asmInfo) string {
	d, err := os.UserCacheDir()
	if err != nil {
		d = os.TempDir()
	}
	d = filepath.Join(d, "radgin", "dotnet")
	os.MkdirAll(d, 0o755)
	return filepath.Join(d, strconvHex(hash64(a.path))+"-"+strconvHex(uint64(a.size))+"-"+strconvHex(uint64(a.mtime/1e9))+".idx")
}

func strconvHex(v uint64) string {
	const dig = "0123456789abcdef"
	var b [16]byte
	i := len(b)
	for {
		i--
		b[i] = dig[v&15]
		if v >>= 4; v == 0 {
			break
		}
	}
	return string(b[i:])
}

// buildIndex writes the index file of the assembly at path unless a current
// one is there.
func buildIndex(path string) {
	defer func() { recover() }() // a damaged file must not stop the editor
	a, err := infoOf(path)
	if err != nil {
		return
	}
	ip := indexPath(a)
	if st, err := os.Stat(ip); err == nil && st.Size() >= ixHead {
		os.Chtimes(ip, time.Now(), time.Now())
		return
	}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	type rec struct {
		h uint64
		r uint32
	}
	var byName, byNS []rec
	rows := int(a.rows[tTypeDef])
	if rows == 0 {
		return
	}
	buf := make([]byte, rows*a.rowSize[tTypeDef])
	f.ReadAt(buf, a.tabOff[tTypeDef])
	cols := func(r int) (flags, name, ns uint32) {
		o := r * a.rowSize[tTypeDef]
		rd := func(c int) uint32 {
			p := o + a.colOff[tTypeDef][c]
			if a.colSize[tTypeDef][c] == 2 {
				return uint32(binary.LittleEndian.Uint16(buf[p:]))
			}
			return binary.LittleEndian.Uint32(buf[p:])
		}
		return rd(0), rd(1), rd(2)
	}
	nsCache := map[uint32]uint64{}
	nsNames := map[string]bool{}
	for r := 1; r < rows; r++ { // row 1 is <Module>
		flags, nameOff, nsOff := cols(r)
		vis := flags & tfVisMask
		if vis != tfPublic && vis != tfNestedPub {
			continue
		}
		name := trimArity(a.str(f, nameOff))
		if !okName(name) {
			continue
		}
		byName = append(byName, rec{hash64(name), uint32(r + 1)})
		if vis == tfPublic {
			h, ok := nsCache[nsOff]
			if !ok {
				ns := a.str(f, nsOff)
				h = hash64(ns)
				nsCache[nsOff] = h
				if ns != "" {
					nsNames[ns] = true
				}
			}
			byNS = append(byNS, rec{h, uint32(r + 1)})
		}
	}
	less := func(s []rec) func(i, j int) bool {
		return func(i, j int) bool {
			if s[i].h != s[j].h {
				return s[i].h < s[j].h
			}
			return s[i].r < s[j].r
		}
	}
	sort.Slice(byName, less(byName))
	sort.Slice(byNS, less(byNS))
	out := make([]byte, ixHead+(len(byName)+len(byNS))*ixRec)
	copy(out, ixMagic)
	binary.LittleEndian.PutUint64(out[8:], uint64(a.size))
	binary.LittleEndian.PutUint64(out[16:], uint64(a.mtime))
	binary.LittleEndian.PutUint32(out[24:], uint32(len(byName)))
	binary.LittleEndian.PutUint32(out[28:], uint32(len(byNS)))
	p := ixHead
	for _, s := range [][]rec{byName, byNS} {
		for _, r := range s {
			binary.LittleEndian.PutUint64(out[p:], r.h)
			binary.LittleEndian.PutUint32(out[p+8:], r.r)
			p += ixRec
		}
	}
	var names []byte
	var cnt [4]byte
	binary.LittleEndian.PutUint32(cnt[:], uint32(len(nsNames)))
	names = append(names, cnt[:]...)
	for ns := range nsNames {
		if len(ns) > 0xFFFF {
			continue
		}
		names = append(names, byte(len(ns)), byte(len(ns)>>8))
		names = append(names, ns...)
	}
	out = append(out, names...)
	tmp := ip + ".tmp"
	if os.WriteFile(tmp, out, 0o644) == nil {
		os.Rename(tmp, ip)
	}
}

// indexOf opens the index of the assembly at path; nil while it is not built.
func indexOf(path string) *extIndex {
	ext.mu.Lock()
	defer ext.mu.Unlock()
	if ix, ok := ext.idx[path]; ok {
		return ix
	}
	a := ext.infos[path]
	if a == nil {
		var err error
		ext.mu.Unlock()
		a, err = infoOf(path)
		ext.mu.Lock()
		if err != nil {
			return nil
		}
	}
	f, err := os.Open(indexPath(a))
	if err != nil {
		return nil
	}
	var h [ixHead]byte
	if _, err := f.ReadAt(h[:], 0); err != nil || string(h[:8]) != ixMagic ||
		int64(binary.LittleEndian.Uint64(h[8:])) != a.size || int64(binary.LittleEndian.Uint64(h[16:])) != a.mtime {
		f.Close()
		return nil
	}
	ix := &extIndex{f: f, n: int64(binary.LittleEndian.Uint32(h[24:])), m: int64(binary.LittleEndian.Uint32(h[28:]))}
	if ext.idx == nil {
		ext.idx = map[string]*extIndex{}
	}
	ext.idx[path] = ix
	return ix
}

// find: the rows of the types (by name when byNS is false, by namespace
// otherwise) whose hash is h.
func (ix *extIndex) find(byNS bool, h uint64) []uint32 {
	base, n := int64(ixHead), ix.n
	if byNS {
		base, n = ixHead+ix.n*ixRec, ix.m
	}
	rd := func(i int64) (uint64, uint32) {
		var b [12]byte
		ix.f.ReadAt(b[:], base+i*ixRec)
		return binary.LittleEndian.Uint64(b[:]), binary.LittleEndian.Uint32(b[8:])
	}
	lo, hi := int64(0), n
	for lo < hi {
		mid := (lo + hi) / 2
		if v, _ := rd(mid); v < h {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	var out []uint32
	for i := lo; i < n; i++ {
		v, r := rd(i)
		if v != h {
			break
		}
		out = append(out, r)
	}
	return out
}

// trimIndexCache keeps the index folder under extMaxCache, oldest out first.
func trimIndexCache() {
	d, err := os.UserCacheDir()
	if err != nil {
		return
	}
	d = filepath.Join(d, "radgin", "dotnet")
	ents, err := os.ReadDir(d)
	if err != nil {
		return
	}
	type fe struct {
		p string
		t int64
		s int64
	}
	var all []fe
	var total int64
	for _, e := range ents {
		if info, err := e.Info(); err == nil && !e.IsDir() {
			all = append(all, fe{filepath.Join(d, e.Name()), info.ModTime().UnixNano(), info.Size()})
			total += info.Size()
		}
	}
	if total <= extMaxCache {
		return
	}
	sort.Slice(all, func(i, j int) bool { return all[i].t < all[j].t })
	for _, f := range all {
		if total <= extMaxCache*3/4 {
			break
		}
		os.Remove(f.p)
		total -= f.s
	}
}
