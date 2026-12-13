package sense

import (
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"
)

// ---------------------------------------------------------------- adding an import
//
// FixImport works out the line that makes a name work when it is used
// without being imported (std::vector without <vector>, Scanner without
// java.util.Scanner, deque without "from collections import deque") and
// where in the file it goes. The names come from small tables of the
// standard library, kept as text and read when first asked for.

// ImportFix is a line to put in a file.
type ImportFix struct {
	Text string // what to insert: one or more whole lines, newline included
	At   int    // the rune offset to insert it at (the start of a line, or the end)
	Desc string // the line as a person would say it: #include <vector>
}

// FixImport tells what to add to src so that name works, or false when the
// name needs nothing: it is not a library name we know, or its import is
// already there. lang is the editor's language name. qual is what stands
// before the name ("std::" in C++); a name after "." or any other "::" is a
// member, which never needs an import of its own.
func FixImport(lang string, src []rune, name, qual string) (ImportFix, bool) {
	return fixImport(lang, string(src), name, qual)
}

func fixImport(lang, s, name, qual string) (ImportFix, bool) {
	if name == "" {
		return ImportFix{}, false
	}
	switch lang {
	case "C++", "C":
		return fixC(lang, s, name, qual)
	}
	if qual != "" {
		return ImportFix{}, false
	}
	switch lang {
	case "Python":
		return fixPython(s, name)
	case "Java":
		return fixJava(s, name)
	case "Go":
		return fixGo(s, name)
	case "Rust":
		return fixRust(s, name)
	case "C#":
		return fixCS(s, name)
	case "JavaScript", "TypeScript":
		return fixJS(lang, s, name)
	}
	return ImportFix{}, false
}

// ImportItems lists the library names that start with prefix and need an
// import in this file, to be offered while typing: accepting one brings the
// import along. Names already imported or declared are left out.
func ImportItems(lang string, src []rune, prefix string) []Item {
	if len(prefix) < 2 {
		return nil
	}
	var names []string
	var kind SymKind
	var detail func(string) string
	switch lang {
	case "Python":
		names, kind = pyAll(), KModule
		detail = func(n string) string { return pyLine(n) }
	case "Go":
		names, kind = goNames(), KModule
		detail = func(n string) string { return "import \"" + goPkgs()[n] + "\"" }
	case "JavaScript", "TypeScript":
		names, kind = jsNames(), KModule
		detail = func(n string) string { return "import " + n }
	default:
		return nil
	}
	text := string(src)
	var out []Item
	lp := strings.ToLower(prefix)
	for _, n := range names {
		if len(out) >= 6 {
			break
		}
		if !strings.HasPrefix(strings.ToLower(n), lp) || n == prefix {
			continue
		}
		if _, ok := fixImport(lang, text, n, ""); !ok {
			continue
		}
		out = append(out, Item{Label: n, Detail: detail(n), Kind: kind})
	}
	return out
}

// ---------------------------------------------------------------- tables

// table reads "key: name name ..." lines into name -> key.
func table(text string) map[string]string {
	m := map[string]string{}
	for _, ln := range strings.Split(text, "\n") {
		i := strings.Index(ln, ": ") // "std::cmp: Reverse": the key may hold ::
		if i < 0 {
			continue
		}
		key, names := ln[:i], ln[i+2:]
		key = strings.TrimSpace(key)
		for _, n := range strings.Fields(names) {
			m[n] = key
		}
	}
	return m
}

func lazy(text string) func() map[string]string {
	var once sync.Once
	var m map[string]string
	return func() map[string]string {
		once.Do(func() { m = table(text) })
		return m
	}
}

