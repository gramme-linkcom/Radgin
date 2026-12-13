package sense

import (
	"debug/pe"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"strings"
)

// ---------------------------------------------------------------- reading a .NET assembly
//
// A .NET DLL carries its types, members and signatures as "metadata"
// (ECMA-335, II.22 and II.23). It is read here without any outside tool and
// without keeping the file in memory: only where each table and heap lies is
// remembered (a few hundred bytes), and a row or a string is read from the
// file when it is asked for. The operating system's file cache does the
// buffering, and gives it back when the memory is needed.

// the tables of the metadata that are read for their content
const (
	tModule        = 0x00
	tTypeRef       = 0x01
	tTypeDef       = 0x02
	tField         = 0x04
	tMethodDef     = 0x06
	tParam         = 0x08
	tInterfaceImpl = 0x09
	tMemberRef     = 0x0A
	tEvent         = 0x14
	tPropertyMap   = 0x15
	tProperty      = 0x17
	tMethodSem     = 0x18
	tTypeSpec      = 0x1B
	tNestedClass   = 0x29
	tGenericParam  = 0x2A
)

// A column of a table is: its size in bytes (fix(2), fix(4)); cStr, cGUID or
// cBlob (an index into that heap); cTable+n (a row of table n); or cCoded+k
// (a coded index, see codedTabs).
const (
	cStr   = 50
	cGUID  = 51
	cBlob  = 52
	cTable = 100
	cCoded = 200
)

func fix(n int) int { return n }

// the coded indexes: which tables they point into, and how many bits tell it
var codedTabs = [][]int{
	{tTypeDef, tTypeRef, tTypeSpec}, // 0 TypeDefOrRef
	{tField, tParam, tProperty},     // 1 HasConstant
	{tMethodDef, tField, tTypeRef, tTypeDef, tParam, tInterfaceImpl, tMemberRef, tModule, -1, tProperty, tEvent, 0x11, 0x1A, tTypeSpec, 0x20, 0x23, 0x26, 0x27, 0x28, tGenericParam, 0x2C, 0x2B}, // 2 HasCustomAttribute
	{tField, tParam},                                  // 3 HasFieldMarshal
	{tTypeDef, tMethodDef, 0x20},                      // 4 HasDeclSecurity
	{tTypeDef, tTypeRef, 0x1A, tMethodDef, tTypeSpec}, // 5 MemberRefParent
	{tEvent, tProperty},                               // 6 HasSemantics
	{tMethodDef, tMemberRef},                          // 7 MethodDefOrRef
	{tField, tMethodDef},                              // 8 MemberForwarded
	{0x26, 0x23, 0x27},                                // 9 Implementation
	{-1, -1, tMethodDef, tMemberRef, -1},              // 10 CustomAttributeType
	{tModule, 0x1A, 0x23, tTypeRef},                   // 11 ResolutionScope
	{tTypeDef, tMethodDef},                            // 12 TypeOrMethodDef
}

var codedBits = []int{2, 2, 5, 1, 2, 3, 1, 1, 1, 2, 3, 2, 1}

