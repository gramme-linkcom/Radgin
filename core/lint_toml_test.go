package core

import (
	"strings"
	"testing"
)

func TestLintTOML(t *testing.T) {
	valid := map[string]string{
		"basics":  "# c\ntitle = \"TOML\" # tail\nint = 1_000\nhex = 0xDEAD_beef\noct = 0o755\nbin = 0b1101\nflt = -3.14e+2\nb = true\ninf = +inf\nnan = nan\n",
		"dates":   "a = 1979-05-27T07:32:00Z\nb = 1979-05-27 07:32:00-07:00\nc = 1979-05-27\nd = 07:32:00.999\ne = 1979-05-27T07:32:00\n",
		"strings": "a = \"q\\\"\\u00e9\\U0001F600 \\n\"\nb = 'C:\\path'\nc = \"\"\"\nline1 \\\n  line2\"\"\"\nd = '''\nraw \\n\n'''\ne = \"\"\"x\"\"\"\"\n",
		"arrays":  "a = [1, 2,\n  3, # c\n]\nb = [[1, 2], [\"a\"]]\nc = []\nd = [ { x = 1 }, { x = 2 } ]\n",
		"tables":  "[a]\nx = 1\n[a.b]\ny = 2\n[\"quoted key\".'lit']\nz = 3\n[[p]]\nn = 1\n[[p]]\nn = 2\n[p.sub]\nk = 1\n",
		"dotted":  "a.b.c = 1\na.b.d = 2\nfruit.apple.color = \"red\"\n[x]\ny.z = 1\n",
		"inline":  "p = { x = 1, y = { z = 2 }, \"a b\" = 3 }\nq = {}\nr = { a.b = 1 }\n",
		"after":   "[b.c]\n[b]\nk = 1\n",
		"empty":   "",
		"crlf":    "a = 1\r\nb = \"x\"\r\n",
		"cargo":   "[package]\nname = \"x\"\nversion = \"0.1.0\"\nedition = \"2021\"\n\n[dependencies]\nserde = { version = \"1\", features = [\"derive\"] }\nrand = \"0.8\"\n\n[target.'cfg(windows)'.dependencies]\nwinapi = \"0.3\"\n",
	}
	for name, src := range valid {
		if ds := lintTOML(src); len(ds) != 0 {
			t.Errorf("valid %s: %+v", name, ds)
		}
	}
	bad := []struct {
		name, src string
		line      int
		contains  string
	}{
		{"no equals", "a 1\n", 1, "'='"},
		{"no value", "a =\n", 1, "値"},
		{"unquoted string", "a = hello\n", 1, "読めません"},
		{"unclosed string", "a = \"x\nb = 1\n", 1, "閉じていません"},
		{"duplicate key", "a = 1\nb = 2\na = 3\n", 3, "重複"},
		{"duplicate table", "[a]\nx = 1\n[a]\ny = 2\n", 3, "重複"},
		{"table over a key", "a = 1\n[a]\n", 2, "重複"},
		{"dotted then header", "[fruit]\napple.color = 1\n[fruit.apple]\n", 3, "重複"},
		{"key under a value", "a = 1\n[a.b]\n", 2, "表ではありません"},
		{"inline table extended", "a = { x = 1 }\n[a.y]\n", 2, "表ではありません"},
		{"leading zero", "a = 0123\n", 1, "読めません"},
		{"bad escape", "a = \"\\q\"\n", 1, "エスケープ"},
		{"short unicode escape", "a = \"\\u12\"\n", 1, "16進数"},
		{"trailing comma in inline table", "a = { x = 1, }\n", 1, "インライン"},
		{"unclosed array", "a = [1, 2\nb = 1\n", 2, ""},
		{"text after value", "a = 1 2\n", 1, "余計"},
		{"unclosed header", "[a\n", 1, "']'"},
		{"bad date", "a = 1979-5-27\n", 1, "読めません"},
		{"unclosed multiline", "a = \"\"\"abc\nb = 1\n", 1, "閉じていません"},
		{"mixed key", "a.b = 1\na = 2\n", 2, "重複"},
	}
	for _, c := range bad {
		ds := lintTOML(c.src)
		if len(ds) == 0 || ds[0].Line != c.line || !strings.Contains(ds[0].Message, c.contains) {
			t.Errorf("%s: got %+v, want line %d with %q", c.name, ds, c.line, c.contains)
		}
	}
}
