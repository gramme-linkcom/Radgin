package cxx

import (
	"strings"
	"testing"
)

// complete runs Members at the "|" in src.
func complete(t *testing.T, src string) map[string]Item {
	t.Helper()
	pos := strings.Index(src, "|")
	rs := []rune(strings.Replace(src, "|", "", 1))
	pos = len([]rune(src[:pos]))
	items, ok := Members(rs, pos)
	if !ok {
		t.Fatalf("no member context / type for %q", src)
	}
	m := map[string]Item{}
	for _, it := range items {
		m[it.Label] = it
	}
	return m
}

const prog = `#include <bits/stdc++.h>
using namespace std;
using ll = long long;
using P = pair<int, ll>;
struct Edge { int to; ll w; };
struct UnionFind {
    vector<int> p;
    UnionFind(int n) : p(n, -1) {}
    int find(int x) { return p[x] < 0 ? x : p[x] = find(p[x]); }
    bool unite(int a, int b) { return true; }
};
int main() {
    int n, m;
    vector<vector<Edge>> g(n);
    map<string, vector<int>> mp;
    set<P> st;
    UnionFind uf(n);
    Edge es[100];
    string s = "a.b";
    priority_queue<P, vector<P>, greater<P>> pq;
`

func TestMembers(t *testing.T) {
	cases := []struct {
		expr, want, detail string
	}{
		{"g.", "push_back", "(const vector<Edge> &x) → void"},
		{"g[0].", "emplace_back", ""},
		{"g[0][1].", "to", "int"},
		{"g[0][1].", "w", "ll"},
		{"mp.", "contains", ""},
		{"mp[s].", "push_back", "(const int &x) → void"},
		{"st.", "lower_bound", ""},
		{"uf.", "unite", "(int a, int b) → bool"},
		{"uf.p.", "size", ""},
		{"es[3].", "to", ""},
		{"s.", "substr", ""},
		{"pq.top().", "second", "ll"},
		{"for (auto &e : g[0]) e.", "w", ""},
		{"for (auto [k, v] : mp) v.", "back", ""},
		{"auto it = mp.begin(); it->", "second", "vector<int>"},
		{"auto it = st.lower_bound({1, 2}); it->", "first", "int"},
	}
	for _, c := range cases {
		got := complete(t, prog+"    "+c.expr+"|")
		it, ok := got[c.want]
		if !ok {
			t.Errorf("%s: no %s in %d items", c.expr, c.want, len(got))
			continue
		}
		if c.detail != "" && it.Detail != c.detail {
			t.Errorf("%s%s: detail %q, want %q", c.expr, c.want, it.Detail, c.detail)
		}
	}
}

func TestNotMember(t *testing.T) {
	if _, ok := Members([]rune("double x = 3."), 13); ok {
		t.Fatal("number treated as member access")
	}
	if _, ok := Members([]rune("int zz; zz."), 11); ok {
		t.Fatal("int has no members")
	}
}

func TestCallSnippet(t *testing.T) {
	for in, want := range map[string]string{
		"()":                       "size()",
		"(const int &x)":           "size(${x})${}",
		"(size_t pos, size_t len)": "size(${pos}, ${len})${}",
		"(int a, int b = 3)":       "size(${a})${}",
	} {
		if got := CallSnippet("size", in); got != want {
			t.Errorf("%s -> %s, want %s", in, got, want)
		}
	}
}

func TestIdents(t *testing.T) {
	src := []rune(prog + "    u")
	items := Idents(src, len(src))
	byName := map[string]Item{}
	for _, it := range items {
		byName[it.Label] = it
	}
	if byName["uf"].Detail != "UnionFind" {
		t.Errorf("uf: %+v", byName["uf"])
	}
	if byName["mp"].Detail != "map<string, vector<int>>" {
		t.Errorf("mp: %+v", byName["mp"])
	}
	if byName["Edge"].Kind != KType || byName["P"].Detail != "= pair<int, ll>" {
		t.Errorf("types: %+v %+v", byName["Edge"], byName["P"])
	}
	if _, ok := byName["x"]; !ok { // a parameter of find
		t.Errorf("parameter missing")
	}
}

