package sense

import (
	"strings"
	"testing"
)

// apply puts the fix into src the way the editor does
func apply(src string, f ImportFix) string {
	r := []rune(src)
	return string(r[:f.At]) + f.Text + string(r[f.At:])
}

func TestFixImport(t *testing.T) {
	cases := []struct {
		name, lang, src, word, qual string
		want                        string // the whole file afterwards; "" for no fix
	}{
		{"cpp: after the last include", "C++", "#include <iostream>\n#include <map>\n\nint main() {}\n", "vector", "std::",
			"#include <iostream>\n#include <map>\n#include <vector>\n\nint main() {}\n"},
		{"cpp: no include yet", "C++", "int main() {}\n", "vector", "std::",
			"#include <vector>\n\nint main() {}\n"},
		{"cpp: below a comment and pragma once", "C++", "// my solution\n#pragma once\n\nint f();\n", "sort", "std::",
			"// my solution\n#pragma once\n\n#include <algorithm>\n\nint f();\n"},
		{"cpp: bare name needs using namespace std", "C++", "using namespace std;\nint main() { vector<int> v; }\n", "vector", "",
			"#include <vector>\n\nusing namespace std;\nint main() { vector<int> v; }\n"},
		{"cpp: bare name without it", "C++", "int main() { vector<int> v; }\n", "vector", "", ""},
		{"cpp: already included", "C++", "#include <vector>\nint main() {}\n", "vector", "std::", ""},
		{"cpp: the catch-all header covers it", "C++", "#include <bits/stdc++.h>\nint main() {}\n", "vector", "std::", ""},
		{"cpp: C name needs no std", "C++", "#include <iostream>\nint main() { printf(\"a\"); }\n", "printf", "",
			"#include <iostream>\n#include <cstdio>\nint main() { printf(\"a\"); }\n"},
		{"cpp: C header is enough", "C++", "#include <stdio.h>\nint main() {}\n", "printf", "", ""},
		{"cpp: include guard", "C++", "#ifndef A_H\n#define A_H\nint f();\n#endif\n", "string", "std::",
			"#ifndef A_H\n#define A_H\n#include <string>\n\nint f();\n#endif\n"},
		{"c: stdlib", "C", "#include <stdio.h>\nint main() { malloc(1); }\n", "malloc", "",
			"#include <stdio.h>\n#include <stdlib.h>\nint main() { malloc(1); }\n"},
		{"c: std:: is not C", "C", "int main() {}\n", "vector", "std::", ""},

		{"py: module", "Python", "x = 1\nprint(math.pi)\n", "math", "", "import math\n\nx = 1\nprint(math.pi)\n"},
		{"py: after the imports", "Python", "import sys\nfrom os import path\n\nx = deque()\n", "deque", "",
			"import sys\nfrom os import path\nfrom collections import deque\n\nx = deque()\n"},
		{"py: after a docstring and comments", "Python", "#!/usr/bin/env python3\n\"\"\"Solve it.\n\nMore.\"\"\"\nx = 1\n", "heappush", "",
			"#!/usr/bin/env python3\n\"\"\"Solve it.\n\nMore.\"\"\"\n\nfrom heapq import heappush\nx = 1\n"},
		{"py: a multi-line import", "Python", "from math import (\n    gcd,\n    sqrt,\n)\nx = 1\n", "deque", "",
			"from math import (\n    gcd,\n    sqrt,\n)\nfrom collections import deque\nx = 1\n"},
		{"py: already imported by name", "Python", "from collections import deque, Counter\n", "Counter", "", ""},
		{"py: already imported in a block", "Python", "from math import (\n    gcd,\n    sqrt,\n)\n", "sqrt", "", ""},
		{"py: module already imported", "Python", "import os, math\n", "math", "", ""},
		{"py: defined here", "Python", "def deque():\n    pass\n", "deque", "", ""},
		{"py: alias", "Python", "x = np.zeros(3)\n", "np", "", "import numpy as np\n\nx = np.zeros(3)\n"},
		{"py: a member of something", "Python", "x = a.deque\n", "deque", ".", ""},

		{"java: after the imports", "Java", "import java.util.List;\n\npublic class Main {}\n", "Scanner", "",
			"import java.util.List;\nimport java.util.Scanner;\n\npublic class Main {}\n"},
		{"java: after the package", "Java", "package a.b;\n\npublic class Main {}\n", "ArrayList", "",
			"package a.b;\n\nimport java.util.ArrayList;\n\npublic class Main {}\n"},
		{"java: nothing yet", "Java", "public class Main {}\n", "BigInteger", "",
			"import java.math.BigInteger;\n\npublic class Main {}\n"},
		{"java: wildcard covers it", "Java", "import java.util.*;\npublic class Main {}\n", "Scanner", "", ""},
		{"java: already imported", "Java", "import java.util.Scanner;\n", "Scanner", "", ""},
		{"java: java.lang needs none", "Java", "public class Main {}\n", "String", "", ""},
		{"java: its own class", "Java", "class Stack {}\npublic class Main {}\n", "Stack", "", ""},

		{"go: into the block", "Go", "package main\n\nimport (\n\t\"fmt\"\n)\n\nfunc main() {}\n", "strings", "",
			"package main\n\nimport (\n\t\"fmt\"\n\t\"strings\"\n)\n\nfunc main() {}\n"},
		{"go: after a single import", "Go", "package main\n\nimport \"fmt\"\n\nfunc main() {}\n", "sort", "",
			"package main\n\nimport \"fmt\"\nimport \"sort\"\n\nfunc main() {}\n"},
		{"go: no import yet", "Go", "package main\n\nfunc main() {}\n", "os", "",
			"package main\n\nimport \"os\"\n\nfunc main() {}\n"},
		{"go: a path with a slash", "Go", "package main\n\nfunc main() {}\n", "rand", "",
			"package main\n\nimport \"math/rand\"\n\nfunc main() {}\n"},
		{"go: already imported", "Go", "package main\n\nimport (\n\t\"strings\"\n)\n", "strings", "", ""},
		{"go: a variable of that name", "Go", "package main\n\nfunc main() {\n\tsort := 1\n\t_ = sort\n}\n", "sort", "", ""},

		{"rust: after the uses", "Rust", "use std::io;\n\nfn main() {}\n", "HashMap", "",
			"use std::io;\nuse std::collections::HashMap;\n\nfn main() {}\n"},
		{"rust: nothing yet", "Rust", "fn main() {}\n", "BTreeSet", "",
			"use std::collections::BTreeSet;\n\nfn main() {}\n"},
		{"rust: a use block", "Rust", "use std::collections::{\n    HashSet,\n    BTreeMap,\n};\nfn main() {}\n", "VecDeque", "",
			"use std::collections::{\n    HashSet,\n    BTreeMap,\n};\nuse std::collections::VecDeque;\nfn main() {}\n"},
		{"rust: already in a block", "Rust", "use std::collections::{HashSet, BTreeMap};\n", "BTreeMap", "", ""},
		{"rust: a glob", "Rust", "use std::collections::*;\n", "HashMap", "", ""},

		{"cs: after the usings", "C#", "using System;\n\nclass P {}\n", "List", "",
			"using System;\nusing System.Collections.Generic;\n\nclass P {}\n"},
		{"cs: nothing yet", "C#", "class P {}\n", "StringBuilder", "", "using System.Text;\n\nclass P {}\n"},
		{"cs: already", "C#", "using System.Text;\nclass P {}\n", "StringBuilder", "", ""},

		{"js: require", "JavaScript", "const x = 1;\nfs.readFileSync(0);\n", "fs", "",
			"const fs = require(\"fs\");\n\nconst x = 1;\nfs.readFileSync(0);\n"},
		{"js: esm when the file uses it", "JavaScript", "import path from \"path\";\nfs.x();\n", "fs", "",
			"import path from \"path\";\nimport fs from \"fs\";\nfs.x();\n"},
		{"ts: import", "TypeScript", "const a: number = 1;\n", "readline", "",
			"import readline from \"readline\";\n\nconst a: number = 1;\n"},
		{"js: already", "JavaScript", "const fs = require('fs');\n", "fs", "", ""},
		{"js: node: prefix", "JavaScript", "import fs from \"node:fs\";\n", "fs", "", ""},

		{"unknown language", "Lua", "x = 1\n", "vector", "std::", ""},
		{"unknown name", "Java", "class A {}\n", "Whatever", "", ""},
	}
	for _, c := range cases {
		f, ok := FixImport(c.lang, []rune(c.src), c.word, c.qual)
		if c.want == "" {
			if ok {
				t.Errorf("%s: got a fix %q", c.name, f.Text)
			}
			continue
		}
		if !ok {
			t.Errorf("%s: no fix", c.name)
			continue
		}
		if got := apply(c.src, f); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
		if strings.TrimSpace(f.Desc) == "" || strings.Contains(f.Desc, "\n") {
			t.Errorf("%s: description %q", c.name, f.Desc)
		}
	}
}

