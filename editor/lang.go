package editor

import (
	"path/filepath"
	"strings"
	"unicode"
)

// ---------------------------------------------------------------- languages
//
// Syntax colouring for the general-purpose mode. C and C++ keep their own
// lexer (lexer.go) and the built-in analysis; every other language is
// described by a table and coloured by lexLang: comments, strings,
// numbers, keywords, types and calls. No process runs for any of this.

type LangDef struct {
	Name         string
	cxx          bool     // C / C++: lexer.go plus completion, hover and hints
	lineComments []string // "//", "#", "--" ...
	blockStart   string   // "/*", "<!--" ...
	blockEnd     string
	quotes       string // characters that open a string
	multiQuote   rune   // a quote whose string may span lines (` in Go and JS)
	triple       bool   // Python """ and '''
	preproc      bool   // '#' lines are directives (C#)
	decorators   bool   // @name is a decorator / annotation
	dashIdent    bool   // '-' is part of a name (CSS, shell options)
	dollarVars   bool   // $name is a variable (shell, PowerShell, PHP)
	caseless     bool   // keywords match in any case (SQL, PowerShell, batch)
	markup       bool   // HTML / XML tags
	markdown     bool
	typst        bool // Typst: lexTypst (lang_typst.go)
	keywords     map[string]bool
	types        map[string]bool
}

// lexer states carried from one line to the next
const (
	lsNormal  uint8 = iota
	lsBlock         // inside a block comment
	lsTriple2       // inside """
	lsTriple1       // inside '''
	lsMulti         // inside a multi-line quote (`)
	lsFence         // inside a markdown code fence
)

func words(s string) map[string]bool { return set(s) }

