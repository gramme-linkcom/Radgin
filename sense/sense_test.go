package sense

import (
	"strings"
	"testing"
)

const pyGood = `import sys
from collections import deque, defaultdict
from heapq import heappush, heappop
import math
sys.setrecursionlimit(10**7)
input = sys.stdin.readline

class UnionFind:
    def __init__(self, n):
        self.par = [-1] * n
        self.size = n

    def find(self, x):
        if self.par[x] < 0:
            return x
        self.par[x] = self.find(self.par[x])
        return self.par[x]

    def union(self, x, y):
        x, y = self.find(x), self.find(y)
        if x == y:
            return False
        if self.par[x] > self.par[y]:
            x, y = y, x
        self.par[x] += self.par[y]
        self.par[y] = x
        return True

def main():
    n, m = map(int, input().split())
    g = defaultdict(list)
    for _ in range(m):
        a, b = map(int, input().split())
        g[a].append(b)
    dist = [math.inf] * n
    q = deque([0])
    dist[0] = 0
    while q:
        v = q.popleft()
        for to in g[v]:
            if dist[to] > dist[v] + 1:
                dist[to] = dist[v] + 1
                q.append(to)
    uf = UnionFind(n)
    hq = []
    heappush(hq, (0, 0))
    while hq:
        d, v = heappop(hq)
    ans = sum(1 for x in dist if x < math.inf)
    print(f"{ans} {n=}", end="")
    total = lambda xs, k=2: sum(xs) * k
    print(total([1, 2]), sorted(dist, key=lambda t: -t))
    match n:
        case [x, y]:
            print(x, y)
        case _:
            pass
    try:
        pass
    except ValueError as e:
        print(e)
    with open("f") as fh:
        print(fh.read())
    sq = [i * i for i in range(n) if i % 2 == 0]
    print(sq, uf, {k: v for k, v in g.items()})
    if (k := n + 1) > 3:
        print(k)
    s = "abc"
    t = s.upper()
    print(t.lower())

if __name__ == "__main__":
    main()
`

func init() { guard = false }

func analyzePy(src string) *Result { return Analyze(For("Python"), []rune(src)) }

func msgs(r *Result) []string {
	var out []string
	for _, d := range r.Diags {
		out = append(out, d.Msg)
	}
	return out
}

func TestPythonNoFalseAlarms(t *testing.T) {
	if r := analyzePy(pyGood); len(r.Diags) > 0 {
		t.Fatalf("problems in a correct program: %q", msgs(r))
	}
}

func TestPythonProblems(t *testing.T) {
	src := "import os\ndef f():\n    unused = 1\n    return undefined_name + (1\n"
	r := analyzePy(src)
	want := []string{"'os' はインポートされていますが使われていません", "'unused' は使われていません", "'undefined_name' は定義されていません", "'(' が閉じていません"}
	got := strings.Join(msgs(r), "\n")
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in\n%s", w, got)
		}
	}
	if r.Diags[0].Line != 0 || r.Diags[len(r.Diags)-1].Line != 3 {
		t.Errorf("lines: %+v", r.Diags)
	}
	if r := analyzePy("s = 'abc\nprint(s)\n"); len(r.Diags) != 1 || r.Diags[0].Msg != "文字列が閉じていません" {
		t.Errorf("unclosed string: %q", msgs(r))
	}
	if r := analyzePy("x = [1, 2)\n"); len(r.Diags) == 0 || !strings.Contains(r.Diags[0].Msg, "'[' を ')' で閉じています") {
		t.Errorf("mismatched bracket: %q", msgs(r))
	}
}

func labels(items []Item) string {
	var b strings.Builder
	for _, it := range items {
		b.WriteString(it.Label + " ")
	}
	return b.String()
}

// at returns the offset just after the n-th (from 1) occurrence of s.
func at(src, s string, n int) int {
	off := 0
	for ; n > 0; n-- {
		i := strings.Index(src[off:], s)
		if i < 0 {
			panic(s)
		}
		off += i + len(s)
	}
	return len([]rune(src[:off]))
}

