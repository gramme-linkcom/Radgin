package core

import (
	"context"
	"os/exec"
	"testing"
)

func TestCheck(t *testing.T) {
	skipTimedOnCI(t)
	if _, err := exec.LookPath("g++"); err != nil {
		t.Skip("g++ not installed")
	}
	e := New()
	src := "#include <bits/stdc++.h>\nusing namespace std;\nint main() {\n    int unused;\n    undefined_name = 1;\n}\n"
	ds, err := e.Check(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	var errLine, warnLine int
	for _, d := range ds {
		switch d.Severity {
		case "error":
			errLine = d.Line
		case "warning":
			warnLine = d.Line
		}
	}
	if errLine != 5 || warnLine != 4 {
		t.Fatalf("got %+v", ds)
	}
	ds, err = e.Check(context.Background(), "int main() { return 0; }\n")
	if err != nil || len(ds) != 0 {
		t.Fatalf("clean source: %+v %v", ds, err)
	}
}