// the names under std:: and the header that has each
var cppStd = lazy(`vector: vector
string: string basic_string getline to_string stoi stol stoll stoul stoull stof stod stold wstring u16string u32string
iostream: cin cout cerr clog endl ends flush ostream istream ios wcout wcin
iomanip: setw setprecision setfill setbase put_time get_time
sstream: stringstream istringstream ostringstream
fstream: ifstream ofstream fstream
map: map multimap
set: set multiset
unordered_map: unordered_map unordered_multimap
unordered_set: unordered_set unordered_multiset
queue: queue priority_queue
stack: stack
deque: deque
list: list
forward_list: forward_list
array: array
bitset: bitset
tuple: tuple make_tuple tie tuple_size tuple_element forward_as_tuple apply ignore tuple_cat
utility: pair make_pair move forward exchange declval index_sequence make_index_sequence
algorithm: sort stable_sort partial_sort nth_element reverse unique lower_bound upper_bound binary_search equal_range max min minmax max_element min_element minmax_element find find_if find_if_not count count_if for_each copy copy_if fill fill_n replace replace_if remove remove_if next_permutation prev_permutation rotate shuffle merge inplace_merge set_union set_intersection set_difference set_symmetric_difference includes all_of any_of none_of adjacent_find is_sorted is_sorted_until lexicographical_compare equal mismatch swap_ranges transform generate generate_n partition stable_partition clamp reverse_copy rotate_copy unique_copy search search_n push_heap pop_heap make_heap sort_heap is_heap remove_copy is_permutation sample iter_swap swap
numeric: accumulate iota partial_sum adjacent_difference inner_product gcd lcm reduce transform_reduce exclusive_scan inclusive_scan midpoint
cmath: fabs hypot cbrt isnan isinf lround llround
cstdlib: abs
chrono: chrono
random: mt19937 mt19937_64 random_device uniform_int_distribution uniform_real_distribution normal_distribution default_random_engine bernoulli_distribution seed_seq discrete_distribution
functional: function bind greater less plus minus multiplies divides equal_to not_equal_to hash ref cref less_equal greater_equal reference_wrapper mem_fn invoke negate bit_and bit_or bit_xor modulus logical_and logical_or logical_not
limits: numeric_limits
iterator: back_inserter front_inserter inserter distance advance next prev istream_iterator ostream_iterator make_move_iterator reverse_iterator istreambuf_iterator
memory: unique_ptr shared_ptr make_unique make_shared weak_ptr allocator addressof enable_shared_from_this
optional: optional nullopt make_optional nullopt_t
variant: variant visit get_if holds_alternative monostate
any: any any_cast
string_view: string_view wstring_view
span: span
bit: popcount countl_zero countr_zero bit_width rotl rotr has_single_bit bit_ceil bit_floor
complex: complex
numbers: numbers
ranges: ranges
type_traits: is_same enable_if is_integral decay remove_reference conditional is_floating_point make_unsigned make_signed is_base_of remove_cv integral_constant true_type false_type void_t invoke_result is_arithmetic
exception: exception
stdexcept: runtime_error logic_error out_of_range invalid_argument domain_error overflow_error length_error range_error
thread: thread this_thread
mutex: mutex lock_guard unique_lock scoped_lock recursive_mutex
atomic: atomic
condition_variable: condition_variable
future: future async promise
regex: regex smatch regex_match regex_search regex_replace sregex_iterator cmatch
valarray: valarray
cstddef: nullptr_t byte ptrdiff_t max_align_t
cstdint: int8_t int16_t int32_t int64_t uint8_t uint16_t uint32_t uint64_t intmax_t uintmax_t uintptr_t intptr_t
cstdio: FILE
cstring: strlen`)