func TestStdDB(t *testing.T) {
	cases := []struct {
		expr, want, detail, insert string
	}{
		{"s.", "substr", "", "substr(${pos}, ${n})${}"},
		{"mp.", "erase", "", "erase(${x})${}"},
		{"st.", "insert", "", "insert(${x})${}"},
		{"auto it = lower_bound(g[0].begin(), g[0].end(), x); it->", "w", "ll", ""},
		{"auto e = max(es[0], es[1]); e.", "to", "", ""},
		{"vector<int>::iterator it; it->", "", "", ""},
		{"map<string, P>::iterator it2; it2->second.", "first", "int", ""},
		{"auto pr = make_pair(s, uf); pr.second.", "unite", "", ""},
		{"optional<Edge> oe; oe->", "to", "", ""},
		{"bitset<64> bs; bs.", "count", "() → size_t", "count()"},
		{"deque<int> dq; dq.", "push_front", "", "push_front(${x})${}"},
	}
	for _, c := range cases {
		if c.want == "" {
			continue
		}
		got := complete(t, prog+"    "+c.expr+"|")
		it, ok := got[c.want]
		if !ok {
			t.Errorf("%s: no %s in %d items", c.expr, c.want, len(got))
			continue
		}
		if c.detail != "" && it.Detail != c.detail {
			t.Errorf("%s%s: detail %q, want %q", c.expr, c.want, it.Detail, c.detail)
		}
		if c.insert != "" && it.Insert != c.insert {
			t.Errorf("%s%s: insert %q, want %q", c.expr, c.want, it.Insert, c.insert)
		}
	}
	byName := map[string]Item{}
	for _, it := range Globals() {
		byName[it.Label] = it
	}
	if len(byName) < 1000 {
		t.Fatalf("only %d globals", len(byName))
	}
	for name, ins := range map[string]string{"sort": "sort(${a1}, ${a2})${}", "lower_bound": "lower_bound(${first}, ${last}, ${val})${}", "cout": "cout", "vector": "vector"} {
		if byName[name].Insert != ins {
			t.Errorf("global %s: %+v", name, byName[name])
		}
	}
}

func TestSignature(t *testing.T) {
	cases := []struct {
		expr, name string
		active     int
		param      string
	}{
		{"uf.unite(1, ", "unite", 1, "int b"},
		{"lower_bound(g[0].begin(), ", "lower_bound", 1, "It last"},
		{"g[0].push_back(", "push_back", 0, "const Edge &x"},
		{"s.substr(f(1, 2), ", "substr", 1, "size_t n = npos"},
		{"uf.find(", "find", 0, "int x"},
		{"max(a, ", "max", 1, "const T &b"},
	}
	for _, c := range cases {
		src := []rune(prog + "    " + c.expr)
		sig, ok := SignatureAt(src, len(src))
		if !ok {
			t.Errorf("%s: no signature", c.expr)
			continue
		}
		if sig.Name != c.name || sig.Active != c.active || sig.Active >= len(sig.Params) || sig.Params[sig.Active] != c.param {
			t.Errorf("%s: %+v", c.expr, sig)
		}
	}
	for _, s := range []string{"if (x", "v[f(1)]; g(", "int a = (1 + "} {
		src := []rune(prog + "    " + s)
		if sig, ok := SignatureAt(src, len(src)); ok && s != "v[f(1)]; g(" {
			t.Errorf("%s: unexpected %+v", s, sig)
		}
	}
}

func TestHover(t *testing.T) {
	src := prog + "    auto it = st.lower_bound({1, 2});\n    sort(g[0].begin(), g[0].end());\n    uf.unite(1, 2);\n    INT_MAX;\n    // vector in a comment\n"
	at := func(word string, nth int) int {
		i := -1
		for k := 0; k <= nth; k++ {
			i += 1 + strings.Index(src[i+1:], word)
		}
		return len([]rune(src[:i]))
	}
	cases := []struct {
		word      string
		nth       int
		kind, has string
	}{
		{"uf", 1, "変数", "UnionFind"},
		{"Edge", 0, "構造体", "ll w"},
		{"UnionFind", 0, "構造体", "unite(int a, int b) → bool"},
		{"lower_bound", 0, "メンバ関数", "O(log N)"},
		{"sort", 0, "std 関数", "O(N log N)"},
		{"unite", 1, "メンバ関数", "unite(int a, int b) → bool"},
		{"mp", 0, "変数", "連想配列"},
		{"P", 0, "型の別名", "pair<int, ll>"},
		{"INT_MAX", 0, "組み込み", "2147483647"},
		{"vector", 0, "std クラス", "push_back"},
	}
	for _, c := range cases {
		h, ok := HoverAt([]rune(src), at(c.word, c.nth))
		if !ok {
			t.Errorf("%s: no hover", c.word)
			continue
		}
		all := h.Title + "\n" + strings.Join(h.Lines, "\n") + "\n" + h.Doc
		if h.Kind != c.kind || !strings.Contains(all, c.has) {
			t.Errorf("%s: %+v", c.word, h)
		}
	}
	if h, ok := HoverAt([]rune(src), strings.LastIndex(src, "vector")+1); ok {
		t.Errorf("comment hovered: %+v", h)
	}
}
