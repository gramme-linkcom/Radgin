package sense

import (
	"os"
	"strconv"
	"strings"
)

// ---------------------------------------------------------------- types and members of an assembly

// netFile is an assembly opened for reading rows and strings. It is opened
// for the moment a section is built and closed after.
type netFile struct {
	*asmInfo
	f *os.File
}

func openNet(path string) (*netFile, error) {
	a, err := infoOf(path)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	return &netFile{a, f}, nil
}

func (n *netFile) Close() { n.f.Close() }

func trimArity(s string) string {
	if i := strings.IndexByte(s, '`'); i >= 0 {
		return s[:i]
	}
	return s
}

// the type flags that matter here
const (
	tfVisMask   = 7
	tfPublic    = 1 // a type of the top level that is public
	tfNestedPub = 2
	tfInterface = 0x20
)

// typeDef reads a row of TypeDef: its flags, name, namespace, what it
// extends, and where its fields and methods begin.
type typeDef struct {
	flags              uint32
	ns, name           string
	extends            uint32
	fieldList, methods uint32
}

func (n *netFile) typeDef(r uint32) typeDef {
	row := n.row(n.f, tTypeDef, r, nil)
	return typeDef{row[0], n.str(n.f, row[2]), trimArity(n.str(n.f, row[1])), row[3], row[4], row[5]}
}

func (n *netFile) typeRefName(r uint32) (ns, name string) {
	row := n.row(n.f, tTypeRef, r, nil)
	return n.str(n.f, row[2]), trimArity(n.str(n.f, row[1]))
}

