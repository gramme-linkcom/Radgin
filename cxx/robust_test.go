package cxx

import (
	"testing"
	"time"
)

// every analysis at every position of typical templates must finish quickly
func TestFuzzTemplates(t *testing.T) {
	srcs := []string{
		`#include <bits/stdc++.h>
#include <atcoder/all>
using namespace std;
using namespace atcoder;
using ll = long long;
using mint = modint998244353;
using P = pair<int, int>;
template <typename T> using V = vector<T>;
template <typename T> using VV = vector<vector<T>>;
#define rep(i, n) for (int i = 0; i < (int)(n); i++)
#define rep2(i, a, b) for (int i = (a); i < (int)(b); i++)
#define all(x) (x).begin(), (x).end()
#define rall(x) (x).rbegin(), (x).rend()
#define int long long
template <class T> bool chmin(T& a, const T& b) { if (b < a) { a = b; return true; } return false; }
template <class T> bool chmax(T& a, const T& b) { if (a < b) { a = b; return true; } return false; }
const int INF = 1LL << 60;
const ll MOD = 1e9 + 7;
constexpr int dx[4] = {1, 0, -1, 0};
struct UnionFind {
    vector<int> par, sz;
    UnionFind(int n) : par(n, -1), sz(n, 1) {}
    int root(int x) { return par[x] < 0 ? x : par[x] = root(par[x]); }
    bool unite(int a, int b) { a = root(a); b = root(b); if (a == b) return false; par[b] = a; return true; }
};
struct Node { Node* next; Node* l, *r; int v; };
typedef vector<ll> vl;
typedef vl vl2;
signed main() {
    ios::sync_with_stdio(false);
    cin.tie(nullptr);
    int n; cin >> n;
    V<int> a(n);
    VV<ll> dp(n + 1, V<ll>(n + 1, INF));
    auto f = [&](auto&& self, int x) -> int { return x ? self(self, x - 1) : 0; };
    rep(i, n) cin >> a[i];
    sort(all(a));
    mint ans = 0;
    cout << ans.val() << endl;

}
`,
		`#include <bits/stdc++.h>
using namespace std;
using T = T;
using A = B;
using B = A;
typedef C D;
typedef D C;
struct S : S {};
struct X : Y {}; struct Y : X {};
const int N = N + 1;
#define M M
#define K (K*2)
const int Q = Q2; const int Q2 = Q;
int main() {
    auto x = x;
    auto y = z; auto z = y;
    S s; s.
    X xx; xx.
    A aa; aa.
    vector<A> va(N), vb(M), vc(K), vd(Q);
    for (auto& [p, q] : va) p.
    int arr[N][M];
}
`,
		"int main() { auto it = ; it-> ; ((((( ; [ ] ( ) . -> :: < > <<< >> \" ' \n",
		"#include <bits/stdc++.h>\nusing namespace std;\nint main() {\n    $0\n}\n",
		"",
	}
	for k, s := range srcs {
		src := []rune(s)
		done := make(chan int, 1)
		go func() {
			for pos := 0; pos <= len(src); pos++ {
				SignatureAt(src, pos)
				HoverAt(src, pos)
				Members(src, pos)
				Idents(src, pos)
			}
			done <- 1
		}()
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			t.Fatalf("src %d: hang", k)
		}
	}
}