var (
	LangCpp = &LangDef{Name: "C++", cxx: true}
	LangC   = &LangDef{Name: "C", cxx: true}

	LangGo = &LangDef{Name: "Go", lineComments: []string{"//"}, blockStart: "/*", blockEnd: "*/", quotes: "\"'`", multiQuote: '`',
		keywords: words("break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var true false nil iota"),
		types:    words("bool byte complex64 complex128 error float32 float64 int int8 int16 int32 int64 rune string uint uint8 uint16 uint32 uint64 uintptr any comparable append cap clear close complex copy delete imag len make max min new panic print println real recover")}

	LangPy = &LangDef{Name: "Python", lineComments: []string{"#"}, quotes: "\"'", triple: true, decorators: true,
		keywords: words("False None True and as assert async await break class continue def del elif else except finally for from global if import in is lambda nonlocal not or pass raise return try while with yield match case self cls"),
		types:    words("int float str bool list dict set tuple bytes bytearray object type range len print open super isinstance enumerate zip map filter sorted reversed sum min max abs any all iter next input round divmod pow hash id repr format getattr setattr hasattr Exception ValueError TypeError KeyError IndexError np pd torch nn plt tf")}

	jsKeywords = "break case catch class const continue debugger default delete do else export extends finally for function if import in instanceof let new return super switch this throw try typeof var void while with yield async await of static get set true false null undefined from as"
	LangJS     = &LangDef{Name: "JavaScript", lineComments: []string{"//"}, blockStart: "/*", blockEnd: "*/", quotes: "\"'`", multiQuote: '`', decorators: true,
		keywords: words(jsKeywords),
		types:    words("Array Object String Number Boolean Map Set Promise Date Math JSON RegExp Error Symbol BigInt console window document globalThis require module exports process")}
	LangTS = &LangDef{Name: "TypeScript", lineComments: []string{"//"}, blockStart: "/*", blockEnd: "*/", quotes: "\"'`", multiQuote: '`', decorators: true,
		keywords: words(jsKeywords + " interface type enum implements namespace declare abstract private protected public readonly keyof infer is satisfies"),
		types:    words("string number boolean any unknown never void object bigint symbol Array Object String Number Boolean Map Set Promise Date Math JSON Record Partial Readonly Pick Omit ReturnType console window document")}

	LangCS = &LangDef{Name: "C#", lineComments: []string{"//"}, blockStart: "/*", blockEnd: "*/", quotes: "\"'", preproc: true,
		keywords: words("abstract as base break case catch checked class const continue default delegate do else enum event explicit extern false finally fixed for foreach goto if implicit in interface internal is lock namespace new null operator out override params private protected public readonly record ref return sealed sizeof stackalloc static struct switch this throw true try typeof unchecked unsafe using virtual volatile while async await var get set init value yield where when with nameof required"),
		types:    words("bool byte sbyte char decimal double float int uint nint nuint long ulong short ushort object string void dynamic List Dictionary HashSet Queue Stack Console Math String Task Span Array Enumerable IEnumerable Func Action Tuple")}

	LangJava = &LangDef{Name: "Java", lineComments: []string{"//"}, blockStart: "/*", blockEnd: "*/", quotes: "\"'", decorators: true,
		keywords: words("abstract assert break case catch class const continue default do else enum extends final finally for goto if implements import instanceof interface native new package private protected public return static strictfp super switch synchronized this throw throws transient try volatile while var record true false null"),
		types:    words("boolean byte char double float int long short void String Integer Long Double Boolean Character Object List ArrayList Map HashMap Set HashSet System Math Scanner")}

	LangRust = &LangDef{Name: "Rust", lineComments: []string{"//"}, blockStart: "/*", blockEnd: "*/", quotes: "\"", decorators: false,
		keywords: words("as async await break const continue crate dyn else enum extern false fn for if impl in let loop match mod move mut pub ref return self Self static struct super trait true type unsafe use where while"),
		types:    words("bool char f32 f64 i8 i16 i32 i64 i128 isize str u8 u16 u32 u64 u128 usize String Vec Option Some None Result Ok Err Box HashMap HashSet BTreeMap VecDeque println print format vec")}

	LangHTML = &LangDef{Name: "HTML", blockStart: "<!--", blockEnd: "-->", quotes: "\"'", markup: true}
	LangXML  = &LangDef{Name: "XML", blockStart: "<!--", blockEnd: "-->", quotes: "\"'", markup: true}

	LangCSS = &LangDef{Name: "CSS", lineComments: []string{"//"}, blockStart: "/*", blockEnd: "*/", quotes: "\"'", dashIdent: true, decorators: true,
		keywords: words("important inherit initial unset none auto block inline flex grid absolute relative fixed sticky solid dashed transparent bold normal center left right top bottom"),
		types:    words("px em rem vh vw fr deg ms s")}

	LangJSON = &LangDef{Name: "JSON", lineComments: []string{"//"}, blockStart: "/*", blockEnd: "*/", quotes: "\"",
		keywords: words("true false null")}

	LangYAML = &LangDef{Name: "YAML", lineComments: []string{"#"}, quotes: "\"'",
		keywords: words("true false null yes no on off True False Null")}
	LangTOML = &LangDef{Name: "TOML", lineComments: []string{"#"}, quotes: "\"'",
		keywords: words("true false")}

	LangShell = &LangDef{Name: "Shell", lineComments: []string{"#"}, quotes: "\"'`", dashIdent: true, dollarVars: true,
		keywords: words("if then else elif fi case esac for while until do done in function return exit export local readonly source alias set unset shift break continue echo cd test true false")}
	LangPS = &LangDef{Name: "PowerShell", lineComments: []string{"#"}, blockStart: "<#", blockEnd: "#>", quotes: "\"'", dashIdent: true, dollarVars: true, caseless: true,
		keywords: words("begin break catch class continue data do dynamicparam else elseif end exit filter finally for foreach function if in param process return switch throw trap try until using while")}
	LangBat = &LangDef{Name: "Batch", lineComments: []string{"::", "rem ", "REM "}, quotes: "\"", caseless: true,
		keywords: words("echo set if else for in do goto call exit not exist errorlevel defined pause setlocal endlocal shift start cd")}
	LangSQL = &LangDef{Name: "SQL", lineComments: []string{"--"}, blockStart: "/*", blockEnd: "*/", quotes: "'\"", caseless: true,
		keywords: words("select from where insert into values update set delete create table drop alter add primary key foreign references join left right inner outer on group by order having limit offset as and or not null is in like between distinct union all case when then else end index view exists default unique"),
		types:    words("int integer bigint smallint text varchar char boolean date timestamp float double real numeric decimal serial blob")}

	LangMarkdown = &LangDef{Name: "Markdown", markdown: true}
	LangPlain    = &LangDef{Name: "テキスト"}
)

