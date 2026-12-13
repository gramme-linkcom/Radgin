package sense

import (
	"encoding/binary"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

// ---------------------------------------------------------------- the assemblies a project uses
//
// The types of the DLLs a C# project refers to are offered like the standard
// library's: completion, hover, the members after a '.'. What is kept in
// memory is small. For each DLL an index file (in the cache folder) lists its
// public types by name and by namespace, sorted, so that a name is found by
// reading a few records of the file. A type's members are read from the DLL
// the first time the type is asked for, and the section made from them is
// kept until the memory is trimmed.

type extState struct {
	mu     sync.Mutex
	refs   []string // the DLLs of the project in use
	key    string   // refs joined, to tell a change
	gen    atomic.Int64
	infos  map[string]*asmInfo
	idx    map[string]*extIndex
	secs   map[string]*section
	finds  map[string][]netType // extFindAll's answers
	items  map[string][]Item    // the types of a namespace, as completion items
	nsList []string             // the namespaces of the assemblies
	busy   map[string]bool      // indexes being built
	ready  atomic.Bool          // refs is not empty
}

var ext extState

// extActive: a project with DLLs is in use.
func extActive() bool { return ext.ready.Load() }

// SetRefs sets the DLLs whose types the C# analysis adds to its dictionary
// (none for no project). The indexes of those still missing are built in the
// background.
func SetRefs(paths []string) { setRefs(paths, strings.Join(paths, "|")) }

func setRefs(paths []string, key string) {
	ext.mu.Lock()
	if key == ext.key {
		ext.mu.Unlock()
		return
	}
	dropLocked()
	ext.refs, ext.key = paths, key
	ext.ready.Store(len(paths) > 0)
	ext.gen.Add(1)
	var todo []string
	for _, p := range paths {
		if !ext.busy[p] {
			todo = append(todo, p)
		}
	}
	if ext.busy == nil {
		ext.busy = map[string]bool{}
	}
	for _, p := range todo {
		ext.busy[p] = true
	}
	ext.mu.Unlock()
	if len(todo) > 0 {
		go func() {
			for _, p := range todo {
				buildIndex(p)
				ext.mu.Lock()
				delete(ext.busy, p)
				// what was asked and not found while this was missing may be there now
				ext.secs = nil
				ext.finds = nil
				ext.items = nil
				ext.nsList = nil
				ext.mu.Unlock()
			}
			trimIndexCache()
		}()
	}
}

// ReleaseRefs lets go of what was read from the assemblies (open index files,
// sections, lists of names); the next use reads them again.
func ReleaseRefs() {
	resetDocs()
	resetStubs()
	resetNative()
	ext.mu.Lock()
	dropLocked()
	ext.mu.Unlock()
}

func dropLocked() {
	for _, ix := range ext.idx {
		ix.f.Close()
	}
	ext.idx, ext.secs, ext.finds, ext.items, ext.infos, ext.nsList = nil, nil, nil, nil, nil, nil
}

// infoOf: where things lie in the assembly at path (read once).
func infoOf(path string) (*asmInfo, error) {
	ext.mu.Lock()
	a := ext.infos[path]
	ext.mu.Unlock()
	if a != nil {
		return a, nil
	}
	a, err := openAsmInfo(path)
	if err != nil {
		return nil, err
	}
	ext.mu.Lock()
	if ext.infos == nil || len(ext.infos) > 200 {
		ext.infos = map[string]*asmInfo{}
	}
	ext.infos[path] = a
	ext.mu.Unlock()
	return a, nil
}

// ---------------------------------------------------------------- the index files
//
//	"RDXI3\n\x00\x00"  size int64  mtime int64  n uint32  m uint32
//	n records of the types by name:      hash uint64, row uint32, pad uint32
//	m records of the types by namespace: hash uint64, row uint32, pad uint32
//	the namespaces' names: count uint32, then each: length uint16, bytes
//
// the records are sorted by (hash, row). A name's hash leaves off the "`1" of a generic.

// ---------------------------------------------------------------- finding a type

// netType: a type found in one of the assemblies.
type netType struct {
	path string
	row  uint32
	ns   string
	name string
	flag uint32
}

// extFindAll: the types named name (a simple name, or "Namespace.Name") in the
// assemblies of the project, the ones with no namespace first.
func extFindAll(name string) []netType {
	key := name
	if u := curUse.Load(); u != nil {
		key += "\x00" + u.key // the same name ranks differently under other usings
	}
	ext.mu.Lock()
	if v, ok := ext.finds[key]; ok {
		ext.mu.Unlock()
		return v
	}
	gen := ext.gen.Load()
	ext.mu.Unlock()
	out := extFindRaw(name)
	ext.mu.Lock()
	if ext.gen.Load() == gen && !ext.busyAny() { // not while an index is still missing
		if ext.finds == nil || len(ext.finds) >= 400 {
			ext.finds = map[string][]netType{}
		}
		ext.finds[key] = out
	}
	ext.mu.Unlock()
	return out
}

// extFindRaw is extFindAll without the memory of what it answered.
func extFindRaw(name string) (out []netType) {
	defer func() {
		if recover() != nil {
			out = nil
		}
	}()
	ns, simple := "", name
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		ns, simple = name[:i], name[i+1:]
	}
	ext.mu.Lock()
	refs := ext.refs
	ext.mu.Unlock()
	for _, p := range refs {
		ix := indexOf(p)
		if ix == nil {
			continue
		}
		rows := ix.find(false, hash64(simple))
		if len(rows) == 0 {
			continue
		}
		n, err := openNet(p)
		if err != nil {
			continue
		}
		for _, r := range rows {
			d := n.typeDef(r)
			if d.name != simple || name != simple && d.ns != ns {
				continue
			}
			out = append(out, netType{p, r, d.ns, d.name, d.flags})
		}
		n.Close()
	}
	use := curUse.Load()
	// the global namespace first, then a namespace the file uses; of the rest, the
	// one that shares most of its name with a namespace the file uses (UnityEngine.UI
	// beside UnityEngine.Events), and one that is no internal one, no nested type
	rank := func(t netType) int { return rankType(t, use) }
	sort.SliceStable(out, func(i, j int) bool { return rank(out[i]) < rank(out[j]) })
	return out
}

