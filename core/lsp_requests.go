package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ---------------------------------------------------------------- what is asked of a language server

// Complete returns the completions at the 0-based line and rune column,
// those matching the word before it first.
func (c *LSPClient) Complete(d LSPDoc, line, col int) ([]LSPItem, error) {
	p, err := c.at(d, line, col)
	if err != nil {
		return nil, err
	}
	raw, err := c.call("textDocument/completion", p, 8*time.Second)
	if err != nil {
		return nil, err
	}
	prefix := identBefore(lineOf(d.Text, nil, line), col)
	start := utf16Col(d.Text, line, col-len([]rune(prefix)))
	return rankItems(parseItems(raw, line, start), prefix), nil
}

func parseItems(raw json.RawMessage, line, start int) []LSPItem {
	type span struct {
		Start lspPos `json:"start"`
	}
	type item struct {
		Label        string `json:"label"`
		Detail       string `json:"detail"`
		InsertText   string `json:"insertText"`
		FilterText   string `json:"filterText"`
		SortText     string `json:"sortText"`
		Kind         int    `json:"kind"`
		LabelDetails *struct {
			Detail      string `json:"detail"`
			Description string `json:"description"`
		} `json:"labelDetails"`
		TextEdit *struct {
			NewText string `json:"newText"`
			Range   *span  `json:"range"`
			Insert  *span  `json:"insert"`
		} `json:"textEdit"`
	}
	var list struct {
		Items []item `json:"items"`
	}
	if json.Unmarshal(raw, &list) != nil || list.Items == nil {
		var arr []item
		json.Unmarshal(raw, &arr)
		list.Items = arr
	}
	out := make([]LSPItem, 0, len(list.Items))
	for _, it := range list.Items {
		lbl := strings.TrimLeft(it.Label, " •")
		ins := it.InsertText
		if e := it.TextEdit; e != nil {
			r := e.Range
			if r == nil {
				r = e.Insert
			}
			// only an edit of the word being typed fits the editor
			if r != nil && r.Start.Line == line && r.Start.Character == start {
				ins = e.NewText
			}
		}
		if ins == "" {
			ins = lbl
		}
		det := it.Detail
		if det == "" && it.LabelDetails != nil {
			det = strings.TrimSpace(it.LabelDetails.Detail + " " + it.LabelDetails.Description)
		}
		out = append(out, LSPItem{Label: lbl, Detail: oneLine(det, 120), Insert: ins, Kind: it.Kind,
			filter: it.FilterText, sort: it.SortText})
	}
	return out
}

// Hover returns what the server says about the name at the 0-based line
// and rune column (nil when nothing).
func (c *LSPClient) Hover(d LSPDoc, line, col int) (*LSPHover, error) {
	p, err := c.at(d, line, col)
	if err != nil {
		return nil, err
	}
	raw, err := c.call("textDocument/hover", p, 5*time.Second)
	if err != nil {
		return nil, err
	}
	var h struct {
		Contents json.RawMessage `json:"contents"`
	}
	if json.Unmarshal(raw, &h) != nil || len(h.Contents) == 0 {
		return nil, nil
	}
	text, plain := hoverText(h.Contents)
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	hv := splitHover(text, plain)
	if len(hv.Code) == 0 && hv.Doc == "" {
		return nil, nil
	}
	return &hv, nil
}

// Definition returns where the name at the 0-based line and rune column is
// defined.
func (c *LSPClient) Definition(d LSPDoc, line, col int) ([]LSPLocation, error) {
	p, err := c.at(d, line, col)
	if err != nil {
		return nil, err
	}
	raw, err := c.call("textDocument/definition", p, 10*time.Second)
	if err != nil {
		return nil, err
	}
	type span struct {
		Start lspPos `json:"start"`
	}
	type loc struct {
		URI       string `json:"uri"`
		Range     *span  `json:"range"`
		TargetURI string `json:"targetUri"`
		TargetSel *span  `json:"targetSelectionRange"`
		TargetAll *span  `json:"targetRange"`
	}
	var many []loc
	if json.Unmarshal(raw, &many) != nil {
		var one loc
		if json.Unmarshal(raw, &one) != nil {
			return nil, nil
		}
		many = []loc{one}
	}
	var out []LSPLocation
	for _, l := range many {
		uri, r := l.URI, l.Range
		if l.TargetURI != "" {
			uri, r = l.TargetURI, l.TargetSel
			if r == nil {
				r = l.TargetAll
			}
		}
		path := uriPath(uri)
		if path == "" || r == nil {
			continue // not a file (a server's built-in library, say)
		}
		out = append(out, LSPLocation{Path: path, Line: r.Start.Line, Col: c.runeColIn(path, r.Start.Line, r.Start.Character)})
	}
	return out, nil
}

// runeColIn converts a UTF-16 column on a line of path (open or on disk).
func (c *LSPClient) runeColIn(path string, line, u16 int) int {
	c.dmu.Lock()
	d := c.docs[pathKey(path)]
	text, ok := "", d != nil
	if ok {
		text = d.text
	}
	c.dmu.Unlock()
	if !ok {
		if fi, err := os.Stat(path); err != nil || fi.Size() > 16<<20 {
			return u16
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return u16
		}
		text = string(b)
	}
	return runeCol(lineOf(text, nil, line), u16)
}

func (c *LSPClient) langID(path string) string {
	if c.srv != nil && c.srv.Lang != "" {
		return c.srv.Lang
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
	if id, ok := lspLangIDs[ext]; ok {
		return id
	}
	return ext
}

var lspLangIDs = map[string]string{
	"py": "python", "pyw": "python", "pyi": "python", "rs": "rust",
	"js": "javascript", "mjs": "javascript", "cjs": "javascript", "jsx": "javascriptreact",
	"ts": "typescript", "mts": "typescript", "cts": "typescript", "tsx": "typescriptreact",
	"h": "cpp", "cc": "cpp", "cxx": "cpp", "hh": "cpp", "hpp": "cpp", "hxx": "cpp",
	"cs": "csharp", "kt": "kotlin", "kts": "kotlin", "hs": "haskell", "rb": "ruby", "ml": "ocaml",
	"fs": "fsharp", "jl": "julia", "sh": "shellscript", "bash": "shellscript", "ex": "elixir", "exs": "elixir",
	"erl": "erlang", "clj": "clojure", "pl": "perl", "yml": "yaml", "md": "markdown",
}