// langFor picks the language from a file name.
func LangFor(path string) *LangDef {
	base := strings.ToLower(filepath.Base(path))
	switch base {
	case "makefile", "dockerfile", ".gitignore", ".env", ".bashrc", ".zshrc":
		return LangShell
	case "go.mod", "go.sum":
		return LangGo
	}
	switch strings.TrimPrefix(filepath.Ext(base), ".") {
	case "cpp", "cc", "cxx", "hpp", "hh", "hxx", "ino", "cu":
		return LangCpp
	case "c", "h":
		return LangC
	case "go":
		return LangGo
	case "py", "pyw", "pyi":
		return LangPy
	case "js", "mjs", "cjs", "jsx":
		return LangJS
	case "ts", "mts", "cts", "tsx":
		return LangTS
	case "cs", "csx":
		return LangCS
	case "java", "kt", "kts", "scala":
		return LangJava
	case "rs":
		return LangRust
	case "html", "htm", "vue", "svelte":
		return LangHTML
	case "xml", "svg", "xaml", "csproj", "sln", "props", "targets", "plist":
		return LangXML
	case "css", "scss", "sass", "less":
		return LangCSS
	case "json", "jsonc", "json5", "ipynb":
		return LangJSON
	case "yaml", "yml":
		return LangYAML
	case "toml", "ini", "cfg", "conf":
		return LangTOML
	case "sh", "bash", "zsh":
		return LangShell
	case "ps1", "psm1", "psd1":
		return LangPS
	case "bat", "cmd":
		return LangBat
	case "sql":
		return LangSQL
	case "md", "markdown":
		return LangMarkdown
	case "typ":
		return LangTypst
	}
	return LangPlain
}

