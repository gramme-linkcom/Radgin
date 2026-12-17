package jupyter

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"radgin/i18n"
	"strings"
	"time"
)

// ---------------------------------------------------------------- kernels on a remote Jupyter server (JupyterLab, Notebook, jupyter server)
//
// The server is given as the URL it prints, with its token:
// http://host:8888/lab?token=abc. A kernel is started over its REST API
// and talked to over the WebSocket of /api/kernels/<id>/channels; the
// messages are the same as with ZeroMQ, in JSON.

type remote struct {
	base, token, id string
	hdr             map[string]string // sent with every request (a proxy's key, …)
	ws              *wsConn
}

// ParseServer splits a server URL into its base and token.
func ParseServer(raw string) (base, token string, err error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", "", errors.New(i18n.T("サーバーの URL を読めません"))
	}
	token = u.Query().Get("token")
	p := u.Path
	for _, cut := range []string{"/lab", "/tree", "/notebooks", "/api"} {
		if i := strings.Index(p, cut); i >= 0 {
			p = p[:i]
		}
	}
	return u.Scheme + "://" + u.Host + strings.TrimRight(p, "/"), token, nil
}

func (r *remote) do(method, path string, body any) ([]byte, error) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, r.base+path, rd)
	if err != nil {
		return nil, err
	}
	if r.token != "" {
		req.Header.Set("Authorization", "token "+r.token)
	}
	for k, v := range r.hdr {
		req.Header.Set(k, v)
	}
	req.Header.Set("Content-Type", "application/json")
	c := &http.Client{Timeout: 30 * time.Second}
	res, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if res.StatusCode == 401 || res.StatusCode == 403 {
		return nil, errors.New(i18n.T("サーバーに入れません（トークンが違うか、ありません）"))
	}
	if res.StatusCode >= 300 {
		return nil, i18n.Errorf("サーバーがエラーを返しました: %s %s", res.Status, strings.TrimSpace(string(b)))
	}
	return b, nil
}

// StartRemote starts a kernel (the server's default, or the named one) on
// a Jupyter server and connects to it.
func StartRemote(server, kernelName string) (*Kernel, error) {
	base, token, err := ParseServer(server)
	if err != nil {
		return nil, err
	}
	return StartRemoteWith(base, token, nil, kernelName)
}

// StartRemoteWith is StartRemote on a server reached at base (no path after
// it), with a token (or "") and headers sent with every request: a server
// behind a proxy that wants its own key (Colab's runtimes).
func StartRemoteWith(base, token string, headers map[string]string, kernelName string) (*Kernel, error) {
	base = strings.TrimRight(base, "/")
	r := &remote{base: base, token: token, hdr: headers}
	var err error
	body := map[string]any{}
	if kernelName != "" {
		body["name"] = kernelName
	}
	b, err := r.do("POST", "/api/kernels", body)
	if err != nil {
		return nil, err
	}
	var info struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(b, &info) != nil || info.ID == "" {
		return nil, errors.New(i18n.T("サーバーからカーネルの ID が返りません"))
	}
	r.id = info.ID
	k := &Kernel{session: NewID(), waiters: map[string]func(*Msg){}, rem: r,
		shell: &zsock{ch: "shell"}, control: &zsock{ch: "control"}, iopub: &zsock{ch: "iopub"}}
	wsURL := strings.Replace(base, "http", "ws", 1) + "/api/kernels/" + r.id + "/channels?session_id=" + k.session
	if token != "" {
		wsURL += "&token=" + url.QueryEscape(token)
	}
	hdr := http.Header{}
	if token != "" {
		hdr.Set("Authorization", "token "+token)
	}
	for k, v := range headers {
		hdr.Set(k, v)
	}
	if r.ws, err = wsDial(wsURL, hdr); err != nil {
		r.do("DELETE", "/api/kernels/"+r.id, nil)
		return nil, err
	}
	k.interruptFn = func() { go r.do("POST", "/api/kernels/"+r.id+"/interrupt", nil) }
	go k.readWS()
	// wait until it answers
	ok := make(chan bool, 1)
	for i := 0; i < 30; i++ {
		id := k.request(k.shell, "kernel_info_request", map[string]any{}, func(m *Msg) {
			if m.MsgType() == "kernel_info_reply" {
				select {
				case ok <- true:
				default:
				}
			}
		})
		select {
		case <-ok:
			k.forget(id)
			return k, nil
		case <-time.After(time.Second):
			k.forget(id)
		}
	}
	k.Kill()
	return nil, errors.New(i18n.T("リモートのカーネルが応答しません"))
}

// wsMsg is a message on the kernel's WebSocket.
type wsMsg struct {
	Header       map[string]any `json:"header"`
	ParentHeader map[string]any `json:"parent_header"`
	Metadata     map[string]any `json:"metadata"`
	Content      map[string]any `json:"content"`
	Channel      string         `json:"channel"`
	Buffers      []any          `json:"buffers"`
}

func (k *Kernel) sendWS(ch string, hdr, content map[string]any) {
	b, _ := json.Marshal(wsMsg{Header: hdr, ParentHeader: map[string]any{}, Metadata: map[string]any{}, Content: content, Channel: ch, Buffers: []any{}})
	k.rem.ws.WriteText(b)
}

func (k *Kernel) readWS() {
	for {
		b, err := k.rem.ws.Read()
		if err != nil {
			k.mu.Lock()
			wasDead := k.dead
			k.dead = true
			cb := k.OnDeath
			k.mu.Unlock()
			if !wasDead && cb != nil {
				cb(errors.New(i18n.T("リモートのカーネルとの接続が切れました: ") + err.Error()))
			}
			return
		}
		var w wsMsg
		if json.Unmarshal(b, &w) != nil {
			continue
		}
		m := &Msg{Header: w.Header, ParentHeader: w.ParentHeader, Metadata: w.Metadata, Content: w.Content}
		if m.MsgType() == "status" && w.Channel == "iopub" {
			if st, _ := m.Content["execution_state"].(string); k.OnState != nil && st != "starting" {
				k.OnState(st == "busy")
			}
		}
		k.mu.Lock()
		fn := k.waiters[m.ParentID()]
		k.mu.Unlock()
		if fn != nil {
			fn(m)
		}
	}
}

// Remote reports whether the kernel runs on a server.
func (k *Kernel) Remote() bool { return k.rem != nil }
