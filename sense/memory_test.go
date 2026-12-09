package sense

import (
	"strings"
	"testing"
)

func TestMemory(t *testing.T) {
	cases := []struct {
		lang, src, name string
		want            string // a part of the note; "" for none
	}{
		{"Python", "N = 2 * 10**5 + 5\na = [0] * N\n", "a", "約 1.5 MB（参照 8 B × 200005）"},
		{"Python", "H, W = 3000, 3000\ndp = [[0] * (3000 + 1) for _ in range(3001)]\n", "dp", "（参照 8 B × 3001 × 3001）"},
		{"Python", "dp = [[0] * 5 for _ in range(3)]\n", "dp", "約 368 B"},
		{"Python", "n = int(input())\ndp = [[0] * (n + 1) for _ in range(n + 1)]\nprint(dp)\n", "dp", "参照 8 B × (n+1) × (n+1)（大きさが実行時"},
		{"Python", "g = [[0] * 10] * 4\n", "g", "全部の行が同じリスト"},
		{"Python", "import numpy as np\nM = 1000\na = np.zeros((M, M), dtype=np.int64)\n", "a", "約 7.6 MB（int64 8 B × 1000 × 1000）"},
		{"Python", "s = bytearray(10**6)\n", "s", "約 976.6 KB"},
		{"Python", "x = 5\n", "x", ""},
		{"Go", "const N = 200005\nvar a [N]int64\n", "a", "約 1.5 MB（int64 8 B × 200005）"},
		{"Go", "func main() {\n\tn := 100\n\tdp := make([][]int, 1000)\n\tfor i := range dp {\n\t\tdp[i] = make([]int, 1000)\n\t}\n}\n", "dp", "（int 8 B × 1000 × 1000）"},
		{"Go", "var b = make([]bool, 1<<20)\n", "b", "約 1.0 MB"},
		{"Rust", "const N: usize = 200_005;\nfn main() {\n    let mut dp = vec![vec![0i64; 3001]; 3001];\n    let a = [0u8; N];\n}\n", "dp", "（i64 8 B × 3001 × 3001）"},
		{"Rust", "const N: usize = 200_005;\nfn main() {\n    let a = [0u8; N];\n}\n", "a", "約 195.3 KB（u8 1 B × 200005）"},
		{"Rust", "fn main() {\n    let v: Vec<u64> = vec![0; 1000];\n}\n", "v", "u64 8 B × 1000"},
		{"Java", "class Main {\n  static final int N = 5000;\n  public static void main(String[] a) {\n    long[][] dp = new long[N][N];\n  }\n}\n", "dp", "約 190.8 MB（long 8 B × 5000 × 5000）"},
		{"C#", "var a = new int[1000, 1000];\n", "a", "約 3.8 MB（int 4 B × 1000 × 1000）"},
		{"JavaScript", "const N = 2e5 + 5;\nconst a = new Array(N).fill(0);\n", "a", "（要素 8 B × 200005）"},
		{"JavaScript", "const dp = Array.from({length: 1000}, () => new Int32Array(1000));\n", "dp", "（Int32Array 4 B × 1000 × 1000）"},
		{"TypeScript", "const g = new Array(10).fill(new Array(10).fill(0));\n", "g", "全部の行が同じ配列"},
	}
	for _, c := range cases {
		src := []rune(c.src)
		pos := wordIndex(c.src, c.name)
		pos = len([]rune(c.src[:pos]))
		mi, ok := Memory(For(c.lang), src, pos)
		switch {
		case c.want == "" && ok:
			t.Errorf("%s %s: unexpected %q", c.lang, c.name, mi.Note)
		case c.want != "" && (!ok || !strings.Contains(mi.Note, c.want)):
			t.Errorf("%s %s: got %q (%v), want %q", c.lang, c.name, mi.Note, ok, c.want)
		}
	}
}

// wordIndex is where name first stands as a whole word in s.
func wordIndex(s, name string) int {
	word := func(i int) bool {
		return i >= 0 && i < len(s) && (s[i] == '_' || s[i] >= 'a' && s[i] <= 'z' || s[i] >= 'A' && s[i] <= 'Z' || s[i] >= '0' && s[i] <= '9')
	}
	for i := 0; i+len(name) <= len(s); i++ {
		if s[i:i+len(name)] == name && !word(i-1) && !word(i+len(name)) {
			return i
		}
	}
	return -1
}