func TestFixImportMultibyte(t *testing.T) {
	// the offset is in runes: a Japanese comment before the line must not shift it
	src := "// 日本語のコメント\n#include <iostream>\nint main() {}\n"
	f, ok := FixImport("C++", []rune(src), "vector", "std::")
	if !ok {
		t.Fatal("no fix")
	}
	if got := apply(src, f); got != "// 日本語のコメント\n#include <iostream>\n#include <vector>\nint main() {}\n" {
		t.Errorf("%q", got)
	}
	// no newline at the end of the file
	f, _ = FixImport("C++", []rune("#include <map>"), "vector", "std::")
	if got := apply("#include <map>", f); got != "#include <map>\n#include <vector>\n" {
		t.Errorf("%q", got)
	}
	// CRLF files
	f, _ = FixImport("C++", []rune("#include <map>\r\nint x;\r\n"), "vector", "std::")
	if got := apply("#include <map>\r\nint x;\r\n", f); !strings.HasPrefix(got, "#include <map>\r\n#include <vector>\n") {
		t.Errorf("%q", got)
	}
}

func TestImportItems(t *testing.T) {
	src := []rune("import sys\nx = 1\n")
	var got []string
	for _, it := range ImportItems("Python", src, "col") {
		got = append(got, it.Label+" = "+it.Detail)
	}
	if strings.Join(got, "|") != "collections = import collections" {
		t.Errorf("py: %v", got)
	}
	if items := ImportItems("Python", []rune("import collections\n"), "col"); len(items) != 0 {
		t.Errorf("an imported module is offered again: %v", items)
	}
	if items := ImportItems("Go", []rune("package main\n"), "str"); len(items) != 2 || items[0].Label != "strconv" || items[1].Label != "strings" {
		t.Errorf("go: %v", items)
	}
	if ImportItems("Java", src, "Sca") != nil || ImportItems("Python", src, "c") != nil {
		t.Error("items where there should be none")
	}
}
