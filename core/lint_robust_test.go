package core

import (
	"strings"
	"testing"
	"time"
)

var internalCheckers = map[string]func(string) []Diagnostic{
	"toml": lintTOML, "yaml": lintYAML, "xml": lintXML, "html": lintHTML, "css": lintCSS,
	"shell": lintShell, "powershell": lintPowerShell, "sql": lintSQL, "json": lintJSON,
}

var internalSamples = map[string]string{
	"toml":       "# c\n[package]\nname = \"x\"\nlist = [1, 2, {a = 'b'}]\n[[bin]]\npath = \"\"\"\nmulti\n\"\"\"\nd = 1979-05-27T07:32:00Z\n",
	"yaml":       "a: 1\nb:\n  - x: [1, 2]\n    y: \"q: r\"\nc: |\n  text: here\nd: &k {e: f}\n",
	"xml":        "<?xml version=\"1.0\"?>\n<a x=\"1\"><!-- c --><b>t &amp; u</b><![CDATA[ <z> ]]><c/></a>\n",
	"html":       "<!DOCTYPE html>\n<html><head><style>a{b:c}</style><script>if (a<b) {}</script></head><body><p>x<br><img src=a><ul><li>a<li>b</ul></body></html>\n",
	"css":        "@media (a) { .x > y, z:hover { color: red; background: url(a.png) } }\n/* c */\n",
	"shell":      "#!/bin/sh\nf() { if [ \"$1\" ]; then echo \"$(date)\"; fi; }\ncase $x in a) :;; esac\nwhile read l; do echo $l; done <<EOF\nx\nEOF\n",
	"powershell": "param($a)\nif ($a) { Write-Host \"x $($a.b)\" } else { @{ a = 1 } }\n$t = @\"\nh\n\"@\n<# c #>\n",
	"sql":        "SELECT a, (b) FROM t WHERE c = 'x''y' -- c\n;/* d */ INSERT INTO t VALUES ($$a$$);\n",
	"json":       "{\"a\": [1, 2, {\"b\": null}], \"c\": \"d\\n\"}\n",
}

// Whatever is cut or left out of a text, no checker fails or stops.
func TestInternalCheckersNeverFail(t *testing.T) {
	for name, fn := range internalCheckers {
		src := internalSamples[name]
		if src == "" {
			t.Fatalf("no sample for %s", name)
		}
		if ds := fn(src); len(ds) != 0 {
			t.Errorf("%s: the sample is wrong: %+v", name, ds)
		}
		start := time.Now()
		for i := 0; i <= len(src); i++ {
			fn(src[:i])
			fn(src[i:])
			if i < len(src) {
				fn(src[:i] + src[i+1:])
			}
		}
		for _, junk := range []string{"\x00", "\xff\xfe", "\"", "'", "{", "}", "[", "]", "(", ")", "<", ">", "`", "$(", "<<", "\\", "\r\n"} {
			for i := 0; i <= len(src); i += 3 {
				fn(src[:i] + junk + src[i:])
			}
		}
		if d := time.Since(start); d > 20*time.Second {
			t.Errorf("%s took %v", name, d)
		}
	}
}

// A text of the largest size the checkers take is read in a moment, and
// deeply nested text does not overflow the stack.
func TestInternalCheckersAreFast(t *testing.T) {
	for name, fn := range internalCheckers {
		big := strings.Repeat(internalSamples[name], lintInternalMax/len(internalSamples[name]))
		start := time.Now()
		fn(big)
		if d := time.Since(start); d > 3*time.Second {
			t.Errorf("%s: %d bytes took %v", name, len(big), d)
		}
		deep := strings.Repeat("(", 100000) + strings.Repeat("[", 100000) + strings.Repeat("{", 100000) + strings.Repeat("<a>", 100000)
		start = time.Now()
		fn(deep)
		if d := time.Since(start); d > 3*time.Second {
			t.Errorf("%s: nested text took %v", name, d)
		}
	}
}