// the columns of each table, by table number (II.22)
var tableCols = map[int][]int{
	0x00: {fix(2), cStr, cGUID, cGUID, cGUID},
	0x01: {cCoded + 11, cStr, cStr},
	0x02: {fix(4), cStr, cStr, cCoded + 0, cTable + tField, cTable + tMethodDef},
	0x03: {cTable + tField},
	0x04: {fix(2), cStr, cBlob},
	0x05: {cTable + tMethodDef},
	0x06: {fix(4), fix(2), fix(2), cStr, cBlob, cTable + tParam},
	0x07: {cTable + tParam},
	0x08: {fix(2), fix(2), cStr},
	0x09: {cTable + tTypeDef, cCoded + 0},
	0x0A: {cCoded + 5, cStr, cBlob},
	0x0B: {fix(2), cCoded + 1, cBlob},
	0x0C: {cCoded + 2, cCoded + 10, cBlob},
	0x0D: {cCoded + 3, cBlob},
	0x0E: {fix(2), cCoded + 4, cBlob},
	0x0F: {fix(2), fix(4), cTable + tTypeDef},
	0x10: {fix(4), cTable + tField},
	0x11: {cBlob},
	0x12: {cTable + tTypeDef, cTable + tEvent},
	0x13: {cTable + tEvent},
	0x14: {fix(2), cStr, cCoded + 0},
	0x15: {cTable + tTypeDef, cTable + tProperty},
	0x16: {cTable + tProperty},
	0x17: {fix(2), cStr, cBlob},
	0x18: {fix(2), cTable + tMethodDef, cCoded + 6},
	0x19: {cTable + tTypeDef, cCoded + 7, cCoded + 7},
	0x1A: {cStr},
	0x1B: {cBlob},
	0x1C: {fix(2), cCoded + 8, cStr, cTable + 0x1A},
	0x1D: {fix(4), cTable + tField},
	0x1E: {fix(4), fix(4)},
	0x1F: {fix(4)},
	0x20: {fix(4), fix(2), fix(2), fix(2), fix(2), fix(4), cBlob, cStr, cStr},
	0x21: {fix(4)},
	0x22: {fix(4), fix(4), fix(4)},
	0x23: {fix(2), fix(2), fix(2), fix(2), fix(4), cBlob, cStr, cStr, cBlob},
	0x24: {fix(4), cTable + 0x23},
	0x25: {fix(4), fix(4), fix(4), cTable + 0x23},
	0x26: {fix(4), cStr, cBlob},
	0x27: {fix(4), fix(4), cStr, cStr, cCoded + 9},
	0x28: {fix(4), fix(4), cStr, cCoded + 9},
	0x29: {cTable + tTypeDef, cTable + tTypeDef},
	0x2A: {fix(2), fix(2), cCoded + 12, cStr},
	0x2B: {cCoded + 7, cBlob},
	0x2C: {cTable + 0x2A, cCoded + 0},
}

// asmInfo is where things lie in one assembly's file: all it keeps in memory.
type asmInfo struct {
	path    string
	size    int64
	mtime   int64
	strOff  int64 // file offsets of the heaps
	strLen  int64
	blobOff int64
	blobLen int64
	rows    [64]uint32 // row counts
	tabOff  [64]int64  // file offset of each table
	rowSize [64]int
	colOff  [64][]int
	colSize [64][]int
	idxWide [64]bool // a row index of the table takes 4 bytes
	strWide bool
	blobW   bool
	guidW   bool
	name    string // the assembly's name
}

var errNotNet = errors.New("not a .NET assembly")

