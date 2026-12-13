package sense

import (
	_ "embed"
	"strings"
	"sync"
)

// ---------------------------------------------------------------- the dictionary
//
// The standard library's names, in dict/*.txt (read as below). Sections:
//
//	@py builtins          the names every file sees
//	@py mod collections   a module's members
//	@py type list         a type's members ("< dict" after it: and dict's)
//	@js global / static Math / type Array
//
// Entries are separated by newlines or ';':
//
//	name(params) -> type  a function (returning type)
//	^Name(params)         a class
//	name: type            a value of the type
//	name                  a value

type entry struct {
	name string
	sig  string
	ret  string
	kind SymKind
	pm   string // a generic method of an assembly: the types of its parameters, ";" between ("$M0" for its first type parameter)
	mod  uint8  // a member of an assembly: modProtected, modAbstract ...
	tp   uint8  // a method of an assembly: how many type parameters it has
}

const (
	modProtected = 1 << iota
	modAbstract
	modVirtual
	modOverride
	modProp // a property
	modGet  // a property that can be read
	modSet  // a property that can be written
)

func (e entry) typ() string {
	switch {
	case e.kind == KClass:
		return "k:" + e.name
	case e.kind == KModule:
		return "mod:" + e.ret
	case e.ret == "":
		return ""
	case e.kind == KFunc || e.kind == KMethod:
		return "r:" + e.ret
	}
	return "t:" + e.ret
}

func (e entry) detail() string {
	d := e.sig
	if e.ret != "" && (e.kind == KFunc || e.kind == KMethod) {
		d += " -> " + e.ret
	} else if e.ret != "" {
		d = e.ret
	}
	return d
}

type section struct {
	base    string
	entries []entry
	index   map[string]int
}

// The dictionaries are text files built into the exe (dict/*.txt). They are
// not read at start, nor all at once: the first time a language needs its
// dictionary, only the section headers are found (where each section
// starts), and a section is read into entries the first time it is asked
// for. The text itself stays in the exe's read-only data, which Windows
// reads from the disk page by page as it is touched and may drop again.

//go:embed dict/py.txt
var dictPy string

//go:embed dict/js.txt
var dictJS string

//go:embed dict/java.txt
var dictJava string

//go:embed dict/cs.txt
var dictCS string

//go:embed dict/go.txt
var dictGo string

//go:embed dict/rs.txt
var dictRust string

// dictFiles: a section name's first word -> the text holding it
var dictFiles = map[string]*string{"py": &dictPy, "js": &dictJS, "ts": &dictJS,
	"java": &dictJava, "cs": &dictCS, "go": &dictGo, "rs": &dictRust}

type dictText struct {
	once  sync.Once
	spans map[string][2]int // section name -> where its lines are in the text
}

var (
	dictMu    sync.Mutex
	dictIdx   = map[*string]*dictText{}
	dictCache = map[string]*section{} // sections read so far
)

// dictOf: the section index of the text holding the sections of key.
func dictOf(key string) (*string, *dictText) {
	p := dictFiles[key]
	if p == nil {
		return nil, nil
	}
	dictMu.Lock()
	d := dictIdx[p]
	if d == nil {
		d = &dictText{}
		dictIdx[p] = d
	}
	dictMu.Unlock()
	d.once.Do(func() { d.spans = indexSections(*p) })
	return p, d
}

// indexSections finds where each "@name" section of text starts and ends.
func indexSections(text string) map[string][2]int {
	m := map[string][2]int{}
	name, start := "", 0
	for i := 0; i < len(text); {
		j := strings.IndexByte(text[i:], '\n')
		if j < 0 {
			j = len(text) - i
		}
		if line := text[i : i+j]; strings.HasPrefix(line, "@") {
			if name != "" {
				m[name] = [2]int{start, i}
			}
			name, _, _ = strings.Cut(line[1:], " < ")
			name, start = strings.TrimSpace(name), i
		}
		i += j + 1
	}
	if name != "" {
		m[name] = [2]int{start, len(text)}
	}
	return m
}

