// Package dap drives debuggers through the Debug Adapter Protocol: debugpy
// (Python), Delve (Go) gdb (C/C++, through a built-in MI-to-DAP adapter) and jdb (Java, likewise).
package dap

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"radgin/i18n"
	"strconv"
	"strings"
	"sync"
)

// ---------------------------------------------------------------- Debug Adapter Protocol client
//
// debugpy (Python), Delve (Go) and gdb (C/C++) all speak DAP, so one client
// drives them all.

type Message struct {
	Seq        int             `json:"seq"`
	Type       string          `json:"type"`
	Command    string          `json:"command,omitempty"`
	Event      string          `json:"event,omitempty"`
	RequestSeq int             `json:"request_seq,omitempty"`
	Success    bool            `json:"success,omitempty"`
	Message    string          `json:"message,omitempty"`
	Body       json.RawMessage `json:"body,omitempty"`
	Arguments  json.RawMessage `json:"arguments,omitempty"`
}

type dapClient struct {
	w       io.Writer
	r       *bufio.Reader
	closer  io.Closer
	mu      sync.Mutex
	seq     int
	pending map[int]func(*Message)
	onEvent func(*Message)
	onReq   func(*Message) // requests from the adapter (runInTerminal...)
	onClose func(error)
}

func newDAP(rw io.ReadWriteCloser) *dapClient {
	return &dapClient{w: rw, r: bufio.NewReaderSize(rw, 64<<10), closer: rw, pending: map[int]func(*Message){}}
}

func (c *dapClient) start() { go c.readLoop() }

func (c *dapClient) send(m map[string]any) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err = fmt.Fprintf(c.w, "Content-Length: %d\r\n\r\n%s", len(b), b)
	return err
}

// Request sends a command; fn (optional) gets the response.
func (c *dapClient) Request(cmd string, args any, fn func(*Message)) {
	c.mu.Lock()
	c.seq++
	seq := c.seq
	if fn != nil {
		c.pending[seq] = fn
	}
	c.mu.Unlock()
	m := map[string]any{"seq": seq, "type": "request", "command": cmd}
	if args != nil {
		m["arguments"] = args
	}
	if err := c.send(m); err != nil && fn != nil {
		c.mu.Lock()
		delete(c.pending, seq)
		c.mu.Unlock()
		fn(&Message{Type: "response", Command: cmd, Success: false, Message: err.Error()})
	}
}

func (c *dapClient) respond(req *Message, body any) {
	c.mu.Lock()
	c.seq++
	seq := c.seq
	c.mu.Unlock()
	c.send(map[string]any{"seq": seq, "type": "response", "request_seq": req.Seq, "command": req.Command, "success": true, "body": body})
}

func (c *dapClient) readLoop() {
	var err error
	defer func() {
		c.mu.Lock()
		p := c.pending
		c.pending = map[int]func(*Message){}
		c.mu.Unlock()
		for _, fn := range p {
			fn(&Message{Type: "response", Success: false, Message: i18n.T("デバッガとの接続が切れました")})
		}
		if c.onClose != nil {
			c.onClose(err)
		}
	}()
	for {
		n := -1
		for {
			var line string
			line, err = c.r.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimSpace(line)
			if line == "" {
				if n >= 0 {
					break
				}
				continue
			}
			if v, ok := strings.CutPrefix(line, "Content-Length:"); ok {
				n, _ = strconv.Atoi(strings.TrimSpace(v))
			}
		}
		if n > 64<<20 {
			err = errors.New("dap: message too large")
			return
		}
		buf := make([]byte, n)
		if _, err = io.ReadFull(c.r, buf); err != nil {
			return
		}
		m := &Message{}
		if json.Unmarshal(buf, m) != nil {
			continue
		}
		switch m.Type {
		case "response":
			c.mu.Lock()
			fn := c.pending[m.RequestSeq]
			delete(c.pending, m.RequestSeq)
			c.mu.Unlock()
			if fn != nil {
				fn(m)
			}
		case "event":
			if c.onEvent != nil {
				c.onEvent(m)
			}
		case "request":
			if c.onReq != nil {
				c.onReq(m)
			} else {
				c.respond(m, map[string]any{})
			}
		}
	}
}

func (c *dapClient) close() {
	if c.closer != nil {
		c.closer.Close()
	}
}

// DAP bodies used here.

type Frame struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
	Source struct {
		Path string `json:"path"`
		Name string `json:"name"`
	} `json:"source"`
}

type Scope struct {
	Name               string `json:"name"`
	VariablesReference int    `json:"variablesReference"`
	Expensive          bool   `json:"expensive"`
}

type Var struct {
	Name               string `json:"name"`
	Value              string `json:"value"`
	Type               string `json:"type"`
	VariablesReference int    `json:"variablesReference"`
}

func jsonUnmarshal(b json.RawMessage, v any) {
	if len(b) > 0 {
		json.Unmarshal(b, v)
	}
}
