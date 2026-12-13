package sense

import (
	"strings"
)

// ---------------------------------------------------------------- types as dictionary sections
//
// An assembly's type becomes a "section" of the same kind the embedded
// dictionaries have (members with their types), so completion, hover and
// type inference treat it like a type of the standard library.

// visibility of a type, a field or a method (the low three bits of its flags)
const (
	visAssembly = 3
	visFamily   = 4
	visFamOrAsm = 5
	visPublic   = 6
)

// memberVisible: public and protected members are listed.
func memberVisible(flags uint32) bool {
	switch flags & 7 {
	case visPublic, visFamily, visFamOrAsm:
		return true
	}
	return false
}

func okName(s string) bool {
	return s != "" && !strings.ContainsAny(s, "<>$") && s != "value__"
}

// accessors: which accessors of a property (assoc: its row, coded) can be
// used from outside: vis is true when one can, get and set say which.
func (n *netFile) accessors(assoc uint32) (vis, get, set bool) {
	if n.rows[tMethodSem] == 0 {
		return false, false, false
	}
	for r := n.lowerBound(tMethodSem, 2, assoc); r <= n.rows[tMethodSem]; r++ {
		row := n.row(n.f, tMethodSem, r, nil)
		if row[2] != assoc {
			break
		}
		if m := n.get(n.f, tMethodDef, row[1], 2); memberVisible(m) {
			vis = true
			get = get || row[0]&2 != 0
			set = set || row[0]&1 != 0
		}
	}
	return vis, get, set
}

// buildSection makes the dictionary section of the type at row r: its
// instance members, or (static) its static ones.
func (n *netFile) buildSection(r uint32, static bool) *section { return n.buildDepth(r, static, 0) }

func (n *netFile) buildDepth(r uint32, static bool, depth int) *section {
	d := n.typeDef(r)
	vars := n.genericNames(r)
	sec := &section{index: map[string]int{}}
	add := func(e entry) {
		if !okName(e.name) {
			return
		}
		if i, dup := sec.index[e.name]; dup {
			// of overloads, a generic one that returns its type parameter says more
			// about the call than one that returns Object (Instantiate(prefab))
			if old := &sec.entries[i]; e.pm != "" && old.pm == "" && old.kind == e.kind && strings.Contains(e.ret, "$M") {
				*old = e
			}
			return
		}
		sec.index[e.name] = len(sec.entries)
		sec.entries = append(sec.entries, e)
	}
	// fields
	fEnd := n.rows[tField] + 1
	mEnd := n.rows[tMethodDef] + 1
	if r < n.rows[tTypeDef] {
		next := n.row(n.f, tTypeDef, r+1, nil)
		fEnd, mEnd = next[4], next[5]
	}
	for f := d.fieldList; f < fEnd && f <= n.rows[tField]; f++ {
		row := n.row(n.f, tField, f, nil)
		fl := row[0]
		if !memberVisible(fl) || (fl&0x10 != 0) != static {
			continue
		}
		blob := n.blob(n.f, row[2])
		s := &sigReader{n: n, b: blob, vars: vars, ret: true}
		if s.next() != 0x06 {
			continue
		}
		s.skipMods()
		t := s.typ()
		if s.bad {
			t = ""
		}
		kind := KField
		if static {
			kind = KVar
			if fl&0x40 != 0 { // a constant, an enum's member
				kind = KConst
			}
		}
		add(entry{name: n.str(n.f, row[1]), ret: t, kind: kind, mod: accessMod(fl)})
	}
	// properties
	if n.rows[tPropertyMap] > 0 {
		pm := n.lowerBound(tPropertyMap, 0, r)
		if pm <= n.rows[tPropertyMap] && n.get(n.f, tPropertyMap, pm, 0) == r {
			pFrom := n.get(n.f, tPropertyMap, pm, 1)
			pTo := n.rows[tProperty] + 1
			if pm < n.rows[tPropertyMap] {
				pTo = n.get(n.f, tPropertyMap, pm+1, 1)
			}
			for p := pFrom; p < pTo && p <= n.rows[tProperty]; p++ {
				row := n.row(n.f, tProperty, p, nil)
				blob := n.blob(n.f, row[2])
				if len(blob) < 2 || blob[0]&0x08 == 0 {
					continue
				}
				if (blob[0]&0x20 == 0) != static || blob[1] != 0 { // not this kind, or an indexer
					continue
				}
				vis, getter, setter := n.accessors(p<<1 | 1)
				if !vis {
					continue
				}
				pmod := uint8(modProp)
				if getter {
					pmod |= modGet
				}
				if setter {
					pmod |= modSet
				}
				s := &sigReader{n: n, b: blob, i: 2, vars: vars, ret: true}
				s.skipMods()
				t := s.typ()
				if s.bad {
					t = ""
				}
				kind := KField
				if static {
					kind = KVar
				}
				add(entry{name: n.str(n.f, row[1]), ret: t, kind: kind, mod: pmod})
			}
		}
	}
	// methods
	for m := d.methods; m < mEnd && m <= n.rows[tMethodDef]; m++ {
		row := n.row(n.f, tMethodDef, m, nil)
		fl := row[2]
		if !memberVisible(fl) || fl&0x800 != 0 || (fl&0x10 != 0) != static {
			continue // hidden, a constructor, an accessor or an operator, or the other kind
		}
		pFrom, pTo := row[5], n.rows[tParam]+1
		if m < n.rows[tMethodDef] {
			pTo = n.get(n.f, tMethodDef, m+1, 5)
		}
		blob := n.blob(n.f, row[4])
		sig, ret, pm, ok := n.methodSig(m, blob, vars, pFrom, pTo)
		if !ok {
			continue
		}
		mod := accessMod(fl)
		switch {
		case fl&0x400 != 0:
			mod |= modAbstract
		case fl&0x40 != 0 && fl&0x100 != 0:
			mod |= modVirtual
		case fl&0x40 != 0:
			mod |= modOverride
		}
		kind := KMethod
		if static {
			kind = KFunc
		}
		add(entry{name: n.str(n.f, row[3]), sig: sig, ret: ret, kind: kind, pm: pm, mod: mod, tp: tparams(blob)})
	}
	n.inherit(d, sec, add, static, depth)
	return sec
}