// lexLang colours one line of a table-described language. st is the state
// the line starts in; the second result is the state the next line starts in.
func lexLang(L *LangDef, line []rune, st uint8, out []span) ([]span, uint8) {
	out = out[:0]
	n := len(line)
	push := func(s, e int, k tokKind) {
		if e > s {
			out = append(out, span{s, e, k})
		}
	}
	if L == LangPlain {
		push(0, n, tkIdent)
		return out, lsNormal
	}
	if L.markdown {
		return lexMarkdown(line, st, out)
	}
	if L.typst {
		return lexTypst(line, st, out)
	}
	has := func(i int, s string) bool {
		if s == "" || i+len([]rune(s)) > n {
			return false
		}
		rs := []rune(s)
		for k, r := range rs {
			c := line[i+k]
			if L.caseless {
				c, r = unicode.ToLower(c), unicode.ToLower(r)
			}
			if c != r {
				return false
			}
		}
		return true
	}
	// find returns the index just past s at or after i, or -1.
	find := func(i int, s string) int {
		for ; i < n; i++ {
			if has(i, s) {
				return i + len([]rune(s))
			}
		}
		return -1
	}
	// closeQuote returns the index just past the quote q that ends a string
	// started before i, or -1 when the line ends first.
	closeQuote := func(i int, q rune) int {
		for i < n {
			switch line[i] {
			case '\\':
				i += 2
				continue
			case q:
				return i + 1
			}
			i++
		}
		return -1
	}
	i := 0
	switch st {
	case lsBlock:
		if j := find(0, L.blockEnd); j >= 0 {
			push(0, j, tkComment)
			i = j
		} else {
			push(0, n, tkComment)
			return out, lsBlock
		}
	case lsTriple2, lsTriple1:
		q := `"""`
		if st == lsTriple1 {
			q = `'''`
		}
		if j := find(0, q); j >= 0 {
			push(0, j, tkString)
			i = j
		} else {
			push(0, n, tkString)
			return out, st
		}
	case lsMulti:
		if j := closeQuote(0, L.multiQuote); j >= 0 {
			push(0, j, tkString)
			i = j
		} else {
			push(0, n, tkString)
			return out, lsMulti
		}
	}
	// C# directives
	if L.preproc && i == 0 {
		k := 0
		for k < n && (line[k] == ' ' || line[k] == '\t') {
			k++
		}
		if k < n && line[k] == '#' {
			push(0, n, tkPreproc)
			return out, lsNormal
		}
	}
	inTag := false // markup: between '<' and '>'
	for i < n {
		r := line[i]
		switch {
		case r == ' ' || r == '\t':
			j := i
			for j < n && (line[j] == ' ' || line[j] == '\t') {
				j++
			}
			push(i, j, tkSpace)
			i = j
			continue
		case L.blockStart != "" && has(i, L.blockStart):
			if j := find(i+len([]rune(L.blockStart)), L.blockEnd); j >= 0 {
				push(i, j, tkComment)
				i = j
				continue
			}
			push(i, n, tkComment)
			return out, lsBlock
		}
		if lineComment(L, line, i, has) {
			push(i, n, tkComment)
			return out, lsNormal
		}
		switch {
		case L.triple && (has(i, `"""`) || has(i, `'''`)):
			q, s := `"""`, lsTriple2
			if line[i] == '\'' {
				q, s = `'''`, lsTriple1
			}
			if j := find(i+3, q); j >= 0 {
				push(i, j, tkString)
				i = j
				continue
			}
			push(i, n, tkString)
			return out, s
		case strings.ContainsRune(L.quotes, r):
			if j := closeQuote(i+1, r); j >= 0 {
				push(i, j, tkString)
				i = j
				continue
			}
			push(i, n, tkString)
			if r == L.multiQuote {
				return out, lsMulti
			}
			return out, lsNormal
		case L.markup && r == '<':
			j := i + 1
			if j < n && (line[j] == '/' || line[j] == '!' || line[j] == '?') {
				j++
			}
			push(i, j, tkPunct)
			k := j
			for k < n && (isIdent(line[k]) || line[k] == '-' || line[k] == ':' || line[k] == '.') {
				k++
			}
			push(j, k, tkKeyword)
			i = k
			inTag = true
			continue
		case L.markup && inTag && (r == '>' || r == '/' && i+1 < n && line[i+1] == '>'):
			j := i + 1
			if r == '/' {
				j++
			}
			push(i, j, tkPunct)
			i = j
			inTag = false
			continue
		case L.markup && !inTag:
			// text between tags
			j := i + 1
			for j < n && line[j] != '<' && !has(j, L.blockStart) {
				j++
			}
			push(i, j, tkIdent)
			i = j
			continue
		case L.markup && r == '&':
			j := i + 1
			for j < n && line[j] != ';' && line[j] != ' ' {
				j++
			}
			if j < n && line[j] == ';' {
				j++
			}
			push(i, j, tkNumber)
			i = j
			continue
		case L.decorators && r == '@' && i+1 < n && isIdentStart(line[i+1]):
			j := i + 1
			for j < n && (isIdent(line[j]) || line[j] == '.' || L.dashIdent && line[j] == '-') {
				j++
			}
			push(i, j, tkPreproc)
			i = j
			continue
		case L.dollarVars && r == '$' && i+1 < n && (isIdentStart(line[i+1]) || line[i+1] == '{' || line[i+1] == '(' || unicode.IsDigit(line[i+1])):
			j := i + 1
			if line[j] == '{' {
				for j < n && line[j] != '}' {
					j++
				}
				if j < n {
					j++
				}
			} else {
				for j < n && (isIdent(line[j]) || line[j] == ':') {
					j++
				}
			}
			push(i, j, tkType)
			i = j
			continue
		case L == LangCSS && r == '#' && i+1 < n && isHex(line[i+1]):
			j := i + 1
			for j < n && isIdent(line[j]) {
				j++
			}
			push(i, j, tkNumber)
			i = j
			continue
		case unicode.IsDigit(r) || r == '.' && i+1 < n && unicode.IsDigit(line[i+1]):
			if i > 0 && (isIdent(line[i-1]) || L.dashIdent && line[i-1] == '-' && i > 1 && isIdent(line[i-2])) {
				break // part of a name
			}
			j := i + 1
			for j < n && (isIdent(line[j]) || line[j] == '.' || line[j] == '_' ||
				(line[j] == '+' || line[j] == '-') && (line[j-1] == 'e' || line[j-1] == 'E') && !strings.HasPrefix(strings.ToLower(string(line[i:j])), "0x")) {
				j++
			}
			push(i, j, tkNumber)
			i = j
			continue
		case isIdentStart(r):
			j := i + 1
			for j < n && (isIdent(line[j]) || L.dashIdent && line[j] == '-' && j+1 < n && isIdent(line[j+1])) {
				j++
			}
			w := string(line[i:j])
			if L.caseless {
				w = strings.ToLower(w)
			}
			kind := tkIdent
			switch {
			case L.markup && inTag:
				kind = tkType // attribute
			case L.keywords[w]:
				kind = tkKeyword
			case L.types[w]:
				kind = tkType
			default:
				p := j
				for p < n && line[p] == ' ' {
					p++
				}
				if p < n && line[p] == '(' {
					kind = tkFunc
				} else if L == LangJSON || L == LangYAML || L == LangTOML || L == LangCSS {
					// keys: "name:" / name =
					q := j
					for q < n && line[q] == ' ' {
						q++
					}
					if q < n && (line[q] == ':' || line[q] == '=') {
						kind = tkFunc
					}
				}
			}
			push(i, j, kind)
			i = j
			continue
		}
		// punctuation (and digits inside names, handled above by break)
		j := i + 1
		for j < n && !isIdent(line[j]) && line[j] != ' ' && line[j] != '\t' && !strings.ContainsRune(L.quotes, line[j]) &&
			!(L.blockStart != "" && has(j, L.blockStart)) && !lineComment(L, line, j, has) &&
			!(L.markup && (line[j] == '<' || line[j] == '>')) && !(L.dollarVars && line[j] == '$') && !(L.decorators && line[j] == '@') {
			j++
		}
		if unicode.IsDigit(r) {
			j = i + 1
		}
		push(i, j, tkPunct)
		i = j
	}
	return out, lsNormal
}

