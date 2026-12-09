package sense

import (
	"strings"
	"sync"
)

// ---------------------------------------------------------------- the dictionary
//
// The standard library's names, read from dictText the first time a file
// of the language is analysed. Sections:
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
}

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

var (
	dictOnce sync.Once
	sections map[string]*section
)

func loadDict() {
	sections = map[string]*section{}
	var cur *section
	inType := false
	for _, line := range strings.Split(dictText, "\n") {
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
			sections[name] = cur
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

func sec(name string) *section {
	dictOnce.Do(loadDict)
	return sections[name]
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
	for name != "" && len(out) < 4 {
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

const dictText = `
@py builtins
abs(x); aiter(async_iterable); all(iterable) -> bool; anext(async_iterator); any(iterable) -> bool; ascii(object) -> str
bin(x) -> str; ^bool(x=False); breakpoint(); ^bytearray(source=b''); ^bytes(source=b''); callable(object) -> bool; chr(i) -> str
^classmethod(function); compile(source, filename, mode); ^complex(real=0, imag=0); delattr(object, name); ^dict(**kwargs); dir(object)
divmod(a, b) -> tuple; enumerate(iterable, start=0); eval(expression); exec(source); filter(function, iterable); ^float(x=0.0)
format(value, format_spec='') -> str; ^frozenset(iterable=()); getattr(object, name, default); globals() -> dict; hasattr(object, name) -> bool
hash(object) -> int; help(object); hex(x) -> str; id(object) -> int; input(prompt='') -> str; ^int(x=0, base=10); isinstance(object, classinfo) -> bool
issubclass(cls, classinfo) -> bool; iter(object); len(s) -> int; ^list(iterable=()); locals() -> dict; map(function, iterable, *iterables)
max(iterable, *, key=None, default); ^memoryview(object); min(iterable, *, key=None, default); next(iterator, default); ^object(); oct(x) -> str
open(file, mode='r', encoding=None) -> file; ord(c) -> int; pow(base, exp, mod=None); print(*objects, sep=' ', end='\n', file=None, flush=False)
^property(fget=None, fset=None); ^range(start, stop, step=1); repr(object) -> str; reversed(seq); round(number, ndigits=None); ^set(iterable=())
setattr(object, name, value); ^slice(start, stop, step); sorted(iterable, *, key=None, reverse=False) -> list; ^staticmethod(function)
^str(object=''); sum(iterable, start=0); super(); ^tuple(iterable=()); ^type(object); vars(object) -> dict; zip(*iterables, strict=False); __import__(name)
exit(code=None); quit(code=None); copyright; credits; license; Ellipsis; NotImplemented
__name__: str; __file__: str; __doc__: str; __builtins__; __spec__; __loader__; __package__; __debug__; __annotations__; __path__; __class__
^BaseException; ^Exception; ^ArithmeticError; ^AssertionError; ^AttributeError; ^BlockingIOError; ^BrokenPipeError; ^BufferError
^ChildProcessError; ^ConnectionError; ^ConnectionAbortedError; ^ConnectionRefusedError; ^ConnectionResetError; ^EOFError; ^EnvironmentError
^FileExistsError; ^FileNotFoundError; ^FloatingPointError; ^GeneratorExit; ^ImportError; ^IndentationError; ^IndexError; ^InterruptedError
^IOError; ^IsADirectoryError; ^KeyError; ^KeyboardInterrupt; ^LookupError; ^MemoryError; ^ModuleNotFoundError; ^NameError; ^NotADirectoryError
^NotImplementedError; ^OSError; ^OverflowError; ^PermissionError; ^ProcessLookupError; ^RecursionError; ^ReferenceError; ^RuntimeError
^StopAsyncIteration; ^StopIteration; ^SyntaxError; ^SystemError; ^SystemExit; ^TabError; ^TimeoutError; ^TypeError; ^UnboundLocalError
^UnicodeDecodeError; ^UnicodeEncodeError; ^UnicodeError; ^UnicodeTranslateError; ^ValueError; ^ZeroDivisionError; ^ExceptionGroup
^BaseExceptionGroup; ^Warning; ^UserWarning; ^DeprecationWarning; ^PendingDeprecationWarning; ^SyntaxWarning; ^RuntimeWarning
^FutureWarning; ^ImportWarning; ^UnicodeWarning; ^BytesWarning; ^ResourceWarning; ^EncodingWarning

@py type list
append(x); extend(iterable); insert(i, x); remove(x); pop(i=-1); clear(); index(x, start=0) -> int; count(x) -> int
sort(*, key=None, reverse=False); reverse(); copy() -> list
@py type tuple
count(x) -> int; index(x) -> int
@py type dict
keys(); values(); items(); get(key, default=None); setdefault(key, default=None); pop(key, default); popitem() -> tuple
update(other); clear(); copy() -> dict; fromkeys(iterable, value=None) -> dict
@py type set
add(elem); remove(elem); discard(elem); pop(); clear(); copy() -> set; union(*others) -> set; intersection(*others) -> set
difference(*others) -> set; symmetric_difference(other) -> set; update(*others); intersection_update(*others); difference_update(*others)
issubset(other) -> bool; issuperset(other) -> bool; isdisjoint(other) -> bool
@py type frozenset < set
@py type str
split(sep=None, maxsplit=-1) -> list; rsplit(sep=None, maxsplit=-1) -> list; splitlines(keepends=False) -> list; join(iterable) -> str
strip(chars=None) -> str; lstrip(chars=None) -> str; rstrip(chars=None) -> str; replace(old, new, count=-1) -> str
find(sub, start, end) -> int; rfind(sub, start, end) -> int; index(sub, start, end) -> int; rindex(sub) -> int; count(sub) -> int
startswith(prefix) -> bool; endswith(suffix) -> bool; upper() -> str; lower() -> str; capitalize() -> str; title() -> str; swapcase() -> str
casefold() -> str; isdigit() -> bool; isalpha() -> bool; isalnum() -> bool; isspace() -> bool; isupper() -> bool; islower() -> bool
isdecimal() -> bool; isnumeric() -> bool; zfill(width) -> str; center(width, fillchar=' ') -> str; ljust(width, fillchar=' ') -> str
rjust(width, fillchar=' ') -> str; format(*args, **kwargs) -> str; encode(encoding='utf-8'); partition(sep) -> tuple; rpartition(sep) -> tuple
translate(table) -> str; maketrans(x, y=None, z=None); removeprefix(prefix) -> str; removesuffix(suffix) -> str; expandtabs(tabsize=8) -> str
@py type int
bit_length() -> int; bit_count() -> int; to_bytes(length=1, byteorder='big'); from_bytes(bytes, byteorder='big') -> int
as_integer_ratio() -> tuple; conjugate(); real; imag; numerator; denominator
@py type float
is_integer() -> bool; as_integer_ratio() -> tuple; hex() -> str; fromhex(s) -> float; conjugate(); real; imag
@py type file
read(size=-1) -> str; readline(size=-1) -> str; readlines() -> list; write(s); writelines(lines); close(); flush(); seek(offset, whence=0); tell() -> int
buffer; name: str; closed
@py type deque
append(x); appendleft(x); pop(); popleft(); extend(iterable); extendleft(iterable); rotate(n=1); clear(); count(x) -> int
index(x) -> int; insert(i, x); remove(value); reverse(); copy() -> deque; maxlen
@py type Counter < dict
most_common(n=None) -> list; elements(); subtract(iterable); total() -> int
@py type defaultdict < dict
default_factory
@py type OrderedDict < dict
move_to_end(key, last=True); popitem(last=True) -> tuple
@py type Pattern
search(string) -> Match; match(string) -> Match; fullmatch(string) -> Match; findall(string) -> list; finditer(string)
sub(repl, string, count=0) -> str; split(string, maxsplit=0) -> list; pattern: str; groups
@py type Match
group(*groups) -> str; groups() -> tuple; groupdict() -> dict; start(group=0) -> int; end(group=0) -> int; span(group=0) -> tuple; string: str
@py type SortedList
add(value); update(iterable); discard(value); remove(value); pop(index=-1); bisect_left(value) -> int; bisect_right(value) -> int
bisect(value) -> int; count(value) -> int; index(value) -> int; irange(minimum=None, maximum=None); islice(start=None, stop=None); clear(); copy()
@py type SortedSet
add(value); update(iterable); discard(value); remove(value); pop(index=-1); bisect_left(value) -> int; bisect_right(value) -> int
index(value) -> int; irange(minimum=None, maximum=None); islice(start=None, stop=None); union(*iterables); intersection(*iterables)
difference(*iterables); clear(); copy()
@py type SortedDict < dict
peekitem(index=-1) -> tuple; bisect_left(key) -> int; bisect_right(key) -> int; index(key) -> int; irange(minimum=None, maximum=None)
islice(start=None, stop=None); popitem(index=-1) -> tuple
@py type ndarray
shape: tuple; ndim: int; size: int; dtype; T: ndarray; reshape(shape) -> ndarray; astype(dtype) -> ndarray; copy() -> ndarray
flatten() -> ndarray; tolist() -> list; sum(axis=None); prod(axis=None); max(axis=None); min(axis=None); mean(axis=None)
cumsum(axis=None) -> ndarray; argmax(axis=None); argmin(axis=None); argsort(axis=-1) -> ndarray; sort(axis=-1); fill(value); any(); all()
@py type Decimal
quantize(exp, rounding=None) -> Decimal; sqrt() -> Decimal; ln() -> Decimal; log10() -> Decimal; to_integral_value() -> Decimal
@py type Fraction
numerator: int; denominator: int; limit_denominator(max_denominator=1000000) -> Fraction

@py mod math
ceil(x) -> int; floor(x) -> int; trunc(x) -> int; sqrt(x) -> float; isqrt(n) -> int; exp(x) -> float; log(x, base) -> float
log2(x) -> float; log10(x) -> float; pow(x, y) -> float; gcd(*integers) -> int; lcm(*integers) -> int; factorial(n) -> int
comb(n, k) -> int; perm(n, k=None) -> int; prod(iterable, start=1); fsum(iterable) -> float; hypot(*coordinates) -> float
dist(p, q) -> float; sin(x) -> float; cos(x) -> float; tan(x) -> float; asin(x) -> float; acos(x) -> float; atan(x) -> float
atan2(y, x) -> float; degrees(x) -> float; radians(x) -> float; isclose(a, b, rel_tol=1e-09, abs_tol=0.0) -> bool
isfinite(x) -> bool; isinf(x) -> bool; isnan(x) -> bool; copysign(x, y) -> float; fabs(x) -> float; fmod(x, y) -> float
modf(x) -> tuple; frexp(x) -> tuple; ldexp(x, i) -> float; pi: float; e: float; tau: float; inf: float; nan: float
@py mod itertools
accumulate(iterable, func=None, *, initial=None); batched(iterable, n); chain(*iterables); combinations(iterable, r)
combinations_with_replacement(iterable, r); compress(data, selectors); count(start=0, step=1); cycle(iterable)
dropwhile(predicate, iterable); filterfalse(predicate, iterable); groupby(iterable, key=None); islice(iterable, start, stop, step)
pairwise(iterable); permutations(iterable, r=None); product(*iterables, repeat=1); repeat(object, times); starmap(function, iterable)
takewhile(predicate, iterable); tee(iterable, n=2); zip_longest(*iterables, fillvalue=None)
@py mod collections
^deque(iterable=(), maxlen=None); ^Counter(iterable=None); ^defaultdict(default_factory=None); ^OrderedDict(); ^ChainMap(*maps)
namedtuple(typename, field_names)
@py mod heapq
heappush(heap, item); heappop(heap); heapify(x); heappushpop(heap, item); heapreplace(heap, item); nlargest(n, iterable, key=None) -> list
nsmallest(n, iterable, key=None) -> list; merge(*iterables, key=None, reverse=False)
@py mod bisect
bisect_left(a, x, lo=0, hi=len(a), *, key=None) -> int; bisect_right(a, x, lo=0, hi=len(a), *, key=None) -> int; bisect(a, x) -> int
insort_left(a, x, lo=0, hi=len(a), *, key=None); insort_right(a, x, lo=0, hi=len(a), *, key=None); insort(a, x)
@py mod functools
lru_cache(maxsize=128); cache(user_function); reduce(function, iterable, initial); partial(func, *args, **keywords)
cmp_to_key(func); total_ordering(cls); wraps(wrapped); cached_property(func)
@py mod sys
stdin: file; stdout: file; stderr: file; argv: list; exit(arg=0); setrecursionlimit(limit); getrecursionlimit() -> int
set_int_max_str_digits(maxdigits); maxsize: int; path: list; version: str; float_info; getsizeof(object) -> int
@py mod re
compile(pattern, flags=0) -> Pattern; search(pattern, string, flags=0) -> Match; match(pattern, string, flags=0) -> Match
fullmatch(pattern, string, flags=0) -> Match; findall(pattern, string, flags=0) -> list; finditer(pattern, string, flags=0)
sub(pattern, repl, string, count=0, flags=0) -> str; subn(pattern, repl, string) -> tuple; split(pattern, string, maxsplit=0) -> list
escape(pattern) -> str; IGNORECASE; MULTILINE; DOTALL; VERBOSE
@py mod string
ascii_lowercase: str; ascii_uppercase: str; ascii_letters: str; digits: str; hexdigits: str; octdigits: str; punctuation: str
whitespace: str; printable: str
@py mod random
random() -> float; randint(a, b) -> int; randrange(start, stop, step=1) -> int; choice(seq); choices(population, weights=None, k=1) -> list
sample(population, k) -> list; shuffle(x); seed(a=None); uniform(a, b) -> float; gauss(mu=0.0, sigma=1.0) -> float
@py mod typing
List; Dict; Set; Tuple; Optional; Union; Any; Callable; Iterable; Iterator; Sequence; Mapping; Generator; TypeVar; Generic
Final; Literal; Protocol; NamedTuple; TypedDict; Self; TYPE_CHECKING; cast(typ, val); overload(func)
@py mod decimal
^Decimal(value='0'); getcontext(); ROUND_HALF_UP; ROUND_HALF_EVEN; ROUND_DOWN; ROUND_UP; ROUND_FLOOR; ROUND_CEILING
@py mod fractions
^Fraction(numerator=0, denominator=None)
@py mod operator
itemgetter(*items); attrgetter(*attrs); methodcaller(name); add(a, b); sub(a, b); mul(a, b); truediv(a, b); floordiv(a, b)
mod(a, b); neg(a); xor(a, b); or_(a, b); and_(a, b)
@py mod copy
copy(x); deepcopy(x)
@py mod statistics
mean(data); median(data); mode(data); stdev(data); variance(data); pstdev(data)
@py mod time
time() -> float; perf_counter() -> float; sleep(secs); monotonic() -> float
@py mod os
path; getcwd() -> str; listdir(path='.') -> list; environ: dict; makedirs(name, exist_ok=False); remove(path); rename(src, dst); getenv(key, default=None) -> str
@py mod os.path
join(path, *paths) -> str; exists(path) -> bool; isfile(path) -> bool; isdir(path) -> bool; basename(path) -> str; dirname(path) -> str
splitext(path) -> tuple; abspath(path) -> str; getsize(path) -> int
@py mod datetime
^datetime(year, month, day, hour=0, minute=0, second=0); ^date(year, month, day); ^timedelta(days=0, seconds=0); ^timezone(offset)
@py mod array
^array(typecode, initializer)
@py mod numpy
array(object, dtype=None) -> ndarray; zeros(shape, dtype=float) -> ndarray; ones(shape, dtype=None) -> ndarray
full(shape, fill_value, dtype=None) -> ndarray; empty(shape, dtype=float) -> ndarray; arange(start, stop, step=1) -> ndarray
linspace(start, stop, num=50) -> ndarray; concatenate(arrays, axis=0) -> ndarray; stack(arrays, axis=0) -> ndarray
vstack(tup) -> ndarray; hstack(tup) -> ndarray; reshape(a, newshape) -> ndarray; sum(a, axis=None); prod(a, axis=None)
cumsum(a, axis=None) -> ndarray; cumprod(a, axis=None) -> ndarray; max(a, axis=None); min(a, axis=None); argmax(a, axis=None)
argmin(a, axis=None); argsort(a, axis=-1) -> ndarray; sort(a, axis=-1) -> ndarray; unique(ar) -> ndarray; bincount(x) -> ndarray
searchsorted(a, v, side='left'); where(condition, x, y) -> ndarray; dot(a, b); matmul(a, b); sqrt(x); abs(x); exp(x); log(x)
minimum(x1, x2); maximum(x1, x2); count_nonzero(a); mean(a, axis=None); any(a); all(a); int64; float64; bool_; inf; nan; pi
@py mod sortedcontainers
^SortedList(iterable=None, key=None); ^SortedSet(iterable=None, key=None); ^SortedDict(*args)
@py mod __future__
annotations

@js global
parseInt(string, radix) -> Number; parseFloat(string) -> Number; isNaN(value); isFinite(value); setTimeout(callback, ms)
setInterval(callback, ms); clearTimeout(id); clearInterval(id); queueMicrotask(callback); structuredClone(value)
encodeURIComponent(s) -> String; decodeURIComponent(s) -> String; require(id); fetch(resource, options) -> Promise
^Array(length); ^Object(value); ^String(value) -> String; ^Number(value) -> Number; ^Boolean(value); ^Map(iterable); ^Set(iterable)
^WeakMap(); ^WeakSet(); ^Promise(executor); ^Date(value); ^RegExp(pattern, flags); ^Error(message); ^TypeError(message)
^RangeError(message); ^Symbol(description); ^BigInt(value); ^Uint8Array(length); ^Int32Array(length); ^Float64Array(length)
^BigInt64Array(length); Math; JSON; console; process; module; exports; globalThis; window; document; undefined; NaN; Infinity
@ts global
string; number; boolean; any; unknown; never; void; object; bigint; symbol; Record; Partial; Required; Readonly; Pick; Omit
Exclude; Extract; NonNullable; ReturnType; Parameters; Awaited; Array; ReadonlyArray
@js static Math
abs(x) -> Number; ceil(x) -> Number; floor(x) -> Number; round(x) -> Number; trunc(x) -> Number; sign(x) -> Number; sqrt(x) -> Number
cbrt(x) -> Number; pow(x, y) -> Number; exp(x) -> Number; log(x) -> Number; log2(x) -> Number; log10(x) -> Number
max(...values) -> Number; min(...values) -> Number; random() -> Number; hypot(...values) -> Number; sin(x) -> Number
cos(x) -> Number; tan(x) -> Number; atan2(y, x) -> Number; PI: Number; E: Number
@js static JSON
parse(text, reviver); stringify(value, replacer, space) -> String
@js static console
log(...data); error(...data); warn(...data); info(...data); debug(...data); table(data); dir(item); time(label); timeEnd(label)
assert(condition, ...data)
@js static Object
keys(obj) -> Array; values(obj) -> Array; entries(obj) -> Array; assign(target, ...sources); freeze(obj); fromEntries(entries)
create(proto); defineProperty(obj, prop, descriptor); getPrototypeOf(obj)
@js static Array
from(arrayLike, mapFn) -> Array; isArray(value); of(...items) -> Array
@js static Number
isInteger(value); isSafeInteger(value); parseInt(string, radix) -> Number; parseFloat(string) -> Number; MAX_SAFE_INTEGER: Number
MIN_SAFE_INTEGER: Number; EPSILON: Number; MAX_VALUE: Number
@js static String
fromCharCode(...codes) -> String; raw(strings, ...subs) -> String
@js static Promise
all(iterable) -> Promise; allSettled(iterable) -> Promise; race(iterable) -> Promise; any(iterable) -> Promise
resolve(value) -> Promise; reject(reason) -> Promise
@js static process
argv: Array; env; exit(code); stdin; stdout; hrtime(); cwd() -> String
@js static fs
readFileSync(path, options) -> String; writeFileSync(file, data); existsSync(path); readdirSync(path) -> Array; mkdirSync(path)
@js static path
join(...paths) -> String; resolve(...paths) -> String; basename(path) -> String; dirname(path) -> String; extname(path) -> String
@js type Array
length: Number; push(...items); pop(); shift(); unshift(...items); slice(start, end) -> Array; splice(start, deleteCount, ...items) -> Array
concat(...items) -> Array; join(separator) -> String; reverse() -> Array; sort(compareFn) -> Array; indexOf(item) -> Number
lastIndexOf(item) -> Number; includes(item); find(predicate); findIndex(predicate) -> Number; findLast(predicate)
findLastIndex(predicate) -> Number; filter(predicate) -> Array; map(callbackfn) -> Array; forEach(callbackfn); reduce(callbackfn, initialValue)
reduceRight(callbackfn, initialValue); some(predicate); every(predicate); fill(value, start, end) -> Array; flat(depth) -> Array
flatMap(callback) -> Array; keys(); values(); entries(); at(index); toSorted(compareFn) -> Array; toReversed() -> Array
with(index, value) -> Array
@js type String
length: Number; split(separator, limit) -> Array; trim() -> String; trimStart() -> String; trimEnd() -> String
toUpperCase() -> String; toLowerCase() -> String; replace(pattern, replacement) -> String; replaceAll(pattern, replacement) -> String
slice(start, end) -> String; substring(start, end) -> String; indexOf(search) -> Number; lastIndexOf(search) -> Number
includes(search); startsWith(search); endsWith(search); charAt(index) -> String; charCodeAt(index) -> Number
codePointAt(index) -> Number; padStart(length, fill) -> String; padEnd(length, fill) -> String; repeat(count) -> String
at(index) -> String; match(regexp) -> Array; matchAll(regexp); search(regexp) -> Number; localeCompare(that) -> Number
normalize(form) -> String; concat(...strings) -> String
@js type Number
toFixed(digits) -> String; toString(radix) -> String; toPrecision(precision) -> String
@js type Map
size: Number; get(key); set(key, value); has(key); delete(key); clear(); keys(); values(); entries(); forEach(callbackfn)
@js type Set
size: Number; add(value); has(value); delete(value); clear(); keys(); values(); entries(); forEach(callbackfn)
@js type Promise
then(onfulfilled, onrejected) -> Promise; catch(onrejected) -> Promise; finally(onfinally) -> Promise
@js type Date
getTime() -> Number; getFullYear() -> Number; getMonth() -> Number; getDate() -> Number; getDay() -> Number; getHours() -> Number
getMinutes() -> Number; getSeconds() -> Number; toISOString() -> String; toLocaleString() -> String
@js type RegExp
test(string); exec(string) -> Array; source: String; flags: String; lastIndex: Number
@js type Object
hasOwnProperty(key); toString() -> String; valueOf()
`