// C library names that work without std:: too, and the C++ header of each
var cppBare = lazy(`cstdio: printf scanf puts putchar getchar fprintf sprintf snprintf fopen fclose fgets fputs sscanf fscanf fflush perror FILE stdin stdout stderr EOF fread fwrite fseek ftell rewind remove rename vprintf
cstdlib: exit atoi atol atoll malloc calloc realloc free rand srand qsort abort strtol strtoll strtoul strtod getenv system bsearch labs llabs div ldiv EXIT_SUCCESS EXIT_FAILURE RAND_MAX
cstring: memset memcpy memmove memcmp memchr strlen strcpy strncpy strcmp strncmp strcat strncat strchr strrchr strstr strtok strerror
cmath: sqrt pow fabs floor ceil round trunc sin cos tan asin acos atan atan2 sinh cosh tanh exp log log2 log10 hypot cbrt fmod isnan isinf lround llround M_PI expm1 log1p
cctype: isdigit isalpha isalnum isspace isupper islower ispunct isxdigit toupper tolower
climits: INT_MAX INT_MIN UINT_MAX LONG_MAX LONG_MIN LLONG_MAX LLONG_MIN ULLONG_MAX ULONG_MAX SHRT_MAX SHRT_MIN CHAR_BIT CHAR_MAX CHAR_MIN
cfloat: DBL_MAX DBL_MIN DBL_EPSILON FLT_MAX FLT_MIN FLT_EPSILON LDBL_MAX LDBL_MIN LDBL_EPSILON
cassert: assert
ctime: clock time clock_t CLOCKS_PER_SEC difftime localtime strftime time_t gmtime mktime
cstddef: size_t NULL offsetof
cstdarg: va_list va_start va_end va_arg`)

// the same names as C headers, for a .c file: the name of a header is the
// C++ one without its c, plus .h
func cHeaderOf(cpp string) string { return strings.TrimPrefix(cpp, "c") + ".h" }

var (
	usingStdRe = regexp.MustCompile(`(?m)^\s*using\s+namespace\s+std\s*;`)
	includeRe  = regexp.MustCompile(`^\s*#\s*include\b`)
)

func fixC(lang, s, name, qual string) (ImportFix, bool) {
	hdr := ""
	switch {
	case lang == "C":
		if qual != "" {
			return ImportFix{}, false
		}
		if h := cppBare()[name]; h != "" {
			hdr = cHeaderOf(h)
		}
	case qual != "" && qual != "std::":
		return ImportFix{}, false
	case cppBare()[name] != "":
		hdr = cppBare()[name]
	case cppStd()[name] != "" && (qual == "std::" || usingStdRe.MatchString(s)):
		hdr = cppStd()[name]
	}
	if hdr == "" {
		return ImportFix{}, false
	}
	// already there: the header itself, its C twin, or the catch-all one
	alts := []string{regexp.QuoteMeta(hdr), `bits/stdc\+\+\.h`}
	if lang != "C" && strings.HasPrefix(hdr, "c") {
		alts = append(alts, regexp.QuoteMeta(cHeaderOf(hdr)))
	}
	if regexp.MustCompile(`(?m)^\s*#\s*include\s*[<"](?:` + strings.Join(alts, "|") + `)[>"]`).MatchString(s) {
		return ImportFix{}, false
	}
	line := "#include <" + hdr + ">"
	lines := splitLines(s)
	if last := lastLine(lines, func(t string) bool { return includeRe.MatchString(t) }); last >= 0 {
		return after(s, lines, last, line), true
	}
	guard := false // "#define X" right after "#ifndef X" is part of an include guard
	return atTop(s, lines, line, func(t string) bool {
		t = strings.TrimSpace(t)
		switch {
		case strings.HasPrefix(t, "#pragma"), strings.HasPrefix(t, "//"):
			return true
		case strings.HasPrefix(t, "#ifndef"):
			guard = true
			return true
		case guard && strings.HasPrefix(t, "#define"):
			guard = false
			return true
		}
		return false
	}), true
}

// ---------------------------------------------------------------- Python

