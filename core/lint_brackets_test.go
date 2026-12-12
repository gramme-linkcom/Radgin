package core

import "testing"

func TestLintPowerShell(t *testing.T) {
	ok := map[string]string{
		"basics":  "param([string]$a, [int]$b = 1)\n$x = @{ a = 1; b = @(1, 2) }\nif ($a -eq 'x') { Write-Host \"hi $($x.a) $a\" } else { return }\nforeach ($i in 1..3) { $i }\n",
		"strings": "$a = 'it''s'\n$b = \"say \"\"hi\"\" `\" $(Get-Date -Format \"yyyy\")\"\n$c = \"a(b\"\n$d = 'x)'\n",
		"here":    "$t = @\"\nline \" ( {\n\"@\n$u = @'\nraw ' (\n'@\nWrite-Host ok\n",
		"comment": "# it's a (comment\n<# block ( \" ' #>\nWrite-Host 1 # tail )\n",
		"var":     "${env:ProgramFiles(x86)}\\x\n$h = @{ 'a b' = 1 }\n$s = $arr[0]\n",
		"empty":   "",
	}
	for name, src := range ok {
		if ds := lintPowerShell(src); len(ds) != 0 {
			t.Errorf("valid %s: %+v", name, ds)
		}
	}
	bad := []struct {
		name, src string
		line      int
		contains  string
	}{
		{"unclosed brace", "if ($a) {\n  Write-Host 1\n", 1, "'{' が閉じていません"},
		{"unclosed paren", "Write-Host (1 + 2\n", 1, "'(' が閉じていません"},
		{"stray close", "Write-Host 1 }\n", 1, "'}'"},
		{"wrong close", "if ($a) {\n  (1 + 2}\n}\n", 2, "')'"},
		{"unclosed string", "$a = \"abc\nWrite-Host 1\n", 1, "文字列"},
		{"unclosed single", "$a = 'abc\n", 1, "文字列"},
		{"unclosed here", "$t = @\"\nabc\n", 1, "ヒアストリング"},
		{"unclosed block comment", "<# abc\nx\n", 1, "コメント"},
		{"unclosed subexpression", "\"a $(1 + 2\"\n", 1, "文字列"},
		{"unclosed subexpression 2", "$a = \"x $(Get-Date\n", 1, "'(' が閉じていません"},
	}
	for _, c := range bad {
		if ds := lintPowerShell(c.src); !hasDiag(ds, c.line, c.contains, "error") {
			t.Errorf("%s: got %+v, want line %d %q", c.name, ds, c.line, c.contains)
		}
	}
}

func TestLintSQL(t *testing.T) {
	ok := map[string]string{
		"basics":  "SELECT a, (b + 1) AS c FROM t WHERE x IN (1, 2) AND y = 'it''s' -- c )\n;\n/* ( */\nINSERT INTO t VALUES ('a;b', \"c(\", `d)`);\n",
		"tsql":    "SELECT [a b], [c] FROM #temp t WHERE t.[x] = 1;\n# not a comment: #temp\n",
		"pg":      "CREATE FUNCTION f() RETURNS int AS $$\nBEGIN\n  RETURN (1;\nEND $$ LANGUAGE plpgsql;\nSELECT $tag$ ' ( $tag$;\nSELECT a #> '{b}' FROM t;\n",
		"mysql":   "# a comment with a quote ' and (\nSELECT 'it\\'s' FROM t;\n",
		"windows": "SELECT 'C:\\' FROM t;\n",
		"empty":   "",
	}
	for name, src := range ok {
		if ds := lintSQL(src); len(ds) != 0 {
			t.Errorf("valid %s: %+v", name, ds)
		}
	}
	bad := []struct {
		name, src string
		line      int
		contains  string
	}{
		{"unclosed paren", "SELECT (a + 1\nFROM t;\n", 1, "'(' が閉じていません"},
		{"stray paren", "SELECT a) FROM t;\n", 1, "')'"},
		{"unclosed string", "SELECT 'abc FROM t;\nSELECT 1;\n", 1, "文字列"},
		{"unclosed comment", "/* abc\nSELECT 1;\n", 1, "コメント"},
		{"unclosed dollar", "SELECT $$abc;\n", 1, "ドル"},
		{"unclosed at the end", "SELECT (1\n", 1, "'(' が閉じていません"},
	}
	for _, c := range bad {
		if ds := lintSQL(c.src); !hasDiag(ds, c.line, c.contains, "error") {
			t.Errorf("%s: got %+v, want line %d %q", c.name, ds, c.line, c.contains)
		}
	}
}
