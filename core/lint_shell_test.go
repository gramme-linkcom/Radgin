package core

import "testing"

func TestLintShell(t *testing.T) {
	ok := map[string]string{
		"basics":           "#!/bin/bash\nset -e\nx=1\nif [ \"$x\" = 1 ]; then\n  echo \"yes $(date)\"\nelif [[ $x == 2 && -n $y ]]; then\n  echo no\nelse\n  echo `date`\nfi\n",
		"loops":            "for i in 1 2 3; do echo $i; done\nwhile read -r l; do\n  echo \"$l\"\ndone < file\nuntil false; do break; done\nfor ((i=0; i<3; i++)); do echo $i; done\nfor f; do :; done\n",
		"case":             "case \"$1\" in\n  a|b) echo ab ;;\n  (c) echo c;;\n  *) if true; then echo x; fi\n     ;;\nesac\ncase $x in a) echo a;; esac\ncase $y in\n  x) echo x\nesac\n",
		"funcs":            "f() { echo hi; }\nfunction g {\n  echo g\n}\nh()\n{\n  local x=1\n}\n",
		"heredoc":          "cat <<EOF\nif this is text\n  fi done esac '\nEOF\ncat <<-'END' > out\n\tquote \" ' ` $( \n\tEND\necho after\nwhile read l; do echo $l; done <<< \"a b\"\n",
		"quotes":           "echo 'it'\"'\"'s' \"a 'b' $(echo \"nested \\\"q\\\"\")\" \\' $'a\\'b' ${x:-\"d e\"} ${#a[@]}\n",
		"arrays":           "a=(1 2 3)\nb+=(4)\nm=(\n  x\n  y\n)\necho \"${a[@]}\" $((1 + 2)) $(( (1+2) * 3 ))\n",
		"subshell":         "(cd /tmp && ls)\nx=$(cd /tmp; pwd)\ndiff <(sort a) <(sort b)\n{ echo a; echo b; } > f\n",
		"reserved as args": "echo fi done esac then else do }\ngrep -r if .\nx=if\n",
		"continuation":     "echo a \\\n  b \\\n  c\nif true \\\n  && true; then :; fi\n",
		"pipes":            "a | b |& c &\nd && e || f\n! true\ntime ls\nFOO=1 BAR=2 cmd\n",
		"cond":             "[[ $a < $b ]] && echo lt\nif [[ ( $a == 1 ) || $b == 2 ]]; then :; fi\n",
		"comments":         "# if\necho a # fi (\n#!shebang\n",
		"empty":            "",
	}
	for name, src := range ok {
		if ds := lintShell(src); len(ds) != 0 {
			t.Errorf("valid %s: %+v", name, ds)
		}
	}
	bad := []struct {
		name, src string
		line      int
		contains  string
	}{
		{"if without fi", "if true; then\n  echo a\n", 1, "'fi'"},
		{"fi alone", "echo a\nfi\n", 2, "'fi'"},
		{"done alone", "done\n", 1, "'done'"},
		{"loop without done", "for i in 1 2; do\n  echo $i\n", 1, "'done'"},
		{"case without esac", "case $x in\n  a) echo a;;\n", 1, "'esac'"},
		{"esac alone", "esac\n", 1, "'esac'"},
		{"unclosed brace", "f() {\n  echo\n", 1, "'}'"},
		{"stray brace", "echo a\n}\n", 2, "'}'"},
		{"unclosed single quote", "echo 'abc\necho def\n", 1, "'"},
		{"unclosed double quote", "echo \"abc\n", 1, "\""},
		{"unclosed $(", "x=$(echo a\n", 1, "'('"},
		{"unclosed heredoc", "cat <<EOF\nline\n", 1, "EOF"},
		{"stray paren", "echo a)\n", 1, "')'"},
		{"unclosed subshell", "(echo a\n", 1, "')'"},
		{"then without if", "then\n", 1, "'then'"},
		{"do without loop", "do\n", 1, "'do'"},
		{"unclosed backtick", "x=`date\n", 1, "`"},
	}
	for _, c := range bad {
		if ds := lintShell(c.src); !hasDiag(ds, c.line, c.contains, "error") {
			t.Errorf("%s: got %+v, want line %d %q", c.name, ds, c.line, c.contains)
		}
	}
}
