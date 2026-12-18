package core

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A file in a package is compiled from where the packages start, so the
// classes of other packages (week25.model.Person) are found.
func TestJavaSourceRoot(t *testing.T) {
	root := t.TempDir()
	write := func(rel, s string) string {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(s), 0o644)
		return p
	}
	main := write("week25/app/Main.java", "package week25.app;\n\nimport week25.model.Person;\n\nclass Main {\n    public static void main(String[] args) {\n        Person p = new Person(\"mikami\", 30);\n        p.show();\n    }\n}\n")
	write("week25/model/Person.java", "package week25.model;\n\npublic class Person {\n    String name; int age;\n    public Person(String n, int a) { name = n; age = a; }\n    public void show() { System.out.println(name + \" \" + age); }\n}\n")
	plain := write("solo/A.java", "class A {}\n")
	wrong := write("x/B.java", "package other.pkg;\nclass B {}\n")
	if got := JavaSourceRoot(main); got != root {
		t.Errorf("root %q, want %q", got, root)
	}
	if got := JavaSourceRoot(plain); got != filepath.Dir(plain) {
		t.Errorf("no package: %q", got)
	}
	if got := JavaSourceRoot(wrong); got != filepath.Dir(wrong) {
		t.Errorf("package not matching the folders: %q", got)
	}
	javac, java := lookTool("javac"), lookTool("java")
	if javac == "" || java == "" {
		t.Skip("no JDK")
	}
	out := t.TempDir()
	if b, err := exec.Command(javac, "-encoding", "UTF-8", "-d", out, "-sourcepath", JavaSourceRoot(main), main).CombinedOutput(); err != nil {
		t.Fatalf("javac: %v\n%s", err, b)
	}
	b, err := exec.Command(java, "-cp", out, "week25.app.Main").CombinedOutput()
	if err != nil || strings.TrimSpace(string(b)) != "mikami 30" {
		t.Fatalf("java: %v %q", err, b)
	}
}
