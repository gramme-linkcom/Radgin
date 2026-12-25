package core

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"radgin/i18n"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------------------------------------------------------------- language servers (LSP client)
//
// A small LSP client: open files are sent whole, and completion, hover, go
// to definition and diagnostics are asked for. A server is a child process
// that the app runs only for the languages turned on in the settings and
// stops once it goes unused (lsp_servers.go, app/gen_lsp.go).

// LSPItem is one completion.
type LSPItem struct {
	Label  string // e.g. "push_back(const value_type &x)"
	Detail string // its type
	Insert string // the text to insert
	Kind   int    // LSP CompletionItemKind

	filter, sort string
	rank         int
}

// LSPDoc is a file's text as the editor has it; Ver is the editor's version
// of it, so a late request cannot take the server back to an older text.
type LSPDoc struct {
	Path, Text string
	Ver        int
}

// LSPLocation is a place in a file: 0-based line and rune column.
type LSPLocation struct {
	Path      string
	Line, Col int
}

// LSPHover is a hover answer: its code (a signature) and its prose.
type LSPHover struct {
	Code []string
	Doc  string
}

// LSPClient talks to one running language server.
type LSPClient struct {
	Name string

	cmd    *exec.Cmd
	in     io.WriteCloser
	job    jobHandle
	errs   *tailBuf
	srv    *LSPServer // languageId and settings (nil for the contest clangd)
	root   string
	onDiag func(path string, ds []Diagnostic)
	// beforeOpen runs before a file is opened on the server (clangd: its
	// compile command)
	beforeOpen func(path string)

	wmu  sync.Mutex // one message at a time
	smu  sync.Mutex // keeps the document messages in order
	dmu  sync.Mutex // docs
	docs map[string]*lspDoc

	mu      sync.Mutex
	nextID  int
	pending map[int]chan rpcMsg
	closed  bool
	stop    sync.Once
}

type lspDoc struct {
	path, uri string
	ver       int // sent to the server
	edVer     int // the editor's
	text      string
}

type lspPos struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type rpcMsg struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// lspStart says how to run a server.
type lspStart struct {
	name, exe  string
	args       []string
	dir, root  string
	srv        *LSPServer
	options    any // initializationOptions
	onDiag     func(path string, ds []Diagnostic)
	beforeOpen func(c *LSPClient, path string)
}

func startLSP(s lspStart) (*LSPClient, error) {
	cmd := exec.Command(s.exe, s.args...)
	cmd.Dir = s.dir
	cmd.WaitDelay = 2 * time.Second // a child left holding the pipes does not hang Close
	hideWindow(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	errs := &tailBuf{max: 2048}
	cmd.Stderr = errs
	if err := cmd.Start(); err != nil {
		return nil, i18n.Errorf("%s を起動できません: %v", s.name, err)
	}
	c := &LSPClient{Name: s.name, cmd: cmd, in: in, errs: errs, srv: s.srv, root: s.root, onDiag: s.onDiag,
		docs: map[string]*lspDoc{}, pending: map[int]chan rpcMsg{}}
	if s.beforeOpen != nil {
		c.beforeOpen = func(path string) { s.beforeOpen(c, path) }
	}
	c.job = killWithUs(cmd.Process) // no orphaned server if Radgin dies
	go c.readLoop(bufio.NewReaderSize(out, 64<<10))
	params := map[string]any{
		"processId":        os.Getpid(),
		"clientInfo":       map[string]any{"name": "Radgin"},
		"rootUri":          fileURI(s.root),
		"rootPath":         s.root,
		"workspaceFolders": c.folders(),
		"capabilities": map[string]any{
			"general":   map[string]any{"positionEncodings": []string{"utf-16"}},
			"workspace": map[string]any{"configuration": true, "workspaceFolders": true},
			"textDocument": map[string]any{
				"synchronization":    map[string]any{"dynamicRegistration": false},
				"completion":         map[string]any{"completionItem": map[string]any{"snippetSupport": false}},
				"hover":              map[string]any{"contentFormat": []string{"markdown", "plaintext"}},
				"definition":         map[string]any{"linkSupport": true},
				"publishDiagnostics": map[string]any{"versionSupport": true},
			},
		},
	}
	if s.options != nil {
		params["initializationOptions"] = s.options
	}
	if _, err := c.call("initialize", params, 30*time.Second); err != nil {
		c.Close()
		msg := i18n.Tf("%s の起動に失敗: %v", s.name, err)
		if t := errs.last(); t != "" {
			msg += i18n.Tf("（%s）", t)
		}
		return nil, errors.New(msg)
	}
	c.notify("initialized", map[string]any{})
	if s.srv != nil && len(s.srv.Settings) > 0 {
		c.notify("workspace/didChangeConfiguration", map[string]any{"settings": s.srv.Settings})
	}
	return c, nil
}

func (c *LSPClient) write(m map[string]any) error {
	m["jsonrpc"] = "2.0"
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	_, err = fmt.Fprintf(c.in, "Content-Length: %d\r\n\r\n%s", len(b), b)
	return err
}

func (c *LSPClient) notify(method string, params any) error {
	return c.write(map[string]any{"method": method, "params": params})
}

func (c *LSPClient) call(method string, params any, timeout time.Duration) (json.RawMessage, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, i18n.Errorf("%s は終了しています", c.Name)
	}
	c.nextID++
	id := c.nextID
	ch := make(chan rpcMsg, 1)
	c.pending[id] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}()
	if err := c.write(map[string]any{"id": id, "method": method, "params": params}); err != nil {
		return nil, err
	}
	select {
	case m, ok := <-ch:
		if !ok {
			if c.Name == "jdtls" {
				return nil, i18n.Errorf("jdtls が終了しました（Java 21 以上が必要です。JAVA_HOME を確認してください）")
			}
			return nil, i18n.Errorf("%s が終了しました", c.Name)
		}
		if m.Error != nil {
			return nil, errors.New(m.Error.Message)
		}
		return m.Result, nil
	case <-time.After(timeout):
		c.notify("$/cancelRequest", map[string]any{"id": id})
		return nil, i18n.Errorf("%s が応答しません", c.Name)
	}
}

