package core

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var testOld = time.Unix(1700000000, 0) // older than the .class next to it

// javac's marks follow the files as they are now: the "package" line written
// after the file was opened (its check is chosen once), a class of another
// file made public, and a stale .class left next to a source.
func TestJavacFollowsTheProject(t *testing.T) {
	if lookTool("javac") == "" {
		t.Skip("no JDK")
	}
	root := filepath.Join(t.TempDir(), "project") // ASCII: on an English Windows javac takes no Japanese path
	write := func(rel, s string) string {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	open := func(path string) func() []Diagnostic {
		for _, r := range New().LintPlans(path) {
			if r.Name == "javac" {
				return func() []Diagnostic {
					t.Helper()
					b, _ := os.ReadFile(path)
					ds, err := r.Run(context.Background(), string(b))
					if err != nil {
						t.Fatal(err)
					}
					return ds
				}
			}
		}
		t.Fatal("javac was not chosen")
		return nil
	}
	const rect = "import base.Shape;\n\npublic class Rectangle extends Shape {\n    @Override\n    public double area() { return 2; }\n}\n"
	write("base/Shape.java", "package base;\n\npublic class Shape {\n    protected double area() { return 0; }\n}\n")

	path := write("model/Rectangle.java", rect) // opened before it has its package
	check := open(path)
	if ds := check(); len(ds) == 0 {
		t.Fatal("no package: base should not be found")
	}
	write("model/Rectangle.java", "package model;\n\n"+rect)
	if ds := check(); len(ds) != 0 {
		t.Errorf("the package was written, still %+v", ds)
	}

	check = open(write("Main.java", "import model.Circle;\n\nclass Main {\n    Circle c = new Circle();\n}\n"))
	write("model/Circle.java", "package model;\n\nclass Circle {\n    Circle() {}\n}\n")
	if ds := check(); len(ds) == 0 {
		t.Fatal("Circle is not public: no mark")
	}
	write("model/Circle.java", "package model;\n\npublic class Circle {\n    public Circle() {}\n}\n")
	write("model/Circle.class", "not a class this JDK reads")
	if err := os.Chtimes(filepath.Join(root, "model", "Circle.java"), testOld, testOld); err != nil {
		t.Fatal(err)
	}
	if ds := check(); len(ds) != 0 {
		t.Errorf("Circle is public now, still %+v", ds)
	}
}