// modules of the standard library (and the usual numeric ones) that
// "import name" brings in
var pyModules = lazy(`mod: sys os math itertools collections heapq bisect functools re random string time datetime json copy operator fractions decimal statistics typing dataclasses enum pathlib subprocess threading queue array io textwrap abc contextlib argparse logging pickle struct hashlib csv glob shutil tempfile traceback warnings numbers cmath gc inspect platform secrets uuid zlib base64 atexit unittest itertools concurrent multiprocessing socket sqlite3 urllib http email xml html ctypes ast dis locale codecs calendar zipfile tarfile gzip bz2 lzma configparser getpass signal select selectors weakref types pprint reprlib graphlib`)

// aliased imports: the name the code uses -> the whole statement
var pyAlias = map[string]string{
	"np":  "import numpy as np",
	"pd":  "import pandas as pd",
	"plt": "import matplotlib.pyplot as plt",
	"sp":  "import scipy as sp",
	"nx":  "import networkx as nx",
}

// "from X import name"
var pyFrom = lazy(`collections: deque defaultdict Counter OrderedDict namedtuple ChainMap
heapq: heappush heappop heapify heappushpop heapreplace nlargest nsmallest
bisect: bisect_left bisect_right insort insort_left insort_right
functools: lru_cache cache reduce partial cmp_to_key wraps total_ordering cached_property
itertools: accumulate permutations combinations product groupby chain cycle islice zip_longest combinations_with_replacement starmap takewhile dropwhile compress tee pairwise
math: gcd lcm sqrt floor ceil comb perm factorial isqrt
fractions: Fraction
decimal: Decimal
typing: List Dict Set Tuple Optional Union Any Callable Iterable Iterator Sequence Deque
dataclasses: dataclass
enum: Enum IntEnum
pathlib: Path
datetime: timedelta
random: randint randrange shuffle`)

