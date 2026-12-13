package sense

import (
	"bufio"
	"encoding/xml"
	"os"
	"path/filepath"
	"radgin/i18n"
	"strings"
	"sync"
)

// ---------------------------------------------------------------- what the hover shows of a DLL's name

// LibInfo describes a type or a member of the project's assemblies.
type LibInfo struct {
	Kind string // クラス, メソッド, プロパティ ...
	Decl string // "public void RpcMurderPlayer(PlayerControl target, bool didSucceed)"
	Type string // the type that declares it: "Game.Net.Packet"
	Asm  string // the DLL's file name
	Doc  string // the summary from the DLL's XML documentation file, if it has one
}

// ExtInfo describes the type typeName of the project's assemblies, or its
// member ("" for the type itself).
func ExtInfo(typeName, member string) (li LibInfo, ok bool) {
	defer func() {
		if recover() != nil {
			li, ok = LibInfo{}, false
		}
	}()
	st, t, ok := stubFor(typeName)
	if !ok {
		return LibInfo{}, false
	}
	at, found := st.lines[member]
	if !found {
		at = st.lines[""]
		member = ""
	}
	if at < 0 || at >= len(st.rows) {
		return LibInfo{}, false
	}
	decl := strings.TrimRight(strings.TrimSpace(st.rows[at]), ";,")
	li = LibInfo{Decl: decl, Type: qual(t.ns, t.name), Asm: filepath.Base(t.path)}
	clr := qual(t.ns, t.name)
	if st.arity > 0 {
		clr += "`" + string(rune('0'+min(st.arity, 9)))
	}
	id := "T:" + clr
	switch {
	case member == "":
		switch {
		case strings.Contains(decl, " interface "):
			li.Kind = i18n.N("インターフェース")
		case strings.Contains(decl, " enum "):
			li.Kind = i18n.N("列挙型")
		case strings.Contains(decl, " struct "):
			li.Kind = i18n.N("構造体")
		default:
			li.Kind = i18n.N("クラス")
		}
	case strings.Contains(decl, "{ get") || strings.Contains(decl, "{ set"):
		li.Kind, id = i18n.N("プロパティ"), "P:"+clr+"."+member
	case strings.Contains(decl, "("):
		li.Kind, id = i18n.N("メソッド"), "M:"+clr+"."+member
		if member == t.name {
			id = "M:" + clr + ".#ctor"
		}
	case strings.Contains(decl, " const "):
		li.Kind, id = i18n.N("定数"), "F:"+clr+"."+member
	case !strings.Contains(decl, " "):
		li.Kind, id = i18n.N("列挙値"), "F:"+clr+"."+member
	default:
		li.Kind, id = i18n.N("フィールド"), "F:"+clr+"."+member
	}
	li.Doc = docSummary(strings.TrimSuffix(t.path, filepath.Ext(t.path))+".xml", id)
	return li, true
}

var (
	docMu    sync.Mutex
	docCache = map[string]string{}
)

func resetDocs() {
	docMu.Lock()
	docCache = map[string]string{}
	docMu.Unlock()
}

// docSummary reads the <summary> of the member id ("M:Ns.Type.Method": any of
// its overloads) from an XML documentation file. The file is read in a stream
// and left unread after the member, so nothing of it stays in memory.
func docSummary(file, id string) string {
	key := file + "|" + id
	docMu.Lock()
	s, hit := docCache[key]
	docMu.Unlock()
	if hit {
		return s
	}
	s = readDoc(file, id)
	docMu.Lock()
	if len(docCache) > 64 {
		docCache = map[string]string{}
	}
	docCache[key] = s
	docMu.Unlock()
	return s
}

func readDoc(file, id string) (text string) {
	eachMember(file, func(name string, dec *xml.Decoder) bool {
		if name != id && !strings.HasPrefix(name, id+"(") {
			return false
		}
		text = readSummary(dec)
		return true
	})
	return text
}

// eachMember walks the <member name="..."> elements of an XML documentation
// file in a stream; visit gets the name and the decoder (inside the element,
// which it may read) and returns true to stop.
func eachMember(file string, visit func(name string, dec *xml.Decoder) (stop bool)) {
	f, err := os.Open(file)
	if err != nil {
		return
	}
	defer f.Close()
	dec := xml.NewDecoder(bufio.NewReaderSize(f, 32<<10))
	dec.Strict = false
	for {
		tok, err := dec.Token()
		if err != nil {
			return
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "member" {
			continue
		}
		name := ""
		for _, a := range se.Attr {
			if a.Name.Local == "name" {
				name = a.Value
			}
		}
		if visit(name, dec) {
			return
		}
	}
}

// readSummary reads the member element the decoder is in and returns the
// text of its <summary>: <see cref="T:Foo.Bar"/> as Bar, <paramref name="x"/> as x.
func readSummary(dec *xml.Decoder) string {
	var b strings.Builder
	depth, in := 1, 0 // in: depth of <summary> (0: outside)
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch {
			case t.Name.Local == "summary" && in == 0:
				in = depth
			case in > 0:
				for _, a := range t.Attr {
					switch a.Name.Local {
					case "cref":
						v := a.Value
						if i := strings.IndexByte(v, '('); i >= 0 {
							v = v[:i]
						}
						if i := strings.LastIndexAny(v, ".:"); i >= 0 {
							v = v[i+1:]
						}
						b.WriteString(v)
					case "name", "langword":
						b.WriteString(a.Value)
					}
				}
			}
		case xml.EndElement:
			if in > 0 && depth == in {
				return docTidy(b.String())
			}
			depth--
		case xml.CharData:
			if in > 0 {
				b.Write(t)
			}
		}
	}
	return docTidy(b.String())
}

func docTidy(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 400 {
		s = string(r[:400]) + "…"
	}
	return s
}

// typeDocs reads, in one pass over an XML documentation file, the summaries of
// a type and its members: "" is the type, ".ctor" its constructors, any other
// key a member's name (the first of its overloads). Only these stay in memory.
func typeDocs(file, clr string) map[string]string {
	out := map[string]string{}
	eachMember(file, func(name string, dec *xml.Decoder) bool {
		key := ""
		switch {
		case name == "T:"+clr:
		case len(name) > 2 && strings.HasPrefix(name[2:], clr+".") && strings.IndexByte("MPFE", name[0]) >= 0 && name[1] == ':':
			key = name[2+len(clr)+1:]
			if i := strings.IndexByte(key, '('); i >= 0 {
				key = key[:i]
			}
			if key == "#ctor" {
				key = ".ctor"
			}
			if strings.ContainsAny(key, ".#") && key != ".ctor" { // a nested type's member, an explicit implementation
				return false
			}
		default:
			return false
		}
		if _, dup := out[key]; dup {
			return false
		}
		if t := readSummary(dec); t != "" {
			out[key] = t
		}
		return len(out) >= 4000
	})
	return out
}
