package sense

import "strings"

// language families: how definitions are written
const (
	famPy   = iota // Python: indentation, def/class, assignment defines
	famJS          // JavaScript / TypeScript
	famGo          // Go
	famRust        // Rust
	famC           // Java / C# / Kotlin: "Type name" declarations
)

// Spec describes one language to the lexer and the analysis.
type Spec struct {
	Name         string
	fam          int
	indent       bool // blocks by indentation; newlines inside brackets join lines
	lineComments []string
	blockStart   string
	blockEnd     string
	quotes       string
	triple       bool // """ strings
	template     bool // JS `...${x}...`
	rawBacktick  bool // Go `raw`
	strPrefix    bool // Python f"" r"" b""
	rawStr       bool // Rust r"" r#""#
	lifetimes    bool // Rust 'a
	verbatim     bool // C# @""
	regex        bool // JS /re/
	dollarIdent  bool // $ is part of a name
	keywords     map[string]bool
	dict         []string // the dictionary sections' prefixes ("py"; "js", "ts"), none for no dictionary
	// lint
	undefined bool // report names defined nowhere (needs a complete builtins list)
	unused    bool // report unused imports and local variables
}

func set(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

const jsReserved = "break case catch class const continue debugger default delete do else export extends finally for function if import in instanceof let new return super switch this throw try typeof var void while with yield await true false null"

var specs = map[string]*Spec{
	"Python": {Name: "Python", fam: famPy, indent: true, lineComments: []string{"#"}, quotes: "\"'", triple: true, strPrefix: true,
		keywords:  set("False None True and as assert async await break class continue def del elif else except finally for from global if import in is lambda nonlocal not or pass raise return try while with yield"),
		dict:      []string{"py"},
		undefined: true, unused: true},
	"JavaScript": {Name: "JavaScript", fam: famJS, lineComments: []string{"//"}, blockStart: "/*", blockEnd: "*/", quotes: "\"'`", template: true, regex: true, dollarIdent: true,
		keywords: set(jsReserved),
		dict:     []string{"js"}, unused: true},
	"TypeScript": {Name: "TypeScript", fam: famJS, lineComments: []string{"//"}, blockStart: "/*", blockEnd: "*/", quotes: "\"'`", template: true, regex: true, dollarIdent: true,
		keywords: set(jsReserved + " enum implements interface"),
		dict:     []string{"js", "ts"}, unused: true},
	"Go": {Name: "Go", fam: famGo, lineComments: []string{"//"}, blockStart: "/*", blockEnd: "*/", quotes: "\"'`", rawBacktick: true,
		keywords: set("break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var"),
		dict:     []string{"go"}},
	"Rust": {Name: "Rust", fam: famRust, lineComments: []string{"//"}, blockStart: "/*", blockEnd: "*/", quotes: "\"'", rawStr: true, lifetimes: true,
		keywords: set("as async await break const continue crate dyn else enum extern false fn for if impl in let loop match mod move mut pub ref return self Self static struct super trait true type unsafe use where while"),
		dict:     []string{"rs"}},
	"Java": {Name: "Java", fam: famC, lineComments: []string{"//"}, blockStart: "/*", blockEnd: "*/", quotes: "\"'", triple: true,
		keywords: set("abstract assert break case catch class const continue default do else enum extends final finally for goto if implements import instanceof interface native new package private protected public return static strictfp super switch synchronized this throw throws transient try volatile while true false null fun val object when is in"),
		dict:     []string{"java"}},
	"C#": {Name: "C#", fam: famC, lineComments: []string{"//"}, blockStart: "/*", blockEnd: "*/", quotes: "\"'", verbatim: true,
		keywords: set("abstract as base break case catch checked class const continue default delegate do else enum event explicit extern false finally fixed for foreach goto if implicit in interface internal is lock namespace new null operator out override params private protected public readonly ref return sealed sizeof stackalloc static struct switch this throw true try typeof unchecked unsafe using virtual volatile while"),
		dict:     []string{"cs"}},
}

// For returns the description of the language with the given name (the
// editor's LangDef.Name), or nil for a language sense knows nothing of.
func For(name string) *Spec { return specs[name] }

// typed declarations in the C family: these keywords stand for a type
var cTypeKw = set("int long short byte char boolean bool double float void decimal string object sbyte uint ulong ushort var dynamic")
