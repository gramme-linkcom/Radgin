package core

import (
	"strings"
	"testing"
)

func TestLintXML(t *testing.T) {
	ok := []string{
		"<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<a x=\"1\"><b/><c>t &amp; u &#38; &#x26;</c><!-- c --><![CDATA[<x>]]></a>\n",
		"<Project Sdk=\"Microsoft.NET.Sdk\"><PropertyGroup><X>1</X></PropertyGroup></Project>",
		"<svg xmlns=\"http://www.w3.org/2000/svg\" xmlns:xlink=\"http://www.w3.org/1999/xlink\"><use xlink:href=\"#a\"/></svg>",
		"<?xml version=\"1.0\" encoding=\"Shift_JIS\"?><a>あ</a>",
		"<!DOCTYPE note [<!ENTITY w \"x\">]><note>t</note>",
		"",
	}
	for _, src := range ok {
		if ds := lintXML(src); len(ds) != 0 {
			t.Errorf("valid %q: %+v", src, ds)
		}
	}
	bad := []struct {
		src      string
		line     int
		contains string
	}{
		{"<a>\n<b>\n</a>\n", 3, "closed by"},
		{"<a>\n<b></b>\n", 3, "途中で終わって"},
		{"<a x=1/>\n", 1, ""},
		{"<a>\n  </b>\n</a>\n", 2, "closed by"},
		{"<a>t & u</a>", 1, "&amp;"},
		{"</a>", 1, "対応する開始タグ"},
	}
	for _, c := range bad {
		ds := lintXML(c.src)
		if len(ds) != 1 || ds[0].Line != c.line || !strings.Contains(ds[0].Message, c.contains) {
			t.Errorf("%q: got %+v, want line %d %q", c.src, ds, c.line, c.contains)
		}
	}
}

func TestLintHTML(t *testing.T) {
	ok := []string{
		"<!DOCTYPE html>\n<html>\n<head><meta charset=\"utf-8\"><title>t < 3</title><style>a > b { }</style></head>\n<body>\n<p>one\n<p>two\n<ul><li>a<li>b</ul>\n<img src=\"x\"><br/><input value='a>b'>\n<script>if (a < b) { x = \"</div>\"; }</script>\n<table><tr><td>1<td>2<tr><td>3</table>\n<!-- <div> --><select><option>a<option>b</select></body></html>\n",
		"<div class=\"a\" data-x='1'><span>t</span></div>",
		"<a href=\"{{ url_for('x') }}\">{% if a %}x{% endif %}</a>",
		"<p>a</p></p>",
		"1 < 2 and 3 > 2 <3",
		"",
	}
	for _, src := range ok {
		if ds := lintHTML(src); len(ds) != 0 {
			t.Errorf("valid %q: %+v", src, ds)
		}
	}
	bad := []struct {
		src      string
		line     int
		contains string
		sev      string
	}{
		{"<div>\n<span>\n</div>\n", 2, "<span> が閉じられていません", "warning"},
		{"<div>\n</span>\n</div>", 2, "</span> に対応する", "warning"},
		{"<div>\n<b>x", 1, "<div> が閉じられていません", "warning"},
		{"<!-- never closed\n<p>", 1, "コメント", "error"},
		{"<a href=\"x>t</a>", 1, "引用符", "error"},
		{"<div class=\"a\"", 1, "閉じていません", "error"},
		{"<script>\nvar a = 1;\n", 1, "<script> が閉じられていません", "warning"},
	}
	for _, c := range bad {
		ds := lintHTML(c.src)
		if !hasDiag(ds, c.line, c.contains, c.sev) {
			t.Errorf("%q: got %+v, want line %d %q (%s)", c.src, ds, c.line, c.contains, c.sev)
		}
	}
}

func TestLintCSS(t *testing.T) {
	ok := []string{
		"@charset \"utf-8\";\n@import url(foo.css);\n@import url(\"a;b.css\");\n:root { --a: 1; --b: { x: y }; }\n/* { */\na, b:hover > c::before { color: red; background: url(data:image/png;base64,AAA=) no-repeat }\n@media (min-width: 1px) { a { b: c } .d { e: f; } }\n.n { &:hover { color: red; } .m { x: y } }\n@font-face { font-family: \"a\"; src: url(a.woff2) format(\"woff2\"), url(b.woff) }\n",
		"a{b:c}",
		"",
		"h1 { content: \"}\" ; font: 12px/1 \"a;b\"; }",
	}
	for _, src := range ok {
		if ds := lintCSS(src); len(ds) != 0 {
			t.Errorf("valid %q: %+v", src, ds)
		}
	}
	bad := []struct {
		src      string
		line     int
		contains string
		sev      string
	}{
		{"a {\n  color: red;\n", 1, "'{' が閉じていません", "error"},
		{"a { color: red }\n}\n", 2, "対応する開き括弧", "error"},
		{"a {\n  color red;\n}", 2, "':'", "warning"},
		{"/* never\na { }", 1, "コメント", "error"},
		{"a { content: \"abc\n; }", 1, "文字列", "error"},
		{"a { b: calc(1px + (2px) }", 1, "'(' を '}' で閉じています", "error"},
		{"a { background: url(x.png }", 1, "'(' が閉じていません", "error"},
	}
	for _, c := range bad {
		ds := lintCSS(c.src)
		if !hasDiag(ds, c.line, c.contains, c.sev) {
			t.Errorf("%q: got %+v, want line %d %q (%s)", c.src, ds, c.line, c.contains, c.sev)
		}
	}
}

// hasDiag: one of ds is on the line, with the severity and the text.
func hasDiag(ds []Diagnostic, line int, contains, sev string) bool {
	for _, d := range ds {
		if d.Line == line && d.Severity == sev && strings.Contains(d.Message, contains) {
			return true
		}
	}
	return false
}