func pyAll() []string {
	var out []string
	for n := range pyModules() {
		out = append(out, n)
	}
	for n := range pyFrom() {
		out = append(out, n)
	}
	for n := range pyAlias {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func pyLine(name string) string {
	if l, ok := pyAlias[name]; ok {
		return l
	}
	if _, ok := pyModules()[name]; ok {
		return "import " + name
	}
	return "from " + pyFrom()[name] + " import " + name
}

var pyImportStart = regexp.MustCompile(`^(import|from)\s`)

func fixPython(s, name string) (ImportFix, bool) {
	_, mod := pyModules()[name]
	_, alias := pyAlias[name]
	_, from := pyFrom()[name]
	if !mod && !alias && !from {
		return ImportFix{}, false
	}
	lines := splitLines(s)
	imported := importedText(lines, pyImportStart, pyStmtEnd)
	if wordIn(imported, name) {
		return ImportFix{}, false
	}
	if declared(s, name) {
		return ImportFix{}, false
	}
	line := pyLine(name)
	if last := lastLine(lines, func(t string) bool { return pyImportStart.MatchString(t) }); last >= 0 {
		return after(s, lines, pyStmtEnd(lines, last), line), true
	}
	// after the first comments and the docstring
	i := 0
	for i < len(lines) && (strings.HasPrefix(lines[i].text, "#") || strings.TrimSpace(lines[i].text) == "") {
		i++
	}
	if i < len(lines) {
		t := strings.TrimSpace(lines[i].text)
		for _, q := range []string{`"""`, `'''`} {
			if strings.HasPrefix(t, q) {
				end := i
				if !(len(t) >= 6 && strings.HasSuffix(t, q)) {
					for end++; end < len(lines) && !strings.Contains(lines[end].text, q); end++ {
					}
				}
				if end < len(lines) {
					return after(s, lines, end, "\n"+line), true
				}
			}
		}
	}
	return atTop(s, lines, line, func(t string) bool { return strings.HasPrefix(t, "#") }), true
}

// pyStmtEnd is the last line of the import statement that starts at line i:
// a "from x import (" goes on to the closing parenthesis.
func pyStmtEnd(lines []lineInfo, i int) int {
	open := strings.Count(lines[i].text, "(") - strings.Count(lines[i].text, ")")
	for open > 0 && i+1 < len(lines) {
		i++
		open += strings.Count(lines[i].text, "(") - strings.Count(lines[i].text, ")")
	}
	return i
}

// ---------------------------------------------------------------- Java

var javaTypes = lazy(`java.util: ArrayList LinkedList List Map HashMap TreeMap LinkedHashMap Set HashSet TreeSet LinkedHashSet Queue Deque ArrayDeque PriorityQueue Stack Vector Arrays Collections Scanner Random Iterator Optional Objects StringTokenizer BitSet Comparator Collection NavigableMap NavigableSet SortedMap SortedSet Locale UUID Date Calendar StringJoiner OptionalInt OptionalLong OptionalDouble IntSummaryStatistics EnumMap EnumSet Properties ListIterator
java.io: BufferedReader InputStreamReader PrintWriter BufferedWriter OutputStreamWriter IOException InputStream OutputStream PrintStream File FileReader FileWriter StreamTokenizer DataInputStream BufferedInputStream BufferedOutputStream ByteArrayInputStream ByteArrayOutputStream UncheckedIOException Serializable Closeable FileNotFoundException
java.math: BigInteger BigDecimal RoundingMode MathContext
java.util.stream: Stream IntStream LongStream DoubleStream Collectors
java.util.function: Function BiFunction Supplier Consumer Predicate BiConsumer UnaryOperator BinaryOperator IntFunction IntPredicate IntUnaryOperator IntBinaryOperator ToIntFunction ToLongFunction ToDoubleFunction BiPredicate LongFunction
java.nio.file: Files Paths Path
java.nio.charset: StandardCharsets Charset
java.time: LocalDate LocalDateTime LocalTime Duration Instant
java.util.concurrent: ConcurrentHashMap ExecutorService Executors Future TimeUnit CompletableFuture CountDownLatch ThreadLocalRandom
java.util.concurrent.atomic: AtomicInteger AtomicLong AtomicBoolean
java.text: DecimalFormat SimpleDateFormat
java.util.regex: Pattern Matcher`)

var javaImportRe = regexp.MustCompile(`^\s*import\s`)

func fixJava(s, name string) (ImportFix, bool) {
	pkg := javaTypes()[name]
	if pkg == "" {
		return ImportFix{}, false
	}
	lines := splitLines(s)
	imported := importedText(lines, javaImportRe, nil)
	if regexp.MustCompile(`import\s+(static\s+)?` + regexp.QuoteMeta(pkg) + `\.(` + name + `|\*)\s*;`).MatchString(imported) {
		return ImportFix{}, false
	}
	if declared(s, name) {
		return ImportFix{}, false
	}
	line := "import " + pkg + "." + name + ";"
	if last := lastLine(lines, func(t string) bool { return javaImportRe.MatchString(t) }); last >= 0 {
		return after(s, lines, last, line), true
	}
	if pk := lastLine(lines, func(t string) bool { return strings.HasPrefix(strings.TrimSpace(t), "package ") }); pk >= 0 {
		return after(s, lines, pk, "\n"+line), true
	}
	return atTop(s, lines, line, commentOnly()), true
}

// ---------------------------------------------------------------- Go

// import paths of the standard library; the name is the last element
var goPaths = []string{"fmt", "os", "bufio", "strings", "strconv", "sort", "math", "bytes", "errors", "io", "time", "unicode", "regexp",
	"sync", "math/rand", "unicode/utf8", "math/bits", "math/big", "container/heap", "container/list", "container/ring", "slices", "maps", "cmp",
	"sync/atomic", "encoding/json", "path/filepath", "path", "reflect", "runtime", "context", "log", "flag", "os/exec", "net/http", "net/url",
	"encoding/binary", "encoding/hex", "encoding/base64", "encoding/csv", "text/template", "html", "io/ioutil", "testing", "unsafe", "iter",
	"hash/fnv", "crypto/sha256", "crypto/md5", "math/cmplx", "bufio"}

var goOnce sync.Once
var goByName map[string]string
var goSorted []string

func goPkgs() map[string]string {
	goOnce.Do(func() {
		goByName = map[string]string{}
		for _, p := range goPaths {
			n := p[strings.LastIndex(p, "/")+1:]
			goByName[n] = p
		}
		for n := range goByName {
			goSorted = append(goSorted, n)
		}
		sort.Strings(goSorted)
	})
	return goByName
}

func goNames() []string { goPkgs(); return goSorted }

func fixGo(s, name string) (ImportFix, bool) {
	path := goPkgs()[name]
	if path == "" {
		return ImportFix{}, false
	}
	lines := splitLines(s)
	has := regexp.MustCompile(`^\s*(?:import\s+)?(?:[\w.]+\s+)?"` + regexp.QuoteMeta(path) + `"`)
	for _, l := range lines {
		if has.MatchString(l.text) {
			return ImportFix{}, false
		}
	}
	if declared(s, name) {
		return ImportFix{}, false
	}
	// a name the code declares or takes as a parameter would hide the package
	if regexp.MustCompile(`\b` + name + `\s*(:=|,\s*\w+\s*:=)`).MatchString(s) {
		return ImportFix{}, false
	}
	// into the first import ( ... ) block
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l.text), "import (") {
			for j := i + 1; j < len(lines); j++ {
				if strings.TrimSpace(lines[j].text) == ")" {
					return ImportFix{Text: "\t\"" + path + "\"\n", At: runeOff(s, lines[j].start), Desc: "import \"" + path + "\""}, true
				}
			}
		}
	}
	line := "import \"" + path + "\""
	if last := lastLine(lines, func(t string) bool { return strings.HasPrefix(t, "import ") }); last >= 0 {
		return after(s, lines, last, line), true
	}
	if pk := lastLine(lines, func(t string) bool { return strings.HasPrefix(t, "package ") }); pk >= 0 {
		return after(s, lines, pk, "\n"+line), true
	}
	return atTop(s, lines, line, commentOnly()), true
}

