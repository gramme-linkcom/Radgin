package core

import (
	"strings"
	"testing"
)

func TestCleanupPython(t *testing.T) {
	src := "import os, sys\nimport numpy as np\nfrom typing import List, Dict  \nfrom collections import *\nimport json  # noqa\nimport re\n\ndef f(x: List[int]):   \n    print(sys.argv)\n    return re.compile('a')\n\n\n"
	out, removed := Cleanup("a.py", src)
	want := "import sys\nfrom typing import List\nfrom collections import *\nimport json  # noqa\nimport re\n\ndef f(x: List[int]):\n    print(sys.argv)\n    return re.compile('a')\n"
	if out != want {
		t.Errorf("got:\n%q\nwant:\n%q", out, want)
	}
	if strings.Join(removed, ",") != "os,numpy as np,Dict" {
		t.Errorf("removed %v", removed)
	}
	if o, _ := Cleanup("pkg/__init__.py", "import os\n"); o != "import os\n" {
		t.Errorf("__init__.py re-exports: %q", o)
	}
}

func TestCleanupGo(t *testing.T) {
	src := "package a\n\nimport (\n\t\"fmt\"\n\t\"os\"\n\t_ \"embed\"\n\tx \"net/url\"\n\t\"github.com/foo/go-bar\"\n\t\"math/rand/v2\"\n)\n\nfunc f() { fmt.Println(rand.IntN(3)) } \n"
	out, removed := Cleanup("a.go", src)
	if strings.Contains(out, `"os"`) || strings.Contains(out, "net/url") {
		t.Errorf("unused imports stayed:\n%s", out)
	}
	for _, keep := range []string{`"fmt"`, `_ "embed"`, "go-bar", "math/rand/v2"} {
		if !strings.Contains(out, keep) {
			t.Errorf("%s was removed:\n%s", keep, out)
		}
	}
	if strings.Join(removed, ",") != "os,net/url" {
		t.Errorf("removed %v", removed)
	}
	if !strings.HasSuffix(out, "}\n") {
		t.Errorf("trailing blank: %q", out[len(out)-5:])
	}
	// one-line import
	o2, r2 := Cleanup("b.go", "package b\n\nimport \"os\"\n\nfunc g() {}\n")
	if strings.Contains(o2, "import") || len(r2) != 1 {
		t.Errorf("single import: %q %v", o2, r2)
	}
}

func TestCleanupJavaAndOthers(t *testing.T) {
	src := "import java.util.List;\nimport java.util.Map;\nimport static java.lang.Math.*;\nimport java.io.*;\n\nclass A { List<String> l; }\n"
	out, removed := Cleanup("A.java", src)
	if strings.Contains(out, "java.util.Map") || !strings.Contains(out, "java.util.List") || !strings.Contains(out, "static") || !strings.Contains(out, "java.io.*") {
		t.Errorf("java:\n%s", out)
	}
	if len(removed) != 1 || removed[0] != "java.util.Map" {
		t.Errorf("removed %v", removed)
	}
	// markdown keeps its line breaks, CRLF stays CRLF
	if o, _ := Cleanup("a.md", "a  \nb\n"); o != "a  \nb\n" {
		t.Errorf("markdown: %q", o)
	}
	if o, _ := Cleanup("a.txt", "a \r\nb\t\r\n\r\n"); o != "a\r\nb\r\n" {
		t.Errorf("crlf: %q", o)
	}
	if o, _ := Cleanup("a.txt", ""); o != "" {
		t.Errorf("empty: %q", o)
	}
}
