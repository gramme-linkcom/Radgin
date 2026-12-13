package core

import "radgin/i18n"

// ---------------------------------------------------------------- the built-in snippet library for competitive programming
//
// Offered in completion after the user's own snippets; a user snippet with
// the same prefix wins.

var library = []Snippet{
	{"bit", i18n.N("Fenwick tree（区間和）"), "struct BIT {\n\tint n;\n\tvector<long long> d;\n\tBIT(int n) : n(n), d(n + 1) {}\n\tvoid add(int i, long long x) { for (i++; i <= n; i += i & -i) d[i] += x; }\n\tlong long sum(int i) { long long s = 0; for (; i > 0; i -= i & -i) s += d[i]; return s; } // [0, i)\n\tlong long sum(int l, int r) { return sum(r) - sum(l); }\n};\n", "cpp", ""},
	{"segtree", i18n.N("セグメント木（一点更新・区間取得）"), "template <class T, T (*op)(T, T), T (*e)()> struct SegTree {\n\tint n;\n\tvector<T> d;\n\tSegTree(int m) { n = 1; while (n < m) n <<= 1; d.assign(2 * n, e()); }\n\tvoid set(int i, T x) { for (d[i += n] = x; i >>= 1;) d[i] = op(d[2 * i], d[2 * i + 1]); }\n\tT get(int l, int r) { // [l, r)\n\t\tT a = e(), b = e();\n\t\tfor (l += n, r += n; l < r; l >>= 1, r >>= 1) {\n\t\t\tif (l & 1) a = op(a, d[l++]);\n\t\t\tif (r & 1) b = op(d[--r], b);\n\t\t}\n\t\treturn op(a, b);\n\t}\n};\n", "cpp", ""},
	{"modint", i18n.N("mod 998244353 の整数"), "template <int MOD> struct Mint {\n\tint v;\n\tMint(long long x = 0) : v((x % MOD + MOD) % MOD) {}\n\tMint &operator+=(Mint o) { if ((v += o.v) >= MOD) v -= MOD; return *this; }\n\tMint &operator-=(Mint o) { if ((v -= o.v) < 0) v += MOD; return *this; }\n\tMint &operator*=(Mint o) { v = 1LL * v * o.v % MOD; return *this; }\n\tMint pow(long long k) const { Mint r = 1, a = *this; for (; k; k >>= 1, a *= a) if (k & 1) r *= a; return r; }\n\tMint inv() const { return pow(MOD - 2); }\n\tMint &operator/=(Mint o) { return *this *= o.inv(); }\n\tfriend Mint operator+(Mint a, Mint b) { return a += b; }\n\tfriend Mint operator-(Mint a, Mint b) { return a -= b; }\n\tfriend Mint operator*(Mint a, Mint b) { return a *= b; }\n\tfriend Mint operator/(Mint a, Mint b) { return a /= b; }\n\tfriend ostream &operator<<(ostream &os, Mint a) { return os << a.v; }\n};\nusing mint = Mint<${998244353}>;\n", "cpp", ""},
	{"comb", i18n.N("二項係数 nCr（階乗の前計算）"), "struct Comb {\n\tvector<mint> f, fi;\n\tComb(int n) : f(n + 1), fi(n + 1) {\n\t\tf[0] = 1;\n\t\tfor (int i = 1; i <= n; i++) f[i] = f[i - 1] * i;\n\t\tfi[n] = f[n].inv();\n\t\tfor (int i = n; i > 0; i--) fi[i - 1] = fi[i] * i;\n\t}\n\tmint C(int n, int r) { return r < 0 || r > n ? 0 : f[n] * fi[r] * fi[n - r]; }\n};\n", "cpp", ""},
	{"dijkstra", i18n.N("ダイクストラ法"), "vector<long long> dist(${n}, LLONG_MAX);\npriority_queue<pair<long long, int>, vector<pair<long long, int>>, greater<>> pq;\ndist[${s}] = 0;\npq.push({0, ${s}});\nwhile (!pq.empty()) {\n\tauto [d, v] = pq.top();\n\tpq.pop();\n\tif (d > dist[v]) continue;\n\tfor (auto [to, w] : ${g}[v]) {\n\t\tif (dist[to] > d + w) {\n\t\t\tdist[to] = d + w;\n\t\t\tpq.push({dist[to], to});\n\t\t}\n\t}\n}\n${}", "cpp", ""},
	{"bfs", i18n.N("幅優先探索（グラフ）"), "vector<int> dist(${n}, -1);\nqueue<int> q;\ndist[${s}] = 0;\nq.push(${s});\nwhile (!q.empty()) {\n\tint v = q.front();\n\tq.pop();\n\tfor (int to : ${g}[v]) {\n\t\tif (dist[to] != -1) continue;\n\t\tdist[to] = dist[v] + 1;\n\t\tq.push(to);\n\t}\n}\n${}", "cpp", ""},
	{"gridbfs", i18n.N("幅優先探索（グリッド）"), "const int dx[] = {1, 0, -1, 0}, dy[] = {0, 1, 0, -1};\nvector<vector<int>> dist(${h}, vector<int>(${w}, -1));\nqueue<pair<int, int>> q;\ndist[${sy}][${sx}] = 0;\nq.push({${sy}, ${sx}});\nwhile (!q.empty()) {\n\tauto [y, x] = q.front();\n\tq.pop();\n\tfor (int k = 0; k < 4; k++) {\n\t\tint ny = y + dy[k], nx = x + dx[k];\n\t\tif (ny < 0 || ny >= ${h} || nx < 0 || nx >= ${w}) continue;\n\t\tif (${grid}[ny][nx] == '#' || dist[ny][nx] != -1) continue;\n\t\tdist[ny][nx] = dist[y][x] + 1;\n\t\tq.push({ny, nx});\n\t}\n}\n${}", "cpp", ""},
	{"bsearch", i18n.N("答えで二分探索"), "long long ok = ${0}, ng = ${1e18};\nwhile (abs(ok - ng) > 1) {\n\tlong long mid = ok + (ng - ok) / 2;\n\tif (${check}(mid)) ok = mid;\n\telse ng = mid;\n}\n${}", "cpp", ""},
	{"sieve", i18n.N("エラトステネスの篩"), "vector<bool> isPrime(${n} + 1, true);\nisPrime[0] = isPrime[1] = false;\nfor (int i = 2; 1LL * i * i <= ${n}; i++)\n\tif (isPrime[i])\n\t\tfor (int j = i * i; j <= ${n}; j += i) isPrime[j] = false;\n${}", "cpp", ""},
	{"factorize", i18n.N("素因数分解"), "vector<pair<long long, int>> factorize(long long n) {\n\tvector<pair<long long, int>> r;\n\tfor (long long p = 2; p * p <= n; p++) {\n\t\tif (n % p) continue;\n\t\tint e = 0;\n\t\twhile (n % p == 0) n /= p, e++;\n\t\tr.push_back({p, e});\n\t}\n\tif (n > 1) r.push_back({n, 1});\n\treturn r;\n}\n", "cpp", ""},
	{"divisors", i18n.N("約数の列挙"), "vector<long long> divisors(long long n) {\n\tvector<long long> r;\n\tfor (long long i = 1; i * i <= n; i++) {\n\t\tif (n % i) continue;\n\t\tr.push_back(i);\n\t\tif (i * i != n) r.push_back(n / i);\n\t}\n\tsort(r.begin(), r.end());\n\treturn r;\n}\n", "cpp", ""},
	{"lca", i18n.N("最小共通祖先（ダブリング）"), "struct LCA {\n\tint LOG;\n\tvector<vector<int>> up;\n\tvector<int> dep;\n\tLCA(const vector<vector<int>> &g, int root = 0) {\n\t\tint n = g.size();\n\t\tLOG = 1;\n\t\twhile ((1 << LOG) < n) LOG++;\n\t\tup.assign(LOG, vector<int>(n, root));\n\t\tdep.assign(n, 0);\n\t\tvector<int> st = {root}, seen(n);\n\t\tseen[root] = 1;\n\t\twhile (!st.empty()) {\n\t\t\tint v = st.back();\n\t\t\tst.pop_back();\n\t\t\tfor (int to : g[v]) if (!seen[to]) seen[to] = 1, up[0][to] = v, dep[to] = dep[v] + 1, st.push_back(to);\n\t\t}\n\t\tfor (int k = 1; k < LOG; k++) for (int v = 0; v < n; v++) up[k][v] = up[k - 1][up[k - 1][v]];\n\t}\n\tint get(int a, int b) {\n\t\tif (dep[a] < dep[b]) swap(a, b);\n\t\tfor (int k = LOG - 1; k >= 0; k--) if (dep[a] - (1 << k) >= dep[b]) a = up[k][a];\n\t\tif (a == b) return a;\n\t\tfor (int k = LOG - 1; k >= 0; k--) if (up[k][a] != up[k][b]) a = up[k][a], b = up[k][b];\n\t\treturn up[0][a];\n\t}\n};\n", "cpp", ""},
	{"cumsum", i18n.N("累積和"), "vector<long long> ${s}(${a}.size() + 1);\nfor (int i = 0; i < (int)${a}.size(); i++) ${s}[i + 1] = ${s}[i] + ${a}[i];\n${}", "cpp", ""},
	{"compress", i18n.N("座標圧縮"), "vector<${long long}> xs = ${a};\nsort(xs.begin(), xs.end());\nxs.erase(unique(xs.begin(), xs.end()), xs.end());\nauto idx = [&](auto x) { return lower_bound(xs.begin(), xs.end(), x) - xs.begin(); };\n${}", "cpp", ""},
	{"bitall", i18n.N("bit 全探索"), "for (int ${mask} = 0; ${mask} < (1 << ${n}); ${mask}++) {\n\tfor (int i = 0; i < ${n}; i++) {\n\t\tif (${mask} >> i & 1) {\n\t\t\t${}\n\t\t}\n\t}\n}", "cpp", ""},
	{"perm", i18n.N("順列全探索"), "vector<int> ${p}(${n});\niota(${p}.begin(), ${p}.end(), 0);\ndo {\n\t${}\n} while (next_permutation(${p}.begin(), ${p}.end()));", "cpp", ""},
	{"fastio", i18n.N("高速な入出力"), "cin.tie(nullptr);\nios::sync_with_stdio(false);\n", "cpp", ""},
	{"inf", i18n.N("INF の定数"), "const long long INF = 1LL << 60;\n", "cpp", ""},
	{"debug", i18n.N("デバッグ出力（cerr）"), "#define dbg(x) cerr << #x << \" = \" << (x) << endl\n", "cpp", ""},
}

// WithLibrary is the user's snippets followed by the library's (except
// those whose prefix the user took).
func WithLibrary(user []Snippet) []Snippet {
	have := make(map[string]bool, len(user))
	for _, s := range user {
		have[s.Prefix] = true
	}
	out := append(make([]Snippet, 0, len(user)+len(library)), user...)
	for _, s := range library {
		if !have[s.Prefix] {
			s.Description = i18n.T(s.Description)
			out = append(out, s)
		}
	}
	return out
}