// openAsmInfo reads the headers of the file at path.
func openAsmInfo(path string) (*asmInfo, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	pf, err := pe.NewFile(f)
	if err != nil {
		return nil, errNotNet
	}
	defer pf.Close()
	var dir pe.DataDirectory
	switch h := pf.OptionalHeader.(type) {
	case *pe.OptionalHeader32:
		if len(h.DataDirectory) > 14 {
			dir = h.DataDirectory[14]
		}
	case *pe.OptionalHeader64:
		if len(h.DataDirectory) > 14 {
			dir = h.DataDirectory[14]
		}
	}
	if dir.VirtualAddress == 0 {
		return nil, errNotNet
	}
	rva2off := func(rva uint32) int64 {
		for _, s := range pf.Sections {
			if rva >= s.VirtualAddress && rva < s.VirtualAddress+max(s.VirtualSize, s.Size) {
				return int64(rva-s.VirtualAddress) + int64(s.Offset)
			}
		}
		return -1
	}
	cli := rva2off(dir.VirtualAddress)
	if cli < 0 {
		return nil, errNotNet
	}
	var ch [16]byte
	if _, err := f.ReadAt(ch[:], cli+8); err != nil {
		return nil, errNotNet
	}
	mdRVA := binary.LittleEndian.Uint32(ch[0:])
	mdSize := binary.LittleEndian.Uint32(ch[4:])
	md := rva2off(mdRVA)
	if md < 0 || mdSize < 32 {
		return nil, errNotNet
	}
	head := make([]byte, min(int64(mdSize), 4096))
	if _, err := f.ReadAt(head, md); err != nil && err != io.EOF {
		return nil, errNotNet
	}
	if len(head) < 20 || binary.LittleEndian.Uint32(head) != 0x424A5342 {
		return nil, errNotNet
	}
	vlen := int(binary.LittleEndian.Uint32(head[12:]))
	p := 16 + vlen
	if p+4 > len(head) {
		return nil, errNotNet
	}
	nstreams := int(binary.LittleEndian.Uint16(head[p+2:]))
	p += 4
	a := &asmInfo{path: path, size: st.Size(), mtime: st.ModTime().UnixNano()}
	var tabOff, tabLen int64
	for i := 0; i < nstreams; i++ {
		if p+8 > len(head) {
			return nil, errNotNet
		}
		off := int64(binary.LittleEndian.Uint32(head[p:]))
		sz := int64(binary.LittleEndian.Uint32(head[p+4:]))
		p += 8
		e := p
		for e < len(head) && head[e] != 0 {
			e++
		}
		name := string(head[p:e])
		p = (e + 4) &^ 3
		switch name {
		case "#~", "#-":
			tabOff, tabLen = md+off, sz
		case "#Strings":
			a.strOff, a.strLen = md+off, sz
		case "#Blob":
			a.blobOff, a.blobLen = md+off, sz
		}
	}
	if tabOff == 0 || a.strOff == 0 || tabLen < 24 {
		return nil, errNotNet
	}
	th := make([]byte, 24+64*4+4)
	if _, err := f.ReadAt(th, tabOff); err != nil && err != io.EOF {
		return nil, errNotNet
	}
	heaps := th[6]
	a.strWide, a.guidW, a.blobW = heaps&1 != 0, heaps&2 != 0, heaps&4 != 0
	valid := binary.LittleEndian.Uint64(th[8:])
	q := 24
	for t := 0; t < 64; t++ {
		if valid&(1<<uint(t)) != 0 {
			a.rows[t] = binary.LittleEndian.Uint32(th[q:])
			q += 4
		}
	}
	if heaps&0x40 != 0 {
		q += 4
	}
	for t := range a.rows {
		a.idxWide[t] = a.rows[t] > 0xFFFF
	}
	codedWide := make([]bool, len(codedTabs))
	for k, tabs := range codedTabs {
		var most uint32
		for _, t := range tabs {
			if t >= 0 && a.rows[t] > most {
				most = a.rows[t]
			}
		}
		codedWide[k] = most >= 1<<uint(16-codedBits[k])
	}
	off := tabOff + int64(q)
	for t := 0; t < 64; t++ {
		cols := tableCols[t]
		if a.rows[t] == 0 {
			continue
		}
		if cols == nil {
			return nil, errNotNet
		}
		a.tabOff[t] = off
		sz, cur := 0, 0
		for _, c := range cols {
			w := 0
			switch {
			case c >= cCoded:
				w = 2
				if codedWide[c-cCoded] {
					w = 4
				}
			case c >= cTable:
				w = 2
				if a.idxWide[c-cTable] {
					w = 4
				}
			case c == cStr:
				w = 2
				if a.strWide {
					w = 4
				}
			case c == cGUID:
				w = 2
				if a.guidW {
					w = 4
				}
			case c == cBlob:
				w = 2
				if a.blobW {
					w = 4
				}
			default:
				w = c
			}
			a.colOff[t] = append(a.colOff[t], cur)
			a.colSize[t] = append(a.colSize[t], w)
			cur += w
		}
		sz = cur
		a.rowSize[t] = sz
		off += int64(sz) * int64(a.rows[t])
		if off > a.size { // rows that the file has no room for: not a metadata we can read
			return nil, errNotNet
		}
	}
	if a.rows[tModule] > 0 {
		// the assembly's name: from the Assembly table (0x20), when it has one
		if a.rows[0x20] > 0 {
			a.name = a.str(f, a.get(f, 0x20, 1, 7))
		}
	}
	return a, nil
}

