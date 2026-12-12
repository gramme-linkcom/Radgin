package core

import "testing"

func TestLintYAML(t *testing.T) {
	ok := map[string]string{
		"basics":                "# c\nname: x\nlist:\n  - a\n  - b: 1\n    c: 2\n  - b: 3\n    c: 4\nnested:\n  k: v # tail\n  url: http://x:8080/p\n  time: 12:30:00\n  win: C:\\dir\n",
		"quotes":                "a: \"x: y\"\nb: 'it''s: ok'\nc: \"multi\n  line\"\n\"quoted key\": 1\n",
		"flow":                  "a: [1, 2, {b: c}]\nb: {x: 1,\n  y: [2,\n  3]}\nc: []\n",
		"block":                 "run: |\n  echo \"a: b\"\n  if [ x ]; then\n    echo hi\n  fi\nnext: >-\n  folded: text\n  more\nlast: 1\n",
		"dash":                  "steps:\n- name: a\n  run: x\n- name: b\n  run: y\n",
		"docs":                  "---\na: 1\n---\na: 2\n...\n",
		"anchors":               "base: &b\n  x: 1\nuse:\n  <<: *b\n  y: 2\nother: *b\nt: !!str 5\n",
		"empty":                 "",
		"comment":               "# only\n\n",
		"compose":               "services:\n  web:\n    image: \"nginx:latest\"\n    ports:\n      - \"80:80\"\n    environment:\n      - KEY=value\n    command: [\"a\", \"b\"]\n",
		"actions":               "on:\n  push:\n    branches: [ main ]\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - uses: actions/checkout@v4\n      - name: Build\n        run: go build ./...\n        env:\n          X: ${{ secrets.X }}\n",
		"multi plain":           "desc: some text\n  that goes on\n  over lines\nk: v\n",
		"colon in key tail":     "a:b: c\nd: e:f\n",
		"list of block scalars": "notes:\n  - |\n    key: value\n    a: b: c\n  - >-\n    more: text\n  - plain\n",
		"sibling lists":         "a:\n  - x: 1\n  - x: 2\nb:\n  - x: 1\n",
	}
	for name, src := range ok {
		if ds := lintYAML(src); len(ds) != 0 {
			t.Errorf("valid %s: %+v", name, ds)
		}
	}
	bad := []struct {
		name, src string
		line      int
		contains  string
	}{
		{"tab indent", "a:\n\tb: 1\n", 2, "タブ"},
		{"colon in a plain value", "run: echo \"a: b\"\n", 1, "':'"},
		{"colon at the end of a value", "a: b c:\n", 1, "':'"},
		{"unclosed double quote", "a: \"abc\nb: 1\n", 1, "引用符"},
		{"unclosed single quote", "a: 'abc\n", 1, "引用符"},
		{"unclosed flow", "a: [1, 2\nb: 1\n", 1, "括弧"},
		{"flow mismatch", "a: [1, 2}\n", 1, "閉じています"},
		{"duplicate key", "a: 1\nb: 2\na: 3\n", 3, "重複"},
		{"duplicate key in a nested map", "x:\n  a: 1\n  a: 2\n", 3, "重複"},
		{"duplicate key in a list item", "- a: 1\n  a: 2\n", 2, "重複"},
		{"no colon", "a: 1\nb\nc: 2\n", 2, "':'"},
		{"text after a quote", "a: \"x\" y\n", 1, "余計"},
		{"at sign", "a: @foo\n", 1, "引用符"},
	}
	for _, c := range bad {
		ds := lintYAML(c.src)
		if !hasDiag(ds, c.line, c.contains, "error") {
			t.Errorf("%s: got %+v, want line %d %q", c.name, ds, c.line, c.contains)
		}
	}
}
