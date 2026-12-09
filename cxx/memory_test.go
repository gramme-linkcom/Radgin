package cxx

import (
	"strings"
	"testing"
)

func TestMemory(t *testing.T) {
	src := `#include <bits/stdc++.h>
using namespace std;
using ll = long long;
#define MAXN 100005
const int N = 2e5 + 5;
constexpr int M = 1 << 10;
struct Edge { int to; ll w; };
int dp[5000][5000];
ll big[N];
Edge es[MAXN];
bitset<100000> bs;
pair<int, ll> pr[1000];
int main() {
    vector<vector<int>> g(N, vector<int>(M, 0));
    vector<ll> v(3000000);
    vector<bool> used(N);
    int n; cin >> n;
    vector<int> a(n);
    long long huge[400000000];
}
`
	cases := map[string]string{
		"dp":   "95.4 MB",
		"big":  "1.5 MB",
		"es":   "1.5 MB",
		"bs":   "12.2 KB",
		"pr":   "15.6 KB",
		"g":    "785.8 MB",
		"v":    "22.9 MB",
		"used": "24.4 KB",
		"huge": "1024 MB",
	}
	for name, want := range cases {
		i := strings.Index(src, " "+name+"[")
		if i < 0 {
			i = strings.Index(src, " "+name+"(")
		}
		if i < 0 {
			i = strings.Index(src, " "+name+";")
		}
		h, ok := HoverAt([]rune(src), len([]rune(src[:i+1])))
		if !ok || !strings.Contains(h.Doc, want) {
			t.Errorf("%s: want %q in %q", name, want, h.Doc)
		}
	}
	i := strings.Index(src, " a(n)")
	if h, _ := HoverAt([]rune(src), len([]rune(src[:i+1]))); strings.Contains(h.Doc, "メモリ") {
		t.Errorf("a(n) has unknown size: %q", h.Doc)
	}
}