// ---------------------------------------------------------------- Rust

var rustTypes = lazy(`std::collections: HashMap HashSet BTreeMap BTreeSet BinaryHeap VecDeque LinkedList
std::cmp: Reverse Ordering
std::io: Read Write BufRead BufReader BufWriter
std::rc: Rc
std::cell: RefCell Cell
std::sync: Arc Mutex RwLock
std::str: FromStr
std::fmt: Display
std::time: Instant Duration
std::num: Wrapping
std::marker: PhantomData
std::ops: Add Sub Mul Div Neg Index IndexMut AddAssign SubAssign MulAssign
std::iter: FromIterator Peekable`)

var rustUseRe = regexp.MustCompile(`^use\s`)

func fixRust(s, name string) (ImportFix, bool) {
	path := rustTypes()[name]
	if path == "" {
		return ImportFix{}, false
	}
	lines := splitLines(s)
	imported := importedText(lines, rustUseRe, rustStmtEnd)
	if wordIn(imported, name) || strings.Contains(imported, path+"::*") {
		return ImportFix{}, false
	}
	if declared(s, name) {
		return ImportFix{}, false
	}
	line := "use " + path + "::" + name + ";"
	if last := lastLine(lines, func(t string) bool { return rustUseRe.MatchString(t) }); last >= 0 {
		return after(s, lines, rustStmtEnd(lines, last), line), true
	}
	return atTop(s, lines, line, func(t string) bool {
		t = strings.TrimSpace(t)
		return strings.HasPrefix(t, "//") || strings.HasPrefix(t, "#![")
	}), true
}

// rustStmtEnd is the line where the "use" that starts at line i ends.
func rustStmtEnd(lines []lineInfo, i int) int {
	for i+1 < len(lines) && !strings.Contains(lines[i].text, ";") {
		i++
	}
	return i
}

