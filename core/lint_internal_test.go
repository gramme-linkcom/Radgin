package core

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// The checkers of the editor's own are in the table for their extensions.
func TestInternalCheckersAreRegistered(t *testing.T) {
	a := New()
	cases := map[string]string{
		"a.toml": "TOML", "a.yml": "YAML", "a.yaml": "YAML", "a.xml": "XML", "a.svg": "XML", "a.csproj": "XML",
		"a.html": "HTML", "a.htm": "HTML", "a.css": "CSS", "a.ps1": "PowerShell", "a.sql": "SQL", "a.json": "JSON",
	}
	dir := t.TempDir()
	for file, want := range cases {
		runs := a.LintPlans(filepath.Join(dir, file))
		if len(runs) != 1 || runs[0].Name != want {
			t.Errorf("%s: want one run of %s, got %+v", file, want, runs)
		}
	}
	// a shell script: ShellCheck if it is installed, else the structure
	runs := a.LintPlans(filepath.Join(dir, "a.sh"))
	if len(runs) != 1 || (runs[0].Name != "ShellCheck" && runs[0].Name != "シェル構文") {
		t.Errorf("a.sh: %+v", runs)
	}
}

// What a checker finds comes back with the file's line and column.
func TestInternalCheckersRun(t *testing.T) {
	a := New()
	dir := t.TempDir()
	for file, src := range map[string]string{
		"a.toml": "a = 1\na = 2\n",
		"a.yml":  "a: 1\na: 2\n",
		"a.xml":  "<a><b></a>",
		"a.html": "<div><p>x</div></span>",
		"a.css":  "a { color: red;",
		"a.ps1":  "if ($a) {\n",
		"a.sql":  "SELECT (1\n",
	} {
		runs := a.LintPlans(filepath.Join(dir, file))
		if len(runs) != 1 {
			t.Fatalf("%s: %+v", file, runs)
		}
		ds, err := runs[0].Run(context.Background(), src)
		if err != nil || len(ds) == 0 {
			t.Errorf("%s: %+v %v", file, ds, err)
		}
	}
}

// A huge text is left alone, and a checker that fails cannot take the
// editor down.
func TestInternalCheckersAreGuarded(t *testing.T) {
	tool := &LintTool{Name: "x"}
	big := tool.newRun("", nil, "", true, "a.sql")
	big.fn = func(string) []Diagnostic { t.Error("a huge text was read"); return nil }
	if ds, err := big.Run(context.Background(), strings.Repeat("a", lintInternalMax+1)); err != nil || len(ds) != 0 {
		t.Errorf("huge: %+v %v", ds, err)
	}
	bad := tool.newRun("", nil, "", true, "a.sql")
	bad.fn = func(string) []Diagnostic { panic("boom") }
	if ds, err := bad.Run(context.Background(), "x"); err != nil || len(ds) != 0 {
		t.Errorf("panic: %+v %v", ds, err)
	}
}