func (c *LSPClient) readLoop(r *bufio.Reader) {
	defer func() {
		c.mu.Lock()
		c.closed = true
		for id, ch := range c.pending {
			close(ch)
			delete(c.pending, id)
		}
		c.mu.Unlock()
	}()
	for {
		n := -1
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimSpace(line)
			if line == "" {
				break
			}
			if v, ok := strings.CutPrefix(line, "Content-Length:"); ok {
				n, _ = strconv.Atoi(strings.TrimSpace(v))
			}
		}
		if n < 0 || n > 64<<20 {
			continue
		}
		body := make([]byte, n)
		if _, err := io.ReadFull(r, body); err != nil {
			return
		}
		var m rpcMsg
		if json.Unmarshal(body, &m) != nil {
			continue
		}
		switch {
		case m.Method != "" && len(m.ID) > 0:
			c.answer(m)
		case m.Method == "textDocument/publishDiagnostics":
			c.onDiagnostics(m.Params)
		case m.Method == "" && len(m.ID) > 0:
			id, err := strconv.Atoi(strings.Trim(string(m.ID), `"`))
			if err != nil {
				continue
			}
			c.mu.Lock()
			ch := c.pending[id]
			c.mu.Unlock()
			if ch != nil {
				ch <- m
			}
		}
	}
}

// answer replies to a request from the server.
func (c *LSPClient) answer(m rpcMsg) {
	var res any
	switch m.Method {
	case "workspace/configuration":
		var p struct {
			Items []struct {
				Section string `json:"section"`
			} `json:"items"`
		}
		json.Unmarshal(m.Params, &p)
		out := make([]any, len(p.Items))
		for i, it := range p.Items {
			out[i] = c.setting(it.Section)
		}
		res = out
	case "workspace/workspaceFolders":
		res = c.folders()
	case "workspace/applyEdit":
		res = map[string]any{"applied": false}
	case "window/showDocument":
		res = map[string]any{"success": false}
	case "client/registerCapability", "client/unregisterCapability", "window/workDoneProgress/create",
		"window/showMessageRequest", "workspace/semanticTokens/refresh", "workspace/inlayHint/refresh",
		"workspace/codeLens/refresh", "workspace/diagnostic/refresh", "workspace/inlineValue/refresh":
	default:
		c.write(map[string]any{"id": m.ID, "error": map[string]any{"code": -32601, "message": "unsupported: " + m.Method}})
		return
	}
	c.write(map[string]any{"id": m.ID, "result": res})
}