// ---------------------------------------------------------------- C#

var csTypes = lazy(`System: Console Math Convert Array Random DateTime TimeSpan Func Action Tuple StringComparison Exception ArgumentException InvalidOperationException Environment Guid BitConverter Lazy Buffer
System.Collections.Generic: List Dictionary HashSet Queue Stack SortedSet SortedDictionary LinkedList KeyValuePair IEnumerable IComparer IEqualityComparer PriorityQueue
System.Collections: ArrayList Hashtable
System.Text: StringBuilder Encoding
System.Text.RegularExpressions: Regex
System.Diagnostics: Stopwatch Debug
System.Numerics: BigInteger Complex
System.IO: File Path Directory StreamReader StreamWriter TextReader TextWriter MemoryStream Stream
System.Linq: Enumerable
System.Threading: Thread Interlocked Monitor
System.Threading.Tasks: Task Parallel
System.Globalization: CultureInfo`)

var csUsingRe = regexp.MustCompile(`^using\s+(static\s+)?[\w.=\s]+;`)

func fixCS(s, name string) (ImportFix, bool) {
	ns := csTypes()[name]
	if ns == "" {
		return ImportFix{}, false
	}
	lines := splitLines(s)
	imported := importedText(lines, csUsingRe, nil)
	if regexp.MustCompile(`using\s+` + regexp.QuoteMeta(ns) + `\s*;`).MatchString(imported) {
		return ImportFix{}, false
	}
	if declared(s, name) {
		return ImportFix{}, false
	}
	line := "using " + ns + ";"
	if last := lastLine(lines, func(t string) bool { return csUsingRe.MatchString(t) }); last >= 0 {
		return after(s, lines, last, line), true
	}
	return atTop(s, lines, line, func(t string) bool {
		t = strings.TrimSpace(t)
		return strings.HasPrefix(t, "//") || strings.HasPrefix(t, "#nullable") || strings.HasPrefix(t, "#pragma")
	}), true
}

// ---------------------------------------------------------------- JS / TS

var jsModules = []string{"fs", "path", "readline", "os", "util", "assert", "crypto", "child_process", "events", "stream", "url", "http", "https", "zlib", "buffer", "worker_threads"}

func jsNames() []string { return jsModules }

func fixJS(lang, s, name string) (ImportFix, bool) {
	ok := false
	for _, m := range jsModules {
		if m == name {
			ok = true
			break
		}
	}
	if !ok {
		return ImportFix{}, false
	}
	q := regexp.QuoteMeta(name)
	if regexp.MustCompile(`(?:from\s*|require\s*\(\s*|import\s*)["'](?:node:)?` + q + `["']`).MatchString(s) {
		return ImportFix{}, false
	}
	if declared(s, name) || regexp.MustCompile(`\b(?:const|let|var)\s+`+q+`\b`).MatchString(s) {
		return ImportFix{}, false
	}
	lines := splitLines(s)
	importRe := regexp.MustCompile(`^import\s`)
	requireRe := regexp.MustCompile(`^(?:const|let|var)\s+[\w{}\s,:]+=\s*require\(`)
	esm := lang == "TypeScript" || lastLine(lines, func(t string) bool { return importRe.MatchString(t) }) >= 0
	if requireRe.MatchString(s) || strings.Contains(s, "require(") {
		esm = false
	}
	line := `const ` + name + ` = require("` + name + `");`
	if esm {
		line = `import ` + name + ` from "` + name + `";`
	}
	if last := lastLine(lines, func(t string) bool { return importRe.MatchString(t) || requireRe.MatchString(t) }); last >= 0 {
		return after(s, lines, last, line), true
	}
	return atTop(s, lines, line, func(t string) bool {
		t = strings.TrimSpace(t)
		return strings.HasPrefix(t, "//") || strings.HasPrefix(t, "#!") || t == `"use strict";` || t == `'use strict';`
	}), true
}

