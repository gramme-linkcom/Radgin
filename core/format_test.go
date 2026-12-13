package core

import (
	"errors"
	"strings"
	"testing"
)

func TestFormatGo(t *testing.T) {
	out, err := Format("a.go", "package main\nfunc  main( ){\nx:=1\n_=x}\n")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "func main() {\n\tx := 1\n") {
		t.Errorf("gofmt output:\n%s", out)
	}
	if _, err := Format("a.go", "package main\nfunc ("); err == nil || errors.Is(err, ErrNoFormatter) {
		t.Errorf("a syntax error should be reported: %v", err)
	}
}

func TestFormatJSON(t *testing.T) {
	out, err := Format("a.json", `{"b":[1,2],"a":{"x":null}}`)
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"b\": [\n    1,\n    2\n  ],\n  \"a\": {\n    \"x\": null\n  }\n}\n"
	if out != want {
		t.Errorf("got\n%s", out)
	}
	if _, err := Format("a.json", `{"a":`); err == nil {
		t.Error("invalid json formatted")
	}
}

func TestFormatNone(t *testing.T) {
	if _, err := Format("notes.txt", "x"); !errors.Is(err, ErrNoFormatter) {
		t.Errorf("txt: %v", err)
	}
	if CanFormat("a.go") != true || CanFormat("a.txt") {
		t.Error("CanFormat")
	}
	if FormatHint("a.py") == "" || FormatHint("a.txt") != "" {
		t.Error("FormatHint")
	}
}
