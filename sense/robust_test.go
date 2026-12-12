package sense

import (
	"math/rand"
	"strings"
	"testing"
	"time"
)

func TestBrokenSourceNeverPanics(t *testing.T) {
	old := guard
	guard = false
	defer func() { guard = old }()
	srcs := map[string]string{
		"Java":       "import java.util.*;\nenum C { A, B(1) { void f() {} }; int x; }\nrecord P(int x, List<Map<String, int[]>> y) {}\ninterface S<T extends Comparable<T>> { T get(); default void f() {} }\nclass K<T, U> extends B<T> implements S<U> {\n  Map<String, List<T>> m = new HashMap<>();\n  <V> V g(V v, int... xs) throws E { for (var e : m.entrySet()) { e.getValue().get(0).x(); } return v; }\n}\n",
		"C#":         "using System;\nenum D { Up, Down = 2 }\nrecord R(int X, string Y);\nclass A<T> where T : class {\n  public int P { get; set; } = 1;\n  public List<T> L => new List<T>();\n  void M() { foreach (var kv in new Dictionary<string, List<int>>()) { kv.Value.Add(1); } }\n}\n",
		"Python":     "from typing import List\nclass A(B, metaclass=M):\n    x: List[int] = []\n    @property\n    def p(self) -> 'A': return self\n    def f(self, a: dict[str, list[int]], *args, **kw) -> int:\n        for i, (k, v) in enumerate(a.items()):\n            y = sorted(v)[1:3]\n            self.z: int = max(y)\n",
		"Go":         "package main\ntype S struct {\n  A, B int `json:\"a\"`\n  *Base\n  M map[string][]*S\n}\ntype I interface { F(a int) (int, error); Base }\nfunc (s *S) G(xs ...int) (r []int, err error) { for i, x := range xs { _ = i }; return }\nfunc main() { a, b := f(); var c []map[string]*S; m := make(map[string][]int); _ = &S{A: 1} }\n",
		"Rust":       "use std::collections::HashMap;\nenum E { A, B(i32), C { x: i32 } }\nstruct S<T: Clone> where T: Copy { a: Vec<Option<T>>, b: &'static str }\nimpl<T: Clone> S<T> where T: Copy {\n  fn f(&self, x: &mut i32) -> Result<Vec<T>, Box<dyn std::error::Error>> { let v: Vec<_> = (0..3).collect(); for (i, x) in v.iter().enumerate() { } if let Some(y) = self.a.first() { } let n = \"5\".parse::<i64>()?; Ok(vec![]) }\n}\ntrait Tr { fn g(&self); }\n",
		"TypeScript": "interface P<T> extends Q { x: number; y?: T[]; f(a: string): void }\ntype R = { a: number }\nclass C<T> extends D<T> implements I {\n  private items: T[] = [];\n  constructor(public a: number, b?: string) { super(); }\n  pop(): T | undefined { return this.items.pop()!; }\n  get size(): number { return 1 }\n}\nconst m = new Map<string, P<number>>();\nfor (const [k, v] of m) { v.y!.map(Number); }\n",
		"JavaScript": "class A extends B { x = 1; static y; #z = 2; f() { return this.x; } }\nconst [a, b] = lines[0].split(' ').map(Number);\nfor (const x of a) { x.toFixed(); }\nconst o = { f() {}, g: () => 1, ...r };\n",
	}
	rng := rand.New(rand.NewSource(1))
	for lang, s := range srcs {
		rs := []rune(s)
		start := time.Now()
		for n := 0; n < 150; n++ {
			// a prefix, a cut in the middle, some characters deleted
			a := rs[:rng.Intn(len(rs)+1)]
			b := append([]rune{}, rs...)
			for k := 0; k < 3 && len(b) > 2; k++ {
				p := rng.Intn(len(b))
				b = append(b[:p], b[p+1:]...)
			}
			for _, src := range [][]rune{a, b} {
				func() {
					defer func() {
						if e := recover(); e != nil {
							t.Fatalf("%s panic %v on %q", lang, e, string(src))
						}
					}()
					r := Analyze(For(lang), src)
					for p := 0; p < len(src); p += 1 + len(src)/9 {
						r.Members(src, p, "")
						r.Complete(src, p, "")
						r.Hover(src, p)
					}
				}()
			}
		}
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("%s slow: %v", lang, d)
		}
	}
	_ = strings.Join
}