// rankType orders same-named types: the global namespace first, then a
// namespace the file uses; of the rest, the one that shares most of its name
// with a namespace the file uses (UnityEngine.UI beside UnityEngine.Events),
// and one that is no internal one, no nested type.
func rankType(t netType, use *useSet) int {
	switch {
	case t.ns == "":
		return 0
	case use != nil && use.set[t.ns]:
		return 1
	}
	r := 40
	if use != nil {
		best := 0
		for u := range use.set {
			best = max(best, commonSegments(t.ns, u))
		}
		r -= best * 4
	}
	if strings.Contains(t.ns, "Internal") || strings.Contains(t.ns, ".Impl") {
		r += 20
	}
	if t.flag&7 != 1 { // a nested type
		r++
	}
	return r
}

// extHas: the project's assemblies have the type ns.name.
func extHas(ns, name string) bool {
	if !extActive() {
		return false
	}
	return len(extFindAll(qual(ns, name))) > 0
}

// extSec is the dictionary section of "cs type Name" or "cs static Name" made
// from the assemblies; nil when no assembly has such a type.
func extSec(name string) *section {
	if !extActive() {
		return nil
	}
	static := false
	var tn string
	switch {
	case strings.HasPrefix(name, "cs type "):
		tn = name[8:]
	case strings.HasPrefix(name, "cs static "):
		tn, static = name[10:], true
	default:
		return nil
	}
	key := name + "\x00"
	if u := curUse.Load(); u != nil {
		key += u.key // the same name may be another type under other usings
	}
	ext.mu.Lock()
	if s, ok := ext.secs[key]; ok {
		ext.mu.Unlock()
		return s
	}
	gen := ext.gen.Load()
	ext.mu.Unlock()
	var s *section
	if ts := extFindAll(tn); len(ts) > 0 {
		// types the usings cannot tell apart: the file may mean any of them, so
		// its members are those of all (a name is shown once)
		use := curUse.Load()
		tied := []netType{ts[0]}
		for _, t := range ts[1:] {
			if len(tied) < 4 && rankType(t, use) == rankType(ts[0], use) && qual(t.ns, t.name) != qual(ts[0].ns, ts[0].name) {
				tied = append(tied, t)
			}
		}
		for k, t := range tied {
			n, err := openNet(t.path)
			if err != nil {
				continue
			}
			part := safeSection(n, t.row, static)
			n.Close()
			if k == 0 || s == nil {
				s = part
				continue
			}
			for _, e := range part.entries {
				if _, dup := s.index[e.name]; !dup {
					s.index[e.name] = len(s.entries)
					s.entries = append(s.entries, e)
				}
			}
		}
		if s != nil && static && len(s.entries) == 0 && s.base == "" {
			s = nil
		}
	}
	ext.mu.Lock()
	if ext.gen.Load() == gen && !ext.busyAny() {
		if ext.secs == nil || len(ext.secs) >= 300 { // a project's types seen so far, until idle
			ext.secs = map[string]*section{}
		}
		ext.secs[key] = s
	}
	ext.mu.Unlock()
	return s
}