// inherit links the section to what the type extends. The members of a base
// written with type arguments (Singleton<HudManager>) are copied in, with the
// arguments in place of its type parameters; any other base is linked.
func (n *netFile) inherit(d typeDef, sec *section, add func(entry), static bool, depth int) {
	if d.extends == 0 || depth >= noInherit {
		return
	}
	ns, name, args, generic := n.baseInst(d)
	if name == "" || ns == "System" && (name == "Object" || name == "ValueType" || name == "Enum" && static) {
		return
	}
	if generic && depth < 6 {
		for _, t := range extFindAll(qual(ns, name)) {
			bn := n
			if t.path != n.path {
				var err error
				if bn, err = openNet(t.path); err != nil {
					continue
				}
				defer bn.Close()
			}
			bs := bn.buildDepth(t.row, static, depth+1)
			for _, e := range bs.entries {
				e.ret = substArgs(e.ret, args)
				add(e)
			}
			sec.base = bs.base
			return
		}
	}
	switch {
	case !extHas(ns, name):
		if !static {
			sec.base = "cs type " + plainNet(ns, name)
		}
	case static:
		sec.base = "cs static " + qual(ns, name)
	default:
		sec.base = "cs type " + qual(ns, name)
	}
}

// baseInst: what the type extends: its namespace and name, and (when it is
// written with type arguments) the arguments as the dictionary writes them.
func (n *netFile) baseInst(d typeDef) (ns, name string, args []string, generic bool) {
	idx := d.extends >> 2
	switch d.extends & 3 {
	case 0:
		b := n.typeDef(idx)
		return b.ns, b.name, nil, false
	case 1:
		ns, name = n.typeRefName(idx)
		return ns, name, nil, false
	}
	blob := n.blob(n.f, n.get(n.f, tTypeSpec, idx, 0))
	s := &sigReader{n: n, b: blob, ret: true}
	if s.next() != 0x15 {
		return "", "", nil, false
	}
	s.next()
	v := s.uint()
	switch v & 3 {
	case 0:
		b := n.typeDef(uint32(v >> 2))
		ns, name = b.ns, b.name
	case 1:
		ns, name = n.typeRefName(uint32(v >> 2))
	default:
		return "", "", nil, false
	}
	for i, k := 0, s.uint(); i < k && i < 16 && !s.bad; i++ {
		args = append(args, s.typ())
	}
	return ns, name, args, !s.bad
}

// substArgs writes args in place of $0, $1 ... in a type.
func substArgs(t string, args []string) string {
	if !strings.Contains(t, "$") {
		return t
	}
	var b strings.Builder
	for i := 0; i < len(t); i++ {
		if t[i] == '$' && i+1 < len(t) && t[i+1] >= '0' && t[i+1] <= '9' {
			if k := int(t[i+1] - '0'); k < len(args) {
				b.WriteString(args[k])
				i++
				continue
			}
		}
		b.WriteByte(t[i])
	}
	return b.String()
}

func qual(ns, name string) string {
	if ns == "" {
		return name
	}
	return ns + "." + name
}

func accessMod(flags uint32) uint8 {
	if flags&7 != visPublic {
		return modProtected
	}
	return 0
}

// tparams: how many type parameters the method signature in blob has.
func tparams(blob []byte) uint8 {
	if len(blob) < 2 || blob[0]&0x10 == 0 {
		return 0
	}
	n, _ := uncompress(blob[1:])
	return uint8(min(n, 9))
}
