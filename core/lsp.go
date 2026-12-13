package core

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"radgin/i18n"
	"runtime"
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

// ---------------------------------------------------------------- positions and paths

// fileURI turns a path into a file: URI.
func fileURI(p string) string {
	p = filepath.ToSlash(p)
	u := url.URL{Scheme: "file"}
	if rest, ok := strings.CutPrefix(p, "//"); ok { // \\server\share
		host, path, _ := strings.Cut(rest, "/")
		u.Host, u.Path = host, "/"+path
	} else {
		if !strings.HasPrefix(p, "/") {
			p = "/" + p
		}
		u.Path = p
	}
	return u.String()
}

// uriPath turns a file: URI back into a path ("" for any other kind).
func uriPath(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || !strings.EqualFold(u.Scheme, "file") {
		return ""
	}
	p := u.Path
	if u.Host != "" && u.Host != "localhost" {
		p = "//" + u.Host + p
	}
	if runtime.GOOS == "windows" && len(p) >= 3 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	return filepath.Clean(filepath.FromSlash(p))
}

// pathKey compares paths as the file system does.
func pathKey(p string) string {
	p = filepath.Clean(p)
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

// utf16Col converts a rune column on line to UTF-16 code units.
func utf16Col(text string, line, col int) int {
	n := 0
	for i, r := range []rune(lineOf(text, nil, line)) {
		if i >= col {
			break
		}
		n++
		if r >= 0x10000 {
			n++
		}
	}
	return n
}

// runeCol converts a UTF-16 column on line to runes.
func runeCol(line string, u16 int) int {
	n, k := 0, 0
	for _, r := range line {
		if n >= u16 {
			break
		}
		n++
		if r >= 0x10000 {
			n++
		}
		k++
	}
	return k
}

func lineStarts(text string) []int {
	ls := []int{0}
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			ls = append(ls, i+1)
		}
	}
	return ls
}

// lineOf returns line l of text (without its line break); starts, when
// given, are the line starts.
func lineOf(text string, starts []int, l int) string {
	if starts == nil {
		for ; l > 0; l-- {
			i := strings.IndexByte(text, '\n')
			if i < 0 {
				return ""
			}
			text = text[i+1:]
		}
	} else {
		if l < 0 || l >= len(starts) {
			return ""
		}
		text = text[starts[l]:]
	}
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		text = text[:i]
	}
	return strings.TrimSuffix(text, "\r")
}

// identBefore is the word that ends at rune column col of line.
func identBefore(line string, col int) string {
	rs := []rune(line)
	col = min(col, len(rs))
	i := col
	for i > 0 && isWordRune(rs[i-1]) {
		i--
	}
	return string(rs[i:col])
}

func isWordRune(r rune) bool {
	return r == '_' || r == '$' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= 0x80
}

// oneLine squeezes text onto one line of at most n runes.
func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if rs := []rune(s); len(rs) > n {
		s = string(rs[:n-1]) + "…"
	}
	return s
}

// tailBuf keeps the end of what is written to it (a server's stderr).
type tailBuf struct {
	mu  sync.Mutex
	b   []byte
	max int
}

func (t *tailBuf) Write(p []byte) (int, error) {
	t.mu.Lock()
	t.b = append(t.b, p...)
	if over := len(t.b) - t.max; over > 0 {
		t.b = t.b[:copy(t.b, t.b[over:])]
	}
	t.mu.Unlock()
	return len(p), nil
}

// last is its last line.
func (t *tailBuf) last() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := strings.TrimSpace(strings.ToValidUTF8(string(t.b), ""))
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	return oneLine(s, 200)
}
