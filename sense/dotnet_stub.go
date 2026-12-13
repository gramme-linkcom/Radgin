package sense

import (
	"os"
	"path/filepath"
	"radgin/i18n"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// ---------------------------------------------------------------- a type written out for reading
//
// "Go to definition" on a type of a DLL opens a file that shows the type as
// C# declarations (the way an IDE shows a type "from metadata"): its base,
// its constructors, its members with their types and parameters. The DLL has
// no source, so the file is made from what the metadata says and written to
// the cache folder each time it is asked for.

// noInherit as a depth stops a section from copying what a generic base
// provides (the stub shows only what the type declares).
const noInherit = 99

func stubDir() string {
	d, err := os.UserCacheDir()
	if err != nil {
		d = os.TempDir()
	}
	return filepath.Join(d, "radgin", "dotnet", "stubs")
}

// IsStubPath: the file at path is one of these written-out types.
func IsStubPath(path string) bool {
	d := stubDir()
	rel, err := filepath.Rel(d, path)
	return err == nil && !strings.HasPrefix(rel, "..") && rel != "."
}

// displayType writes a type of a section entry as people write it:
// array<int> as int[], and the markers $0 / $M0 as the type parameters' names.
func displayType(t string, vars []string) string {
	t = substArgs(t, vars)
	for k := 0; k < 4; k++ {
		name := "T"
		if k > 0 {
			name = "T" + string(rune('0'+k))
		}
		t = strings.ReplaceAll(t, "$M"+string(rune('0'+k)), name)
	}
	for {
		i := strings.Index(t, "array<")
		if i < 0 {
			break
		}
		d, j := 0, i+5
		for ; j < len(t); j++ {
			if t[j] == '<' {
				d++
			} else if t[j] == '>' {
				if d--; d == 0 {
					break
				}
			}
		}
		if j >= len(t) {
			break
		}
		t = t[:i] + t[i+6:j] + "[]" + t[j+1:]
	}
	return strings.ReplaceAll(t, ",", ", ")
}

// stub writes the type at row r as C# declarations, and where each member
// begins (0-based lines; "" is the type itself).
func (n *netFile) stub(r uint32) (string, map[string]int) {
	d := n.typeDef(r)
	vars := n.genericNames(r)
	lines := map[string]int{}
	var b strings.Builder
	line := 0
	put := func(indent int, s string) {
		b.WriteString(strings.Repeat("    ", indent))
		b.WriteString(s)
		b.WriteByte('\n')
		line++
	}
	asm := filepath.Base(n.path)
	put(0, i18n.T("// Radgin: DLL のメタデータから作った、読むためのファイルです（編集しても DLL は変わりません）。"))
	put(0, i18n.Tf("// 元: %s", asm))
	put(0, "")
	ind := 0
	if d.ns != "" {
		put(0, "namespace "+d.ns)
		put(0, "{")
		ind = 1
	}
	// kind, modifiers, name, bases
	bns, bname, _, _ := n.baseInst(d)
	kind := "class"
	switch {
	case d.flags&tfInterface != 0:
		kind = "interface"
	case bns == "System" && bname == "Enum":
		kind = "enum"
	case bns == "System" && bname == "ValueType":
		kind = "struct"
	}
	mods := "public "
	switch kind {
	case "class":
		switch {
		case d.flags&0x80 != 0 && d.flags&0x100 != 0:
			mods += "static "
		case d.flags&0x80 != 0:
			mods += "abstract "
		case d.flags&0x100 != 0:
			mods += "sealed "
		}
	}
	head := mods + kind + " " + d.name
	if len(vars) > 0 {
		head += "<" + strings.Join(vars, ", ") + ">"
	}
	var bases []string
	if kind == "class" && bname != "" && !(bns == "System" && bname == "Object") {
		bases = append(bases, n.baseText(d, vars))
	}
	if n.rows[tInterfaceImpl] > 0 {
		for i := n.lowerBound(tInterfaceImpl, 0, r); i <= n.rows[tInterfaceImpl] && n.get(n.f, tInterfaceImpl, i, 0) == r; i++ {
			s := &sigReader{n: n, vars: vars}
			if t := s.token(int(n.get(n.f, tInterfaceImpl, i, 1))); t != "" {
				bases = append(bases, t)
			}
			if len(bases) > 12 {
				break
			}
		}
	}
	if len(bases) > 0 {
		head += " : " + strings.Join(bases, ", ")
	}
	clr := qual(d.ns, d.name)
	if len(vars) > 0 {
		clr += "`" + string(rune('0'+min(len(vars), 9)))
	}
	docs := typeDocs(strings.TrimSuffix(n.path, filepath.Ext(n.path))+".xml", clr) // the DLL's XML documentation
	doc := func(indent int, key string) {
		if t := docs[key]; t != "" {
			put(indent, "/// "+t)
		}
	}
	doc(ind, "")
	lines[""] = line
	put(ind, head)
	put(ind, "{")
	in := n.buildDepth(r, false, noInherit)
	st := n.buildDepth(r, true, noInherit)
	mem := ind + 1
	// the members, with their entries in the order they were read
	if kind == "enum" {
		for _, e := range st.entries {
			doc(mem, e.name)
			lines[e.name] = line
			put(mem, e.name+",")
		}
	} else {
		ctors := n.constructors(r, vars)
		for _, c := range ctors {
			doc(mem, ".ctor")
			lines[d.name] = line
			put(mem, "public "+d.name+c+";")
		}
		if len(ctors) > 0 {
			put(0, "")
		}
		write := func(sec *section, static bool) {
			for _, e := range sec.entries {
				doc(mem, e.name)
				lines[e.name] = line
				put(mem, memberText(e, static, vars))
			}
		}
		write(st, true)
		if len(st.entries) > 0 && len(in.entries) > 0 {
			put(0, "")
		}
		write(in, false)
	}
	put(ind, "}")
	if d.ns != "" {
		put(0, "}")
	}
	return b.String(), lines
}

// memberText: a member as a declaration.
func memberText(e entry, static bool, vars []string) string {
	s := "public "
	if e.mod&modProtected != 0 {
		s = "protected "
	}
	if static && e.kind != KConst {
		s += "static "
	}
	switch {
	case e.mod&modAbstract != 0:
		s += "abstract "
	case e.mod&modVirtual != 0:
		s += "virtual "
	case e.mod&modOverride != 0:
		s += "override "
	}
	t := displayType(e.ret, vars)
	switch e.kind {
	case KConst:
		return s + "const " + t + " " + e.name + ";"
	case KField, KVar:
		if e.mod&modProp != 0 {
			acc := "get; set;"
			switch {
			case e.mod&modSet == 0:
				acc = "get;"
			case e.mod&modGet == 0:
				acc = "set;"
			}
			return s + t + " " + e.name + " { " + acc + " }"
		}
		return s + t + " " + e.name + ";"
	}
	if t == "" {
		t = "void"
	}
	name := e.name
	if e.tp > 0 { // Get<T>(), Map<T, T1>()
		ps := make([]string, e.tp)
		for i := range ps {
			ps[i] = "T"
			if i > 0 {
				ps[i] = "T" + string(rune('0'+i))
			}
		}
		name += "<" + strings.Join(ps, ", ") + ">"
	}
	return s + t + " " + name + e.sig + ";"
}

// constructors: the "(params)" of the constructors a type offers.
func (n *netFile) constructors(r uint32, vars []string) []string {
	d := n.typeDef(r)
	mEnd := n.rows[tMethodDef] + 1
	if r < n.rows[tTypeDef] {
		mEnd = n.get(n.f, tTypeDef, r+1, 5)
	}
	var out []string
	for m := d.methods; m < mEnd && m <= n.rows[tMethodDef] && len(out) < 12; m++ {
		row := n.row(n.f, tMethodDef, m, nil)
		if n.str(n.f, row[3]) != ".ctor" || !memberVisible(row[2]) {
			continue
		}
		pTo := n.rows[tParam] + 1
		if m < n.rows[tMethodDef] {
			pTo = n.get(n.f, tMethodDef, m+1, 5)
		}
		if sig, _, _, ok := n.methodSig(m, n.blob(n.f, row[4]), vars, row[5], pTo); ok {
			out = append(out, sig)
		}
	}
	return out
}

// baseText: what the type extends, as written.
func (n *netFile) baseText(d typeDef, vars []string) string {
	idx := d.extends >> 2
	switch d.extends & 3 {
	case 0:
		b := n.typeDef(idx)
		return plainNet(b.ns, b.name)
	case 1:
		ns, name := n.typeRefName(idx)
		return plainNet(ns, name)
	}
	s := &sigReader{n: n, b: n.blob(n.f, n.get(n.f, tTypeSpec, idx, 0)), vars: vars}
	return s.typ()
}

// ExtStub writes the type typeName of the project's assemblies out as a C#
// file and returns the file, and the line where member begins ("" for the
// type itself; a member the type does not declare gives its first line).
func ExtStub(typeName, member string) (path string, line int, ok bool) {
	defer func() {
		if recover() != nil {
			path, line, ok = "", 0, false
		}
	}()
	e, t, ok := stubFor(typeName)
	if !ok {
		return "", 0, false
	}
	dir := stubDir()
	name := qual(t.ns, t.name)
	for _, c := range `<>:"/\|?*` {
		name = strings.ReplaceAll(name, string(c), "_")
	}
	path = filepath.Join(dir, name+".cs")
	stubMu.Lock()
	written := e.path == path
	stubMu.Unlock()
	if written {
		if _, err := os.Stat(path); err != nil { // the folder was cleaned
			written = false
		}
	}
	if !written {
		if os.MkdirAll(dir, 0o755) != nil || os.WriteFile(path, []byte(e.text), 0o644) != nil {
			return "", 0, false
		}
		stubMu.Lock()
		e.path = path
		stubMu.Unlock()
		trimStubs(dir)
	}
	return path, e.lines[member], true
}

// ---------------------------------------------------------------- the last types written out
//
// Hovering and F12 on the same type again and again would build its text again
// each time (16 ms for a big one), so the last few are kept, until the DLL or
// its XML file changes.

type stubEntry struct {
	key   string
	text  string
	rows  []string       // text, by line
	lines map[string]int // where each member begins
	arity int            // the type's generic parameters
	path  string         // where the text was written ("" = not yet)
}

const maxStubs = 6

var (
	stubMu  sync.Mutex
	stubLRU []*stubEntry // the oldest first
)

func resetStubs() {
	stubMu.Lock()
	stubLRU = nil
	stubMu.Unlock()
}

// stubFor writes the type typeName of the project's assemblies out (or takes
// what it wrote last time).
func stubFor(typeName string) (*stubEntry, netType, bool) {
	if !extActive() {
		return nil, netType{}, false
	}
	ts := extFindAll(typeName)
	if len(ts) == 0 {
		return nil, netType{}, false
	}
	t := ts[0]
	key := t.path + "|" + strconv.FormatUint(uint64(t.row), 10)
	for _, p := range []string{t.path, strings.TrimSuffix(t.path, filepath.Ext(t.path)) + ".xml"} {
		if st, err := os.Stat(p); err == nil {
			key += "|" + strconv.FormatInt(st.ModTime().UnixNano(), 36) + strconv.FormatInt(st.Size(), 36)
		}
	}
	stubMu.Lock()
	for i, e := range stubLRU {
		if e.key == key {
			stubLRU = append(append(stubLRU[:i:i], stubLRU[i+1:]...), e) // most recent last
			stubMu.Unlock()
			return e, t, true
		}
	}
	stubMu.Unlock()
	n, err := openNet(t.path)
	if err != nil {
		return nil, netType{}, false
	}
	defer n.Close()
	text, lines := n.stub(t.row)
	e := &stubEntry{key: key, text: text, rows: strings.Split(text, "\n"), lines: lines, arity: len(n.genericNames(t.row))}
	stubMu.Lock()
	if len(stubLRU) >= maxStubs {
		stubLRU = stubLRU[1:]
	}
	stubLRU = append(stubLRU, e)
	stubMu.Unlock()
	return e, t, true
}

// trimStubs keeps the folder of written-out types small.
func trimStubs(dir string) {
	es, err := os.ReadDir(dir)
	if err != nil || len(es) <= 60 {
		return
	}
	type fe struct {
		p string
		t int64
	}
	var all []fe
	for _, e := range es {
		if i, err := e.Info(); err == nil && !e.IsDir() {
			all = append(all, fe{filepath.Join(dir, e.Name()), i.ModTime().UnixNano()})
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].t < all[j].t })
	for _, f := range all[:len(all)-40] {
		os.Remove(f.p)
	}
}