// setting is the value at section ("a.b": a → b) of the server's settings.
func (c *LSPClient) setting(section string) any {
	if c.srv == nil || len(c.srv.Settings) == 0 {
		return nil
	}
	var v any
	if json.Unmarshal(c.srv.Settings, &v) != nil {
		return nil
	}
	if section == "" {
		return v
	}
	for _, k := range strings.Split(section, ".") {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}

func (c *LSPClient) folders() []any {
	if c.root == "" {
		return nil
	}
	return []any{map[string]any{"uri": fileURI(c.root), "name": filepath.Base(c.root)}}
}

func (c *LSPClient) onDiagnostics(raw json.RawMessage) {
	if c.onDiag == nil {
		return
	}
	var p struct {
		URI         string `json:"uri"`
		Version     *int   `json:"version"`
		Diagnostics []struct {
			Range struct {
				Start lspPos `json:"start"`
			} `json:"range"`
			Severity int    `json:"severity"`
			Message  string `json:"message"`
		} `json:"diagnostics"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return
	}
	c.dmu.Lock()
	d := c.docs[pathKey(uriPath(p.URI))]
	ok := d != nil && (p.Version == nil || *p.Version == d.ver) // not for an older text
	var path, text string
	if ok {
		path, text = d.path, d.text
	}
	c.dmu.Unlock()
	if !ok {
		return // only the open files matter
	}
	var lines []int // line starts, made once there is something to place
	ds := make([]Diagnostic, 0, len(p.Diagnostics))
	for _, x := range p.Diagnostics {
		sev := "warning"
		switch x.Severity {
		case 1:
			sev = "error"
		case 3, 4: // information, hint
			continue
		}
		if lines == nil {
			lines = lineStarts(text)
		}
		l := x.Range.Start.Line
		ds = append(ds, Diagnostic{Line: l + 1, Col: runeCol(lineOf(text, lines, l), x.Range.Start.Character) + 1,
			Severity: sev, Message: oneLine(x.Message, 400)})
	}
	c.onDiag(path, ds)
}

// Update sends d's text unless the server has it already: the file is
// opened there first, then changed. A text older than the last one is not sent.
func (c *LSPClient) Update(d LSPDoc) error {
	c.smu.Lock()
	defer c.smu.Unlock()
	k := pathKey(d.Path)
	c.dmu.Lock()
	doc := c.docs[k]
	if doc != nil && (d.Ver < doc.edVer || d.Text == doc.text) {
		doc.edVer = max(doc.edVer, d.Ver)
		c.dmu.Unlock()
		return nil
	}
	open := doc == nil
	if open {
		doc = &lspDoc{path: d.Path, uri: fileURI(d.Path)}
		c.docs[k] = doc
	}
	doc.ver++
	doc.edVer, doc.text = d.Ver, d.Text
	uri, ver := doc.uri, doc.ver
	c.dmu.Unlock()
	if open {
		if c.beforeOpen != nil {
			c.beforeOpen(d.Path)
		}
		return c.notify("textDocument/didOpen", map[string]any{
			"textDocument": map[string]any{"uri": uri, "languageId": c.langID(d.Path), "version": ver, "text": d.Text},
		})
	}
	return c.notify("textDocument/didChange", map[string]any{
		"textDocument":   map[string]any{"uri": uri, "version": ver},
		"contentChanges": []any{map[string]any{"text": d.Text}},
	})
}

// CloseDoc tells the server the file is no longer open.
func (c *LSPClient) CloseDoc(path string) {
	c.smu.Lock()
	defer c.smu.Unlock()
	k := pathKey(path)
	c.dmu.Lock()
	doc := c.docs[k]
	delete(c.docs, k)
	c.dmu.Unlock()
	if doc != nil {
		c.notify("textDocument/didClose", map[string]any{"textDocument": map[string]any{"uri": doc.uri}})
	}
}

// at sends d and returns the parameters naming the 0-based line and rune column in it.
func (c *LSPClient) at(d LSPDoc, line, col int) (map[string]any, error) {
	if err := c.Update(d); err != nil {
		return nil, err
	}
	return map[string]any{
		"textDocument": map[string]any{"uri": fileURI(d.Path)},
		"position":     lspPos{Line: line, Character: utf16Col(d.Text, line, col)},
	}, nil
}

// Alive reports whether the server is still running.
func (c *LSPClient) Alive() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.closed
}

// Close stops the server.
func (c *LSPClient) Close() {
	c.stop.Do(func() {
		done := make(chan struct{})
		go func() {
			c.call("shutdown", nil, time.Second)
			c.notify("exit", nil)
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(1500 * time.Millisecond):
		}
		c.in.Close()
		if c.cmd.Process != nil {
			c.cmd.Process.Kill()
		}
		c.job.close() // and whatever it started (a .cmd wrapper's node)
		c.cmd.Wait()
	})
}
