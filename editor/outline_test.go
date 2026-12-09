package editor

import (
	"fmt"
	"strings"
	"testing"
)

func names(ss []Symbol) string {
	var b []string
	for _, s := range ss {
		b = append(b, fmt.Sprintf("%s:%s@%d-%d/%d", s.Kind, s.Name, s.Line, s.End, s.Depth))
	}
	return strings.Join(b, " ")
}

func TestOutline(t *testing.T) {
	cases := []struct{ lang, src, want string }{
		{"C++", "#include <bits/stdc++.h>\nusing namespace std;\nstruct Edge { int to; };\nint solve(int n);\nlong long f(int x) {\n  if (x) {\n    return g(x);\n  }\n}\nint main() {\n  solve(3);\n}\n",
			"構造体:Edge@2-2/0 関数:f@4-8/0 関数:main@9-11/0"},
		{"Python", "import os\nclass A:\n    def m(self):\n        pass\n\ndef top():\n    return 1\nx = 2\n",
			"クラス:A@1-3/0 メソッド:m@2-3/1 関数:top@5-6/0"},
		{"Go", "package main\ntype T struct{}\nfunc (t T) M() {\n}\nfunc main() {\n\tM()\n}\n",
			"型:T@1-1/0 メソッド:M@2-3/0 関数:main@4-6/0"},
		{"JavaScript", "const add = (a, b) => {\n  return a + b;\n};\nfunction main() {\n  add(1, 2);\n}\nclass C {\n  run() {\n  }\n}\n",
			"関数:add@0-2/0 関数:main@3-5/0 クラス:C@6-9/0 関数:run@7-8/1"},
		{"Java", "public class Main {\n  public static void main(String[] a) {\n    System.out.println(1);\n  }\n}\n",
			"クラス:Main@0-4/0 関数:main@1-3/1"},
	}
	for _, c := range cases {
		lang := &LangDef{Name: c.lang}
		if got := names(Outline(lang, c.src)); got != c.want {
			t.Errorf("%s:\n got  %s\n want %s", c.lang, got, c.want)
		}
	}
	syms := Outline(&LangDef{Name: "Python"}, cases[1].src)
	if ch := SymbolAt(syms, 3); len(ch) != 2 || ch[1].Name != "m" {
		t.Errorf("chain at 3: %v", names(ch))
	}
	if ch := SymbolAt(syms, 7); len(ch) != 0 {
		t.Errorf("chain at 7: %v", names(ch))
	}
}
