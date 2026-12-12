package sense

import (
	"strings"
	"testing"
)

// semis: the lines that the missing-';' check reports.
func semis(lang, src string) []int {
	r := Analyze(For(lang), []rune(src))
	var out []int
	for _, d := range r.Diags {
		if strings.Contains(d.Msg, "';' が必要です") {
			out = append(out, d.Line+1)
		}
	}
	return out
}

func TestMissingSemicolonValid(t *testing.T) {
	ok := map[string][]string{
		"Java": {
			"class A {\n  void f() {\n    int x = 1;\n    String s = \"a\"\n      + \"b\";\n    foo(x,\n        s);\n    if (x > 0)\n      x++;\n    else\n      x--;\n  }\n}\n",
			"class A {\n  void f() {\n    int[] a = {\n      1,\n      2\n    };\n    Runnable r = () -> {\n      g();\n    };\n    switch (x) {\n      case 1:\n        g();\n        break;\n      default:\n        h();\n    }\n  }\n}\n",
			"class A {\n  @Override\n  public String toString() {\n    return a\n        .b()\n        .c();\n  }\n  private static final double\n    S1 = 1.0;\n  public <T extends Comparable<T>> T\n    max(T a, T b) { return a; }\n}\n",
			"module m {\n  exports a.b\n    to c.d;\n  requires e;\n}\n",
			"class A { void f() { for (int i = 0;\n      i < 3;\n      i++) { g(); } do { g(); } while (x);\n    try { g(); } catch (E e) { } finally { h(); } } }\n",
			"class A { void f() { var x = (int)\n  y; label:\n  for (;;) { break label; } } }\n",
		},
		"C#": {
			"class A {\n  [Obsolete]\n  public int P { get; set; }\n  void F() {\n    var x = 1;\n    var q = from a in b\n            select a;\n    if (x > 0)\n      x++;\n  }\n}\n",
			"using System;\nnamespace N {\n  class A {\n    void F() {\n      Foo(1,\n          2);\n      var s = $\"a{1}\"\n        + \"b\";\n    }\n  }\n}\n",
		},
		"Rust": {
			"#[derive(Debug, Clone)]\npub struct Config<'a> {\n    pub name: &'a str,\n    items: Vec<(String, i32)>,\n}\n\nimpl<'a> Config<'a> {\n    pub fn new(name: &'a str) -> Self {\n        Self { name, items: Vec::new() }\n    }\n\n    pub async fn load(&mut self) -> Result<(), Box<dyn std::error::Error>> {\n        let text = std::fs::read_to_string(self.name)\n            .map_err(|e| format!(\"{}\", e))?;\n        for (i, line) in text.lines().enumerate() {\n            if line.is_empty() {\n                continue;\n            }\n            self.items.push((line.to_string(), i as i32));\n        }\n        Ok(())\n    }\n}\n",
			"fn main() {\n    let args: Vec<String> = std::env::args().collect();\n    let n = match args.get(1) {\n        Some(s) => s.parse::<usize>().unwrap_or(0),\n        None => 0,\n    };\n    let total: usize = (0..n)\n        .filter(|x| x % 2 == 0)\n        .map(|x| {\n            let y = x * 2;\n            y + 1\n        })\n        .sum();\n    println!(\"{}\", total);\n    let handle = std::thread::spawn(move || {\n        println!(\"hi\");\n    });\n    handle.join().unwrap();\n    loop {\n        break;\n    }\n}\n",
			"fn main() {\n    let x = 1;\n    let v = vec![\n        1,\n        2,\n    ];\n    if x > 0 {\n        println!(\"a\");\n    }\n    let y = match x {\n        1 => 2,\n        _ => 3,\n    };\n    foo(x,\n        y)\n}\n",
			"fn f() -> i32 {\n    let a = 1;\n    a + 1\n}\nstruct S {\n    a: i32,\n    b: i32,\n}\nimpl S {\n    fn g(&self) -> i32 {\n        self.a\n    }\n}\n",
			"macro_rules! m {\n    ($x:expr) => {\n        $x + 1\n    };\n}\nfn main() {\n    let v: Vec<i32> = (0..3)\n        .map(|x| x + 1)\n        .collect();\n}\n",
		},
	}
	for lang, srcs := range ok {
		for i, src := range srcs {
			if got := semis(lang, src); len(got) != 0 {
				t.Errorf("%s #%d: reported lines %v for valid code", lang, i, got)
			}
		}
	}
}

func TestMissingSemicolonFound(t *testing.T) {
	bad := []struct {
		lang, src string
		line      int
	}{
		{"Java", "class A {\n  void f() {\n    int x = 1\n    int y = 2;\n  }\n}\n", 3},
		{"Java", "class A {\n  void f() {\n    foo(1)\n    bar();\n  }\n}\n", 3},
		{"Java", "class A {\n  int f() {\n    return 1\n  }\n}\n", 3},
		{"Java", "class A {\n  void f() {\n    String s = \"a\"\n    System.out.println(s);\n  }\n}\n", 3},
		{"C#", "class A {\n  void F() {\n    var x = 1\n    var y = 2;\n  }\n}\n", 3},
		{"C#", "class A {\n  void F() {\n    Console.WriteLine(1)\n    return;\n  }\n}\n", 3},
		{"Rust", "fn main() {\n    let x = 1\n    let y = 2;\n}\n", 2},
		{"Rust", "fn main() {\n    println!(\"a\")\n    println!(\"b\");\n}\n", 2},
	}
	for _, c := range bad {
		got := semis(c.lang, c.src)
		found := false
		for _, l := range got {
			found = found || l == c.line
		}
		if !found {
			t.Errorf("%s: want ';' reported on line %d, got %v\n%s", c.lang, c.line, got, c.src)
		}
	}
}