// lowerBound: the first row of table t whose column c is not less than key
// (the table is sorted by that column); rows+1 when there is none.
func (n *netFile) lowerBound(t, c int, key uint32) uint32 {
	lo, hi := uint32(1), n.rows[t]+1
	for lo < hi {
		mid := (lo + hi) / 2
		if n.get(n.f, t, mid, c) < key {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo
}

// genericNames: the names of the type parameters of the type at row r.
func (n *netFile) genericNames(r uint32) []string {
	if n.rows[tGenericParam] == 0 {
		return nil
	}
	owner := r << 1 // TypeOrMethodDef: tag 0 is TypeDef
	var out []string
	for g := n.lowerBound(tGenericParam, 2, owner); g <= n.rows[tGenericParam] && n.get(n.f, tGenericParam, g, 2) == owner; g++ {
		out = append(out, n.str(n.f, n.get(n.f, tGenericParam, g, 3)))
	}
	return out
}

// ---------------------------------------------------------------- signatures (II.23.2)

var netPrim = map[string]string{
	"System.String": "String", "System.Object": "Object", "System.Int32": "int", "System.Int64": "long",
	"System.Int16": "short", "System.Byte": "byte", "System.UInt32": "uint", "System.UInt64": "ulong",
	"System.UInt16": "ushort", "System.SByte": "sbyte", "System.Single": "float", "System.Double": "double",
	"System.Decimal": "decimal", "System.Char": "char", "System.Boolean": "bool", "System.Void": "void",
}

// sigReader reads the types written in a signature's bytes.
type sigReader struct {
	n     *netFile
	b     []byte
	i     int
	vars  []string // the type's own type parameters
	ret   bool     // write them as $0, $1 ... (what a dictionary entry returns)
	bad   bool
	depth int
}

func (s *sigReader) next() byte {
	if s.i >= len(s.b) {
		s.bad = true
		return 0
	}
	c := s.b[s.i]
	s.i++
	return c
}

func (s *sigReader) uint() int {
	v, k := uncompress(s.b[min(s.i, len(s.b)):])
	if k == 0 {
		s.bad = true
		return 0
	}
	s.i += k
	return v
}

// token names the type that a TypeDefOrRef coded number points to.
func (s *sigReader) token(v int) string {
	idx := uint32(v >> 2)
	switch v & 3 {
	case 0:
		d := s.n.typeDef(idx)
		return plainNet(d.ns, d.name)
	case 1:
		ns, name := s.n.typeRefName(idx)
		return plainNet(ns, name)
	}
	blob := s.n.blob(s.n.f, s.n.get(s.n.f, tTypeSpec, idx, 0))
	sub := &sigReader{n: s.n, b: blob, vars: s.vars, ret: s.ret, depth: s.depth + 1}
	t := sub.typ()
	s.bad = s.bad || sub.bad
	return t
}

func plainNet(ns, name string) string {
	if p, ok := netPrim[ns+"."+name]; ok {
		return p
	}
	return name
}

var elemNames = map[byte]string{
	0x01: "void", 0x02: "bool", 0x03: "char", 0x04: "sbyte", 0x05: "byte", 0x06: "short", 0x07: "ushort",
	0x08: "int", 0x09: "uint", 0x0A: "long", 0x0B: "ulong", 0x0C: "float", 0x0D: "double", 0x0E: "String",
	0x16: "TypedReference", 0x18: "IntPtr", 0x19: "UIntPtr", 0x1C: "Object",
}

// typ reads a type: "int", "List<Cat>", "array<String>".
func (s *sigReader) typ() string {
	if s.depth > 12 {
		s.bad = true
		return ""
	}
	s.depth++
	defer func() { s.depth-- }()
	c := s.next()
	if name, ok := elemNames[c]; ok {
		return name
	}
	switch c {
	case 0x0F: // pointer
		return s.typ() + "*"
	case 0x10, 0x45: // by reference, pinned
		return s.typ()
	case 0x11, 0x12: // a struct, a class
		return s.token(s.uint())
	case 0x13: // a type parameter of the type
		k := s.uint()
		if s.ret && k < 10 {
			return "$" + strconv.Itoa(k)
		}
		if k < len(s.vars) {
			return s.vars[k]
		}
		return "T" + strconv.Itoa(k)
	case 0x1E: // a type parameter of the method: $M0 stands for the first type argument of the call
		k := s.uint()
		if s.ret {
			return "$M" + strconv.Itoa(k)
		}
		if k == 0 {
			return "T"
		}
		return "T" + strconv.Itoa(k)
	case 0x15: // List<int>
		s.next()
		name := s.token(s.uint())
		n := s.uint()
		if n > 16 {
			s.bad = true
			return name
		}
		args := make([]string, 0, n)
		for i := 0; i < n && !s.bad; i++ {
			args = append(args, s.typ())
		}
		return name + "<" + strings.Join(args, ",") + ">"
	case 0x1D: // T[]
		return "array<" + s.typ() + ">"
	case 0x14: // T[,]
		t := s.typ()
		s.uint() // rank
		for i, k := 0, s.uint(); i < k && !s.bad; i++ {
			s.uint()
		}
		for i, k := 0, s.uint(); i < k && !s.bad; i++ {
			s.uint()
		}
		return "array<" + t + ">"
	case 0x1F, 0x20: // a custom modifier, then the type
		s.uint()
		return s.typ()
	}
	s.bad = true
	return ""
}

// skipMods passes the custom modifiers before a type.
func (s *sigReader) skipMods() {
	for s.i < len(s.b) && (s.b[s.i] == 0x1F || s.b[s.i] == 0x20) {
		s.i++
		s.uint()
	}
}

// ---------------------------------------------------------------- members

// paramList writes "(int a, out float b)" for the method signature in b.
// It returns the text, the type the method returns (as the dictionary writes
// it) and the same as written for people.
func (n *netFile) methodSig(m uint32, blob []byte, vars []string, paramFrom, paramTo uint32) (sig, ret, pm string, ok bool) {
	s := &sigReader{n: n, b: blob, vars: vars}
	conv := s.next()
	if conv&0x0F == 0x05 { // varargs
		return "", "", "", false
	}
	if conv&0x10 != 0 {
		s.uint() // the method's own type parameters
	}
	count := s.uint()
	if count > 32 {
		return "", "", "", false
	}
	generic := conv&0x10 != 0
	var pats []string // each parameter's type, to read the method's type arguments from a call's arguments
	anyM := false
	s.skipMods()
	retStart := s.i
	rs := &sigReader{n: n, b: blob, i: retStart, vars: vars, ret: true}
	ret = rs.typ()
	if rs.bad {
		ret = ""
	}
	if s.i < len(s.b) && s.b[s.i] == 0x10 { // a ref return
		s.i++
	}
	s.typ()
	names := make([]string, count)
	flags := make([]uint32, count)
	for p := paramFrom; p < paramTo && p <= n.rows[tParam]; p++ {
		row := n.row(n.f, tParam, p, nil)
		if seq := int(row[1]); seq >= 1 && seq <= int(count) {
			names[seq-1], flags[seq-1] = n.str(n.f, row[2]), row[0]
		}
	}
	var b strings.Builder
	b.WriteByte('(')
	for i := 0; i < int(count) && !s.bad; i++ {
		s.skipMods()
		prefix := ""
		if s.i < len(s.b) && s.b[s.i] == 0x10 {
			prefix = "ref "
			if flags[i]&2 != 0 { // Out
				prefix = "out "
			}
			s.i++
		}
		i0 := s.i
		t := s.typ()
		if generic {
			pr := &sigReader{n: n, b: blob, i: i0, vars: vars, ret: true}
			pt := pr.typ()
			if pr.bad || !strings.Contains(pt, "$M") {
				pt = ""
			} else {
				anyM = true
			}
			pats = append(pats, pt)
		}
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(prefix + t)
		if names[i] != "" {
			b.WriteString(" " + names[i])
		}
	}
	b.WriteByte(')')
	if s.bad {
		return "", "", "", false
	}
	if anyM {
		pm = strings.Join(pats, ";")
	}
	return b.String(), ret, pm, true
}
