package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"radgin/i18n"
)

// trStrings lists the source texts passed to tr, trf, i18n.T/N/TC in the
// package, with where each is (file:line, for the template's comments).
func trStrings(t *testing.T) map[string]string {
	t.Helper()
	var files []string
	for _, d := range []string{".", "../core", "../dap", "../jupyter", "../editor", "../sense", "../winassoc", "../radgix", "../installer", "../cxx"} {
		g, _ := filepath.Glob(d + "/*.go")
		files = append(files, g...)
	}
	out := map[string]string{}
	fs := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fs, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(af, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok || len(c.Args) == 0 {
				return true
			}
			name := ""
			switch fn := c.Fun.(type) {
			case *ast.Ident:
				name = fn.Name
			case *ast.SelectorExpr:
				if x, ok := fn.X.(*ast.Ident); ok && x.Name == "i18n" {
					name = fn.Sel.Name
				}
			}
			arg := 0
			switch name {
			case "tr", "trf", "T", "N", "Tf", "Errorf":
			case "TC":
				arg = 1
			default:
				return true
			}
			if lit, ok := c.Args[arg].(*ast.BasicLit); ok && lit.Kind == token.STRING {
				s, _ := strconv.Unquote(lit.Value)
				if _, dup := out[s]; !dup {
					out[s] = f + ":" + strconv.Itoa(fs.Position(lit.Pos()).Line)
				}
			}
			return true
		})
	}
	return out
}

// Every text passed to tr has an English translation, and no translation
// is left over for a text that is gone. RADGIN_POT=file writes the template
// translators start from.
func TestEnglishCoversTr(t *testing.T) {
	src := trStrings(t)
	b, err := os.ReadFile(filepath.Join("..", "i18n", "en.po"))
	if err != nil {
		t.Fatal(err)
	}
	en, err := i18n.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(en.Warnings) > 0 {
		t.Errorf("en.po: %v", en.Warnings)
	}
	var keys []string
	for k := range src {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var missing, stale []string
	for _, k := range keys {
		if _, ok := en.M[k]; !ok {
			missing = append(missing, k)
		}
	}
	for k := range en.M {
		if _, ok := src[k]; !ok {
			stale = append(stale, k)
		}
	}
	sort.Strings(stale)
	if p := os.Getenv("RADGIN_POT"); p != "" {
		var sb strings.Builder
		sb.WriteString("# Radgin translation template. msgid is the Japanese source text.\n# Copy to <language code>.po (e.g. fr.po) and fill in msgstr.\nmsgid \"\"\nmsgstr \"\"\n\"Language: \\n\"\n\"X-Language-Name: \\n\"\n\"Content-Type: text/plain; charset=UTF-8\\n\"\n\n")
		for _, k := range keys {
			sb.WriteString("#: " + src[k] + "\n")
			if strings.Contains(k, "%") {
				sb.WriteString("#, c-format\n")
			}
			sb.WriteString("msgid " + i18n.Quote(k) + "\nmsgstr \"\"\n\n")
		}
		os.WriteFile(p, []byte(sb.String()), 0o644)
	}
	if len(missing) > 0 {
		t.Errorf("%d texts have no English in i18n/en.po (first: %q at %s)", len(missing), missing[0], src[missing[0]])
		if p := os.Getenv("RADGIN_MISSING"); p != "" {
			var lines []string
			for _, m := range missing {
				lines = append(lines, strconv.Quote(m))
			}
			os.WriteFile(p, []byte(strings.Join(lines, "\n")), 0o644)
		}
	}
	if len(stale) > 0 {
		t.Errorf("%d English texts are not used any more (first: %q)", len(stale), stale[0])
	}
}