// ---------------------------------------------------------------- helpers

type lineInfo struct {
	start int    // byte offset of the line in the text
	text  string // without the newline (and any CR)
}

func splitLines(s string) []lineInfo {
	var out []lineInfo
	for i := 0; i < len(s); {
		j := strings.IndexByte(s[i:], '\n')
		end := len(s)
		next := len(s)
		if j >= 0 {
			end, next = i+j, i+j+1
		}
		out = append(out, lineInfo{i, strings.TrimSuffix(s[i:end], "\r")})
		i = next
	}
	return out
}

func runeOff(s string, b int) int { return utf8.RuneCountInString(s[:b]) }

// lastLine is the index of the last line the test accepts, or -1.
func lastLine(lines []lineInfo, is func(string) bool) int {
	for i := len(lines) - 1; i >= 0; i-- {
		if is(lines[i].text) {
			return i
		}
	}
	return -1
}

// after puts text on a line of its own after line i (a text that begins with
// a newline leaves a blank line before it).
func after(s string, lines []lineInfo, i int, text string) ImportFix {
	desc := strings.TrimSpace(text)
	if i+1 < len(lines) {
		return ImportFix{Text: text + "\n", At: runeOff(s, lines[i+1].start), Desc: desc}
	}
	nl := "\n"
	if strings.HasSuffix(s, "\n") {
		nl = ""
	}
	return ImportFix{Text: nl + text + "\n", At: utf8.RuneCountInString(s), Desc: desc}
}

// atTop puts the line before the first line that is not a blank, a comment
// or something skip accepts; when code follows directly, a blank line comes
// after it.
func atTop(s string, lines []lineInfo, text string, skip func(string) bool) ImportFix {
	i := 0
	inBlock := false
	for ; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i].text)
		switch {
		case inBlock:
			inBlock = !strings.Contains(t, "*/")
		case strings.HasPrefix(t, "/*"):
			inBlock = !strings.Contains(t, "*/")
		case t == "" || skip(lines[i].text):
		default:
			goto found
		}
	}
found:
	// keep a blank line between what was skipped and the new line only if there was one
	at := len(s)
	if i < len(lines) {
		at = lines[i].start
	}
	out := text + "\n"
	if i < len(lines) && strings.TrimSpace(lines[i].text) != "" {
		out += "\n"
	}
	if i >= len(lines) && len(s) > 0 && !strings.HasSuffix(s, "\n") {
		out = "\n" + out
	}
	return ImportFix{Text: out, At: runeOff(s, at), Desc: text}
}

// commentOnly skips // and # comments at the top of a file.
func commentOnly() func(string) bool {
	return func(t string) bool {
		t = strings.TrimSpace(t)
		return strings.HasPrefix(t, "//") || strings.HasPrefix(t, "#")
	}
}

// importedText is the text of all the import statements in the file, to look
// a name up in. end gives the last line of a statement that runs over lines.
func importedText(lines []lineInfo, start *regexp.Regexp, end func([]lineInfo, int) int) string {
	var b strings.Builder
	for i := 0; i < len(lines); i++ {
		if !start.MatchString(lines[i].text) {
			continue
		}
		j := i
		if end != nil {
			j = end(lines, i)
		}
		for ; i <= j; i++ {
			b.WriteString(lines[i].text)
			b.WriteByte('\n')
		}
		i = j
	}
	return b.String()
}

func wordIn(text, w string) bool {
	return regexp.MustCompile(`\b` + regexp.QuoteMeta(w) + `\b`).MatchString(text)
}

// declared tells whether the file defines the name itself.
func declared(s, name string) bool {
	return regexp.MustCompile(`(?m)\b(?:class|struct|enum|interface|trait|type|record|def|func|fn)\s+` + regexp.QuoteMeta(name) + `\b|^\s*` + regexp.QuoteMeta(name) + `\s*=[^=]`).MatchString(s)
}
