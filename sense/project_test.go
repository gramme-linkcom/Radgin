package sense

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeProj(t *testing.T, root string, files map[string]string) {
	for rel, s := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(s), 0o644)
	}
}

// hoverElsewhere: what the hover finds in the other files for the word at
// the n-th occurrence of at (the cursor just after its first rune).
func hoverElsewhere(t *testing.T, lang, path, at string, n int) (ProjDef, bool) {
	t.Helper()
	b, _ := os.ReadFile(path)
	src := []rune(string(b))
	i := -1
	for k := 0; k <= n; k++ {
		j := strings.Index(string(src[i+1:]), at)
		if j < 0 {
			t.Fatalf("no %q", at)
		}
		i += 1 + len([]rune(string(src[i+1:])[:j]))
	}
	sp := For(lang)
	r := Analyze(sp, src)
	ref, ok := r.Unresolved(src, i+1)
	if !ok {
		return ProjDef{}, false
	}
	return FindInProject(sp, path, ref)
}

// Java: a class of another package and its method, found through the import.
func TestProjectJava(t *testing.T) {
	root := t.TempDir()
	writeProj(t, root, map[string]string{
		"week25/app/Main.java":     "package week25.app;\n\nimport week25.model.Person;\n\nclass Main {\n    public static void main(String[] args) {\n        Person p = new Person(\"mikami\", 30);\n        p.show();\n    }\n}\n",
		"week25/model/Person.java": "package week25.model;\n\npublic class Person {\n    private String name;\n    private int age;\n\n    public Person(String name, int age) {\n        this.name = name;\n        this.age = age;\n    }\n\n    public void show() {\n        System.out.println(name + \" \" + age);\n    }\n}\n",
	})
	main := filepath.Join(root, "week25", "app", "Main.java")
	d, ok := hoverElsewhere(t, "Java", main, "Person p", 0)
	if !ok || !strings.HasSuffix(d.Path, "Person.java") || d.Line != 2 || !strings.Contains(strings.Join(d.Info.Lines, "\n"), "public class Person") {
		t.Fatalf("Person: %+v %v", d, ok)
	}
	d, ok = hoverElsewhere(t, "Java", main, "show", 0)
	if !ok || d.Line != 11 || !strings.Contains(d.Info.Title, "show") || !strings.Contains(strings.Join(d.Info.Lines, "\n"), "model/Person.java") {
		t.Fatalf("show: %+v %v", d, ok)
	}
	if _, ok := hoverElsewhere(t, "Java", main, "String", 0); ok {
		t.Error("found a name that is nowhere")
	}
}

// Python: a function of another module (import m; m.f()) and a name from
// "from m import X"; JavaScript: a class from another file; Go: the same package.
func TestProjectOthers(t *testing.T) {
	root := t.TempDir()
	writeProj(t, root, map[string]string{
		"main.py":     "import util\nfrom shapes import Circle\n\nprint(util.area(2))\nc = Circle(3)\n",
		"util.py":     "def area(r):\n    \"\"\"the area\"\"\"\n    return 3.14 * r * r\n",
		"shapes.py":   "class Circle:\n    def __init__(self, r):\n        self.r = r\n",
		"web/app.js":  "import { Cart } from './cart.js';\nconst c = new Cart();\nc.add(1);\n",
		"web/cart.js": "export class Cart {\n  constructor() { this.items = []; }\n  add(x) { this.items.push(x); }\n}\n",
		"g/main.go":   "package main\n\nfunc main() {\n\tprintln(double(2))\n}\n",
		"g/util.go":   "package main\n\nfunc double(x int) int { return x * 2 }\n",
	})
	for _, c := range []struct {
		lang, file, at string
		line           int
		want           string
	}{
		{"Python", "main.py", "area", 0, "util.py"},
		{"Python", "main.py", "Circle(", 0, "shapes.py"},
		{"JavaScript", "web/app.js", "Cart()", 0, "cart.js"},
		{"Go", "g/main.go", "double", 2, "util.go"},
	} {
		d, ok := hoverElsewhere(t, c.lang, filepath.Join(root, filepath.FromSlash(c.file)), c.at, 0)
		if !ok || !strings.HasSuffix(d.Path, c.want) || d.Line != c.line {
			t.Errorf("%s %s: %+v %v", c.lang, c.at, d, ok)
		}
	}
}