// parseSection reads one section ("@name < base" and its entries).
func parseSection(text string) *section {
	var cur *section
	inType := false
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if line[0] == '@' {
			name, base, _ := strings.Cut(line[1:], " < ")
			name = strings.TrimSpace(name)
			cur = &section{base: strings.TrimSpace(base), index: map[string]int{}}
			if base != "" {
				cur.base = name[:strings.LastIndexByte(name, ' ')+1] + cur.base
			}
			inType = strings.Contains(name, " type ")
			continue
		}
		if cur == nil {
			continue
		}
		for _, s := range strings.Split(line, ";") {
			if s = strings.TrimSpace(s); s != "" {
				e := parseEntry(s, inType)
				cur.index[e.name] = len(cur.entries)
				cur.entries = append(cur.entries, e)
			}
		}
	}
	return cur
}

func parseEntry(s string, inType bool) entry {
	var e entry
	class := strings.HasPrefix(s, "^")
	s = strings.TrimPrefix(s, "^")
	if i := strings.Index(s, " -> "); i >= 0 {
		e.ret, s = strings.TrimSpace(s[i+4:]), s[:i]
	}
	switch {
	case strings.IndexByte(s, '(') >= 0:
		i := strings.IndexByte(s, '(')
		e.name, e.sig = s[:i], s[i:]
		e.kind = KFunc
		if inType {
			e.kind = KMethod
		}
	case strings.Contains(s, ": "):
		i := strings.Index(s, ": ")
		e.name, e.ret = s[:i], strings.TrimSpace(s[i+2:])
		e.kind = KVar
		if inType {
			e.kind = KField
		}
	default:
		e.name = s
		e.kind = KVar
		if inType {
			e.kind = KField
		}
	}
	if class {
		e.kind = KClass
	}
	return e
}

// sec is the section of the given name ("java type String"), read the
// first time it is asked for; nil when there is none. A C# type the
// dictionary lacks may come from the assemblies of the project (dotnet_ext.go).
func sec(name string) *section {
	s := embeddedSec(name)
	if s == nil && strings.HasPrefix(name, "cs ") && extActive() {
		return extSec(name)
	}
	return s
}

func embeddedSec(name string) *section {
	key, _, _ := strings.Cut(name, " ")
	p, d := dictOf(key)
	if p == nil {
		return nil
	}
	dictMu.Lock()
	defer dictMu.Unlock()
	if s, ok := dictCache[name]; ok {
		return s
	}
	var s *section
	if sp, ok := d.spans[name]; ok {
		s = parseSection((*p)[sp[0]:sp[1]])
	}
	dictCache[name] = s
	return s
}

// sectionNames: the names of the sections whose name starts with p.
func sectionNames(p string) []string {
	key, _, _ := strings.Cut(p, " ")
	_, d := dictOf(key)
	if d == nil {
		return nil
	}
	var out []string
	for name := range d.spans {
		if strings.HasPrefix(name, p) {
			out = append(out, name)
		}
	}
	return out
}

func hasSec(name string) bool { return sec(name) != nil }

func lookupEntry(name, m string) (entry, bool) {
	for _, s := range typeChain(name) {
		if x := sec(s); x != nil {
			if i, ok := x.index[m]; ok {
				return x.entries[i], true
			}
		}
	}
	return entry{}, false
}

// typeChain: the section and the ones it inherits from.
func typeChain(name string) []string {
	var out []string
	for name != "" && len(out) < 12 {
		x := sec(name)
		if x == nil {
			break
		}
		out = append(out, name)
		name = x.base
	}
	return out
}

func dictNames(name string) map[string]bool {
	m := map[string]bool{}
	if x := sec(name); x != nil {
		for _, e := range x.entries {
			m[e.name] = true
		}
	}
	return m
}

// dictImported fills in a name imported from a module of the dictionary.
func dictImported(y *Sym, modSec, name string) {
	e, ok := lookupEntry(modSec, name)
	if !ok {
		if hasSec(modSec + "." + name) {
			y.Kind, y.typ = KModule, "mod:"+strings.TrimPrefix(modSec, "py mod ")+"."+name
		}
		return
	}
	switch e.kind {
	case KClass:
		y.Kind = KClass
	case KFunc:
		y.Kind = KFunc
	}
	y.Detail = e.detail()
	y.typ = e.typ()
}