// get reads column c of row r (1-based) of table t.
func (a *asmInfo) get(f io.ReaderAt, t int, r uint32, c int) uint32 {
	if r == 0 || r > a.rows[t] {
		return 0
	}
	var b [4]byte
	w := a.colSize[t][c]
	off := a.tabOff[t] + int64(r-1)*int64(a.rowSize[t]) + int64(a.colOff[t][c])
	if _, err := f.ReadAt(b[:w], off); err != nil && err != io.EOF {
		return 0
	}
	if w == 2 {
		return uint32(binary.LittleEndian.Uint16(b[:]))
	}
	return binary.LittleEndian.Uint32(b[:])
}

// row reads all columns of row r of table t in one read.
func (a *asmInfo) row(f io.ReaderAt, t int, r uint32, out []uint32) []uint32 {
	n := len(a.colSize[t])
	out = out[:0]
	if r == 0 || r > a.rows[t] {
		return append(out, make([]uint32, n)...)
	}
	buf := make([]byte, a.rowSize[t])
	f.ReadAt(buf, a.tabOff[t]+int64(r-1)*int64(a.rowSize[t]))
	for c := 0; c < n; c++ {
		o := a.colOff[t][c]
		if a.colSize[t][c] == 2 {
			out = append(out, uint32(binary.LittleEndian.Uint16(buf[o:])))
		} else {
			out = append(out, binary.LittleEndian.Uint32(buf[o:]))
		}
	}
	return out
}

// str reads the string at off in #Strings.
func (a *asmInfo) str(f io.ReaderAt, off uint32) string {
	if off == 0 || int64(off) >= a.strLen {
		return ""
	}
	var buf [160]byte
	n := int64(len(buf))
	if int64(off)+n > a.strLen {
		n = a.strLen - int64(off)
	}
	m, _ := f.ReadAt(buf[:n], a.strOff+int64(off))
	if i := strings.IndexByte(string(buf[:m]), 0); i >= 0 {
		return string(buf[:i])
	}
	// a long name: read on
	out := append([]byte(nil), buf[:m]...)
	for pos := int64(off) + int64(m); pos < a.strLen && len(out) < 4096; {
		k, _ := f.ReadAt(buf[:], a.strOff+pos)
		if k <= 0 {
			break
		}
		if i := strings.IndexByte(string(buf[:k]), 0); i >= 0 {
			return string(append(out, buf[:i]...))
		}
		out = append(out, buf[:k]...)
		pos += int64(k)
	}
	return string(out)
}

// blob reads the blob at off in #Blob.
func (a *asmInfo) blob(f io.ReaderAt, off uint32) []byte {
	if off == 0 || int64(off) >= a.blobLen {
		return nil
	}
	var h [4]byte
	f.ReadAt(h[:], a.blobOff+int64(off))
	n, k := uncompress(h[:])
	if k == 0 || n > 1<<20 || int64(off)+int64(k)+int64(n) > a.blobLen {
		return nil
	}
	buf := make([]byte, n)
	if _, err := f.ReadAt(buf, a.blobOff+int64(off)+int64(k)); err != nil && err != io.EOF {
		return nil
	}
	return buf
}

// uncompress reads a compressed unsigned integer (II.23.2): its value and how
// many bytes it took; 0 bytes for something that is not one.
func uncompress(b []byte) (int, int) {
	if len(b) == 0 {
		return 0, 0
	}
	switch c := b[0]; {
	case c&0x80 == 0:
		return int(c), 1
	case c&0xC0 == 0x80 && len(b) >= 2:
		return int(c&0x3F)<<8 | int(b[1]), 2
	case c&0xE0 == 0xC0 && len(b) >= 4:
		return int(c&0x1F)<<24 | int(b[1])<<16 | int(b[2])<<8 | int(b[3]), 4
	}
	return 0, 0
}