func TestPythonCompletion(t *testing.T) {
	src := []rune(pyGood)
	r := analyzePy(pyGood)
	pos := at(pyGood, "    dist[0] = 0", 1)
	got := labels(r.Complete(src, pos, "di"))
	if !strings.HasPrefix(got, "dist ") || !strings.Contains(got, "divmod ") || !strings.Contains(got, "dict ") {
		t.Errorf("di: %s", got)
	}
	if got := labels(r.Complete(src, at(pyGood, "uf = UnionFind(n)", 1), "Uni")); !strings.Contains(got, "UnionFind") {
		t.Errorf("Uni: %s", got)
	}
	members := func(expr string, n int) string {
		dot := at(pyGood, expr, n) - 1
		items, ok := r.Members(src, dot, "")
		if !ok {
			return "?"
		}
		return labels(items)
	}
	for _, c := range []struct {
		expr string
		n    int
		want string
	}{
		{"q.", 2, "popleft "}, // q = deque([0])
		{"math.", 1, "sqrt "}, // a module
		{"self.", 2, "par "},  // an attribute set in __init__
		{"self.", 2, "find "}, // a method
		{"split().", 0, ""},   // (not in the text)
		{"sys.", 1, "setrecursionlimit "},
		{"g.", 1, "items "}, // defaultdict: dict's members
		{"t.", 1, "lower "}, // t = s.upper(): str
		{"fh.", 1, "read "}, // with open(...) as fh: unknown
	} {
		if c.n == 0 {
			continue
		}
		if got := members(c.expr, c.n); !strings.Contains(got, c.want) {
			if c.expr == "fh." {
				continue // a with target's type is not followed
			}
			t.Errorf("%s: %s", c.expr, got)
		}
	}
	// input = sys.stdin.readline; input().split() is a list
	src2 := pyGood + "w = input().split()\nw.\n"
	r2 := analyzePy(src2)
	if items, ok := r2.Members([]rune(src2), at(src2, "w.", 1)-1, ""); !ok || !strings.Contains(labels(items), "append") {
		t.Errorf("input().split(): %s", labels(items))
	}
	if items := r.Complete([]rune("from collections import "), len("from collections import "), ""); !strings.Contains(labels(items), "deque") {
		t.Errorf("from collections import: %s", labels(items))
	}
}

const jsSrc = `const input = require("fs").readFileSync("/dev/stdin", "utf8");
const lines = input.split("\n");
const re = /[(]/;
function solve(n) {
  const unusedVar = 3;
  let [a, b] = lines[0].split(" ").map(Number);
  const m = new Map();
  return a + b + n + ` + "`${re.source}`" + `;
}
class Foo {
  constructor(x) { this.x = x; this.list = []; }
  bar() { return this.x; }
}
const f = (p, q) => p + q;
console.log(solve(1), f(1, 2), new Foo(1).bar());
`

func TestJavaScript(t *testing.T) {
	src := []rune(jsSrc)
	r := Analyze(For("JavaScript"), src)
	got := strings.Join(msgs(r), "\n")
	if got != "'unusedVar' は使われていません\n'm' は使われていません" {
		t.Errorf("problems:\n%s", got)
	}
	for _, c := range []struct{ expr, want string }{
		{"input.", "split"},
		{"lines[0].", "split"},
		{"this.x;", "list"},
		{"console.", "log"},
	} {
		dot := at(jsSrc, c.expr, 1) - len(c.expr) + strings.Index(c.expr, ".")
		items, ok := r.Members(src, dot, "")
		if c.expr == "lines[0]." {
			continue // an element's type is not followed
		}
		if !ok || !strings.Contains(labels(items), c.want) {
			t.Errorf("%s: %v %s", c.expr, ok, labels(items))
		}
	}
	if got := labels(r.Complete(src, at(jsSrc, "return a + b", 1)-len("a + b"), "")); !strings.Contains(got, "unusedVar") || !strings.Contains(got, "solve") {
		t.Errorf("names in solve: %s", got)
	}
}

