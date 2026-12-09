// Package lsptest is a tiny language server for tests. It keeps the open
// files and answers with:
//   - diagnostics: an error at each "bad", a warning at each "meh", a hint
//     at each "hint" (with the file's version);
//   - completion: a fixed list;
//   - hover: Markdown with a code block, ending with what the client said
//     to workspace/configuration for "fake.answer";
//   - definition: the "def NAME" line of the word at the position.
package lsptest

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Serve plays the server on r and w until "exit" or the end of r.
func Serve(r io.Reader, w io.Writer) {
	br := bufio.NewReader(r)
	docs := map[string]string{}
	answer := "none"
	send := func(m map[string]any) {
		m["jsonrpc"] = "2.0"
		b, _ := json.Marshal(m)
		fmt.Fprintf(w, "Content-Length: %d\r\n\r\n%s", len(b), b)
	}
	publish := func(uri string, ver int) {
		ds := []any{}
		for i, line := range strings.Split(docs[uri], "\n") {
			for _, k := range []struct {
				word string
				sev  int
			}{{"bad", 1}, {"meh", 2}, {"hint", 4}} {
				if at := strings.Index(line, k.word); at >= 0 {
					ds = append(ds, map[string]any{"range": span(i, units(line[:at])), "severity": k.sev, "message": k.word + "\n  here"})
				}
			}
		}
		send(map[string]any{"method": "textDocument/publishDiagnostics",
			"params": map[string]any{"uri": uri, "version": ver, "diagnostics": ds}})
	}
	for {
		body := read(br)
		if body == nil {
			return
		}
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			Result json.RawMessage `json:"result"`
		}
		json.Unmarshal(body, &m)
		if m.Method == "" { // the client's answer to workspace/configuration
			answer = string(m.Result)
			continue
		}
		var p struct {
			TextDocument struct {
				URI     string `json:"uri"`
				Text    string `json:"text"`
				Version int    `json:"version"`
			} `json:"textDocument"`
			ContentChanges []struct {
				Text string `json:"text"`
			} `json:"contentChanges"`
			Position struct {
				Line      int `json:"line"`
				Character int `json:"character"`
			} `json:"position"`
		}
		json.Unmarshal(m.Params, &p)
		uri := p.TextDocument.URI
		reply := func(res any) { send(map[string]any{"id": m.ID, "result": res}) }
		switch m.Method {
		case "initialize":
			reply(map[string]any{"capabilities": map[string]any{"textDocumentSync": 1,
				"completionProvider": map[string]any{}, "hoverProvider": true, "definitionProvider": true}})
		case "initialized":
			send(map[string]any{"id": 900, "method": "workspace/configuration",
				"params": map[string]any{"items": []any{map[string]any{"section": "fake.answer"}}}})
		case "textDocument/didOpen":
			docs[uri] = p.TextDocument.Text
			publish(uri, p.TextDocument.Version)
		case "textDocument/didChange":
			if n := len(p.ContentChanges); n > 0 {
				docs[uri] = p.ContentChanges[n-1].Text
			}
			publish(uri, p.TextDocument.Version)
		case "textDocument/didClose":
			delete(docs, uri)
		case "textDocument/completion":
			reply(map[string]any{"isIncomplete": false, "items": []any{
				map[string]any{"label": "zeta", "kind": 6, "sortText": "1"},
				map[string]any{"label": "alpha", "kind": 6, "sortText": "3"},
				map[string]any{"label": "Alphabet", "kind": 7, "sortText": "2", "detail": "class"},
				map[string]any{"label": "aloha(x)", "filterText": "aloha", "insertText": "aloha", "kind": 3, "sortText": "4"},
			}})
		case "textDocument/hover":
			word := wordAt(docs[uri], p.Position.Line, p.Position.Character)
			if word == "" {
				reply(nil)
				break
			}
			reply(map[string]any{"contents": map[string]any{"kind": "markdown",
				"value": "```fake\nfunc " + word + "()\n```\n---\nAbout **" + word + "**: see [the docs](http://x) &amp; `more`.\n\nconfig: " + answer}})
		case "textDocument/definition":
			word := wordAt(docs[uri], p.Position.Line, p.Position.Character)
			var res any = []any{}
			for i, line := range strings.Split(docs[uri], "\n") {
				if at := strings.Index(line, "def "+word); word != "" && at >= 0 {
					res = map[string]any{"uri": uri, "range": span(i, units(line[:at+4]))}
					break
				}
			}
			reply(res)
		case "shutdown":
			reply(nil)
		case "exit":
			return
		default:
			if len(m.ID) > 0 {
				reply(nil)
			}
		}
	}
}

func read(r *bufio.Reader) []byte {
	n := -1
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil
		}
		line = strings.TrimSpace(line)
		if line == "" {
			break
		}
		if v, ok := strings.CutPrefix(line, "Content-Length:"); ok {
			n, _ = strconv.Atoi(strings.TrimSpace(v))
		}
	}
	if n < 0 {
		return []byte("{}")
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil
	}
	return b
}

func span(line, char int) map[string]any {
	at := map[string]any{"line": line, "character": char}
	return map[string]any{"start": at, "end": at}
}

// units is the length of s in UTF-16 code units.
func units(s string) int { return len(utf16.Encode([]rune(s))) }

// wordAt is the word at a UTF-16 position.
func wordAt(text string, line, char int) string {
	ls := strings.Split(text, "\n")
	if line >= len(ls) {
		return ""
	}
	rs := []rune(ls[line])
	i, n := 0, 0
	for i < len(rs) && n < char {
		n += len(utf16.Encode(rs[i : i+1]))
		i++
	}
	word := func(r rune) bool {
		return r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
	}
	a, b := i, i
	for a > 0 && word(rs[a-1]) {
		a--
	}
	for b < len(rs) && word(rs[b]) {
		b++
	}
	return string(rs[a:b])
}