func isHex(r rune) bool { return unicode.IsDigit(r) || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F' }

// lineComment reports whether a line comment starts at i.
func lineComment(L *LangDef, line []rune, i int, has func(int, string) bool) bool {
	for _, c := range L.lineComments {
		if !has(i, c) {
			continue
		}
		switch {
		case c == "#" && L == LangShell && i > 0 && line[i-1] != ' ' && line[i-1] != '\t':
			continue // ${#x}, a#b
		case c == "//" && L == LangCSS && i > 0 && line[i-1] == ':':
			continue // url(http://...)
		case c == "//" && L == LangJSON && i > 0 && line[i-1] == ':':
			continue
		case strings.HasSuffix(c, " ") && i > 0 && line[i-1] != ' ' && line[i-1] != '\t':
			continue // batch "rem" only as a word
		}
		return true
	}
	return false
}

// lexMarkdown: headings, code fences and spans, emphasis, links, lists.
func lexMarkdown(line []rune, st uint8, out []span) ([]span, uint8) {
	n := len(line)
	push := func(s, e int, k tokKind) {
		if e > s {
			out = append(out, span{s, e, k})
		}
	}
	trim := strings.TrimLeft(string(line), " \t")
	fence := strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~")
	if st == lsFence {
		push(0, n, tkString)
		if fence {
			return out, lsNormal
		}
		return out, lsFence
	}
	if fence {
		push(0, n, tkString)
		return out, lsFence
	}
	if strings.HasPrefix(trim, "#") {
		push(0, n, tkKeyword)
		return out, lsNormal
	}
	i := 0
	for i < n && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	push(0, i, tkSpace)
	if i < n && (line[i] == '>' || (line[i] == '-' || line[i] == '*' || line[i] == '+') && i+1 < n && line[i+1] == ' ') {
		push(i, i+1, tkPunct)
		i++
	} else {
		j := i
		for j < n && unicode.IsDigit(line[j]) {
			j++
		}
		if j > i && j < n && (line[j] == '.' || line[j] == ')') {
			push(i, j+1, tkPunct)
			i = j + 1
		}
	}
	for i < n {
		r := line[i]
		switch {
		case r == '`':
			j := i + 1
			for j < n && line[j] != '`' {
				j++
			}
			if j < n {
				j++
			}
			push(i, j, tkString)
			i = j
		case (r == '*' || r == '_') && i+1 < n && line[i+1] == r:
			j := i + 2
			for j+1 < n && !(line[j] == r && line[j+1] == r) {
				j++
			}
			j = min(j+2, n)
			push(i, j, tkType)
			i = j
		case r == '[':
			j := i + 1
			for j < n && line[j] != ']' {
				j++
			}
			if j+1 < n && line[j+1] == '(' {
				k := j + 1
				for k < n && line[k] != ')' {
					k++
				}
				k = min(k+1, n)
				push(i, j+1, tkFunc)
				push(j+1, k, tkComment)
				i = k
			} else {
				push(i, i+1, tkIdent)
				i++
			}
		default:
			j := i + 1
			for j < n && line[j] != '`' && line[j] != '[' && !((line[j] == '*' || line[j] == '_') && j+1 < n && line[j+1] == line[j]) {
				j++
			}
			push(i, j, tkIdent)
			i = j
		}
	}
	return out, lsNormal
}

// ID is the language's short name, as snippets name it (core.Snippet.Lang).
func (L *LangDef) ID() string {
	switch L {
	case LangCpp:
		return "cpp"
	case LangCS:
		return "csharp"
	case LangPlain:
		return "plain"
	}
	return strings.ToLower(L.Name)
}