// busyAny: an index is still being built, so a miss may not be a miss.
func (e *extState) busyAny() bool { return len(e.busy) > 0 }

// safeSection builds a section; a damaged assembly gives an empty one.
func safeSection(n *netFile, row uint32, static bool) (s *section) {
	defer func() {
		if recover() != nil {
			s = &section{index: map[string]int{}}
		}
	}()
	return n.buildSection(row, static)
}

// extNamespaces: the names of the namespaces the assemblies declare.
func extNamespaces() []string {
	ext.mu.Lock()
	if ext.nsList != nil {
		l := ext.nsList
		ext.mu.Unlock()
		return l
	}
	refs := ext.refs
	ext.mu.Unlock()
	set := map[string]bool{}
	for _, p := range refs {
		ix := indexOf(p)
		if ix == nil {
			continue
		}
		off := int64(ixHead) + (ix.n+ix.m)*ixRec
		st, err := ix.f.Stat()
		if err != nil || st.Size() <= off+4 {
			continue
		}
		buf := make([]byte, st.Size()-off)
		if _, err := ix.f.ReadAt(buf, off); err != nil && len(buf) == 0 {
			continue
		}
		cnt := int(binary.LittleEndian.Uint32(buf))
		q := 4
		for i := 0; i < cnt && q+2 <= len(buf); i++ {
			l := int(buf[q]) | int(buf[q+1])<<8
			q += 2
			if q+l > len(buf) {
				break
			}
			set[string(buf[q:q+l])] = true
			q += l
		}
	}
	out := make([]string, 0, len(set))
	for ns := range set {
		out = append(out, ns)
	}
	sort.Strings(out)
	ext.mu.Lock()
	if !ext.busyAny() {
		ext.nsList = out
	}
	ext.mu.Unlock()
	return out
}

// The namespaces the file being analysed brings in with "using": a name that
// two assemblies both declare is the one of those namespaces.
type useSet struct {
	key string
	set map[string]bool
}

var curUse atomic.Pointer[useSet]

func setUsings(u []string) {
	key := strings.Join(u, "|")
	if cur := curUse.Load(); cur != nil && cur.key == key {
		return
	}
	m := make(map[string]bool, len(u))
	for _, n := range u {
		m[n] = true
	}
	curUse.Store(&useSet{key, m})
}

// commonSegments: how many leading parts of two dotted names are the same.
func commonSegments(a, b string) int {
	n := 0
	for {
		i, j := strings.IndexByte(a, '.'), strings.IndexByte(b, '.')
		sa, sb := a, b
		if i >= 0 {
			sa = a[:i]
		}
		if j >= 0 {
			sb = b[:j]
		}
		if sa == "" || sa != sb {
			return n
		}
		n++
		if i < 0 || j < 0 {
			return n
		}
		a, b = a[i+1:], b[j+1:]
	}
}
