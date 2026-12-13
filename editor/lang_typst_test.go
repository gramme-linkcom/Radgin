package editor

import (
	"strings"
	"testing"
)

// kinds renders the colouring of one line as "text:kind" pieces for the
// parts that are not plain.
func typstPieces(line string, st uint8) (string, uint8) {
	rs := []rune(line)
	spans, next := lexTypst(rs, st, nil)
	names := map[tokKind]string{tkKeyword: "kw", tkType: "ty", tkString: "str", tkNumber: "num",
		tkComment: "cm", tkPreproc: "ref", tkFunc: "fn", tkPunct: "p"}
	var parts []string
	end := 0
	for _, s := range spans {
		if s.start != end { // spans must cover the line without a gap
			return "GAP at " + string(rs[end:s.start]), next
		}
		end = s.end
		if n, ok := names[s.kind]; ok {
			parts = append(parts, string(rs[s.start:s.end])+":"+n)
		}
	}
	if end != len(rs) {
		return "SHORT", next
	}
	return strings.Join(parts, " "), next
}

func TestLexTypst(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"= 見出し", "= 見出し:kw"},
		{"== Sub *section*", "== Sub *section*:kw"},
		{"#let x = 3", "#let:kw 3:num"},
		{`#set text(size: 12pt, font: "Noto Serif JP")`, `#set:kw text:fn size:ty 12pt:num font:ty "Noto Serif JP":str`},
		{`#image("a.png", width: 50%)`, `#image:fn "a.png":str width:ty 50%:num`},
		{"こんにちは #x と #p.name.len() です", "#x:ty #p:ty .name:ty .len:fn"},
		{"// コメント", "// コメント:cm"},
		{"text // trailing", "// trailing:cm"},
		{"see https://example.com/a", ""}, // a URL is not a comment
		{"E = $a^2 + b^2$", "$a^2 + b^2$:ty"},
		{"as shown in @fig:one and <fig-one>", "@fig:one:ref <fig-one>:ref"},
		{`He said "hi" and (left)`, ""}, // quotes and brackets in prose stay plain
		{"- item one", "-:p"},
		{"`code`", "`code`:str"},
		{"#if x > 1 { 1 } else { 2 }", "#if:kw 1:num 1:num else:kw 2:num"},
	} {
		got, _ := typstPieces(c.in, lsNormal)
		if got != c.want {
			t.Errorf("%q\n got  %q\n want %q", c.in, got, c.want)
		}
	}
}

func TestLexTypstStates(t *testing.T) {
	// a block comment that goes on
	got, st := typstPieces("a /* start", lsNormal)
	if got != "/* start:cm" || st != lsBlock {
		t.Errorf("open comment: %q %d", got, st)
	}
	got, st = typstPieces("still */ done", st)
	if got != "still */:cm" || st != lsNormal {
		t.Errorf("close comment: %q %d", got, st)
	}
	// a raw block
	got, st = typstPieces("```py", lsNormal)
	if got != "```py:str" || st != lsFence {
		t.Errorf("open raw: %q %d", got, st)
	}
	got, st = typstPieces("print(1)", st)
	if got != "print(1):str" || st != lsFence {
		t.Errorf("inside raw: %q %d", got, st)
	}
	got, st = typstPieces("```", st)
	if got != "```:str" || st != lsNormal {
		t.Errorf("close raw: %q %d", got, st)
	}
	// the language is chosen by the extension
	if LangFor("doc.typ") != LangTypst || LangFor("x.TYP") != LangTypst {
		t.Error(".typ is not Typst")
	}
}