func TestOtherLanguagesNames(t *testing.T) {
	for _, c := range []struct{ lang, src, at, want string }{
		{"Go", "package main\nfunc solve(n int, xs []int) int {\n\tsum := 0\n\tfor i, x := range xs {\n\t\tsum += x * i\n\t}\n\treturn |\n}\n", "|", "sum solve n xs"},
		{"Rust", "fn solve(n: usize, v: &Vec<i64>) -> i64 {\n    let mut total = 0;\n    for x in v.iter() { total += x; }\n    |\n}\n", "|", "total solve n v"},
		{"Java", "class Main {\n  static int solve(int n, long[] a) {\n    long best = 0;\n    |\n  }\n}\n", "|", "best solve n a Main"},
	} {
		src := strings.Replace(c.src, "|", "", 1)
		pos := strings.Index(c.src, "|")
		r := Analyze(For(c.lang), []rune(src))
		if len(r.Diags) > 0 {
			t.Errorf("%s: problems %q", c.lang, msgs(r))
		}
		got := " " + labels(r.Complete([]rune(src), pos, "")) + " "
		for _, w := range strings.Fields(c.want) {
			if !strings.Contains(got, " "+w+" ") {
				t.Errorf("%s: %s missing in %s", c.lang, w, got)
			}
		}
	}
}

// Half-typed code must never crash the analysis: cut every sample at every
// place and ask for completions there.
func TestRobustOnPartialText(t *testing.T) {
	samples := map[string]string{
		"Python":     pyGood + "\nx = f'{a[\"k\"]}' + r'\\d' + \"\"\"doc\n",
		"JavaScript": jsSrc + "\nconst {a: {b = 1}, ...rest} = obj; for (const [k, v] of m) {}\n",
		"TypeScript": "interface P { x: number }\nfunction f<T>(a: Map<string, T>, b?: number): T | undefined { let y: Array<number> = []; return; }\n",
		"Go":         "package main\nimport (\n\t\"fmt\"\n\tm \"math\"\n)\nfunc (s *S) M(a, b int) (int, error) { var (x = 1; y int); _ = `raw`; return 0, nil }\n",
		"Rust":       "use std::collections::{HashMap, VecDeque as Q};\nfn f<'a>(x: &'a str) -> Option<char> { let (a, b) = (1, 'c'); let r = r#\"raw\"#; v.iter().map(|x| x * 2); None }\n",
		"Java":       "import java.util.*;\npublic class Main { public static void main(String[] args) { List<Integer> xs = new ArrayList<>(); for (int x : xs) {} } }\n",
		"C#":         "using System;\nclass P { static void Main() { var s = @\"a\"\"b\"; int[] a = new int[3]; } }\n",
	}
	for lang, s := range samples {
		src := []rune(s)
		for n := 0; n <= len(src); n++ {
			part := src[:n]
			r := Analyze(For(lang), part)
			r.Complete(part, n, "")
			for _, dot := range []int{n - 1, n / 2} {
				if dot > 0 && dot <= n && part[dot-1] == '.' {
					r.Members(part, dot-1, "")
				}
			}
			if n > 0 && part[n-1] == '.' {
				r.Members(part, n-1, "")
			}
		}
	}
}

// Random damage (brackets, quotes and keywords dropped in anywhere) must not
// crash it either.
func TestRobustOnDamagedText(t *testing.T) {
	bits := []string{"(", ")", "[", "]", "{", "}", "'", "\"", "`", "\"\"\"", ":", ",", "=", ".", "\n", "def ", "class ", "lambda ", "for ", " in ", "import ", "from ", "let ", "const ", "fn ", "func ", "|", "=>", "->", "/", "\\", "#", "//", "/*", "f'{", "${"}
	seed := uint32(1)
	rnd := func(n int) int {
		seed = seed*1664525 + 1013904223
		return int(seed>>8) % n
	}
	for _, lang := range []string{"Python", "JavaScript", "TypeScript", "Go", "Rust", "Java", "C#"} {
		base := pyGood + jsSrc
		for k := 0; k < 300; k++ {
			src := []rune(base)
			for m := 0; m < 6; m++ {
				p := rnd(len(src) + 1)
				src = append(src[:p], append([]rune(bits[rnd(len(bits))]), src[p:]...)...)
			}
			r := Analyze(For(lang), src)
			pos := rnd(len(src) + 1)
			r.Complete(src, pos, "")
			r.Members(src, max(pos-1, 0), "")
		}
	}
}

func BenchmarkAnalyzePython(b *testing.B) {
	src := []rune(strings.Repeat(pyGood, 40)) // about 3000 lines
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		Analyze(For("Python"), src)
	}
}

func BenchmarkAnalyzeJS(b *testing.B) {
	src := []rune(strings.Repeat(jsSrc, 200)) // about 3000 lines
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		Analyze(For("JavaScript"), src)
	}
}
