package sense

import (
	"strings"
	"testing"
)

func TestHover(t *testing.T) {
	cases := []struct{ lang, src, name, kind, want string }{
		{"Python", "xs = [1, 2]\nprint(xs)\n", "(xs", "変数", "xs: list"},
		{"Python", "def f(a, b):\n    return a\nf(1, 2)\n", "\nf(1", "関数", "f(a, b)"},
		{"Go", "package main\nfunc main() {\n\tn := 3\n\t_ = n\n}\n", "= n", "変数", "n"},
		{"JavaScript", "const s = new Set();\ns.add(1);\n", ";\ns", "変数", "s"},
	}
	for _, c := range cases {
		src := []rune(c.src)
		at := len([]rune(c.src[:strings.Index(c.src, c.name)]))
		for at < len(src) && !isIdent(src[at]) {
			at++
		}
		h, ok := Analyze(For(c.lang), src).Hover(src, at)
		if !ok || h.Kind != c.kind || !strings.HasPrefix(h.Title, c.want) || len(h.Lines) < 2 || !strings.HasPrefix(h.Lines[0], "宣言: ") {
			t.Errorf("%s %q: %v %+v", c.lang, c.name, ok, h)
		}
	}
}
