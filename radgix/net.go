package radgix

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"

	"radgin/i18n"
)

// The parts of the API that reach outside Radgin (API 2): the network (only
// the hosts the extension declared in extension.json), a sign-in in the
// browser (OAuth 2.0 with PKCE, answered on 127.0.0.1), secrets kept
// encrypted for this Windows user, and notebook kernels on a server the
// extension finds (Colab, …). The slow work runs in goroutines; its callback
// runs later on the UI thread, under the usual time limit.

const (
	maxInflight  = 8
	maxBody      = 4 << 20
	maxSecret    = 64 << 10
	maxKernels   = 10
	maxTimers    = 20
	authWait     = 5 * time.Minute
	fetchDefault = 30 * time.Second
)

var hostRe = regexp.MustCompile(`^(\*\.)?[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// validHosts checks extension.json's "hosts".
func validHosts(m Manifest) error {
	if (m.Has("net") || m.Has("auth")) && len(m.Hosts) == 0 {
		return errors.New(i18n.T("権限 net と auth には、つなぐ相手（hosts）が要ります"))
	}
	if len(m.Hosts) > 20 {
		return errors.New(i18n.T("hosts は 20 個までです"))
	}
	for _, h := range m.Hosts {
		if !hostRe.MatchString(h) {
			return i18n.Errorf("hosts の「%s」は、example.com か *.example.com の形にしてください", h)
		}
	}
	return nil
}

// hostAllowed: h is one of the declared hosts ("*.a.com" is any name under a.com).
func (m Manifest) hostAllowed(h string) bool {
	h = strings.ToLower(h)
	for _, p := range m.Hosts {
		if rest, ok := strings.CutPrefix(p, "*"); ok {
			if strings.HasSuffix(h, rest) {
				return true
			}
		} else if h == p {
			return true
		}
	}
	return false
}

func isLoopback(h string) bool { return h == "127.0.0.1" || h == "localhost" || h == "::1" }

// checkURL allows https to a declared host, and http only to this PC.
func (e *Ext) checkURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, i18n.Errorf("URL が正しくありません: %s", clip(raw, 80))
	}
	h := u.Hostname()
	switch {
	case u.Scheme == "http" && isLoopback(h):
		return u, nil
	case u.Scheme != "https":
		return nil, errors.New(i18n.T("https の URL にしてください"))
	case !e.Manifest.hostAllowed(h):
		return nil, i18n.Errorf("「%s」は、この拡張機能の hosts にありません", h)
	}
	return u, nil
}

// later runs fn on the UI thread unless the extension has stopped by then.
func (e *Ext) later(fn func()) {
	e.h.Env.Post(func() {
		if e.dead || e.Err != "" {
			return
		}
		fn()
		e.h.Env.Redraw()
	})
}

func (e *Ext) installNet(api *goja.Object) {
	vm := e.vm
	n := vm.NewObject()
	n.Set("fetch", func(opt *goja.Object, cb goja.Callable) error {
		if err := e.need("net"); err != nil {
			return err
		}
		if opt == nil || cb == nil {
			return errors.New(i18n.T("fetch({url, …}, callback) の引数が正しくありません"))
		}
		u, err := e.checkURL(propString(opt, "url"))
		if err != nil {
			return err
		}
		method := strings.ToUpper(propString(opt, "method"))
		if method == "" {
			method = "GET"
		}
		hdr := propStrings(opt, "headers")
		body := propString(opt, "body")
		timeout := fetchDefault
		if v := opt.Get("timeoutMs"); v != nil {
			if ms := v.ToInteger(); ms > 0 {
				timeout = min(max(time.Duration(ms)*time.Millisecond, time.Second), 2*time.Minute)
			}
		}
		if e.inflight >= maxInflight {
			return i18n.Errorf("同時に送れるのは %d 件までです", maxInflight)
		}
		e.inflight++
		go func() {
			res, err := e.doFetch(method, u.String(), hdr, body, timeout)
			e.h.Env.Post(func() { e.inflight-- })
			e.later(func() {
				if err != nil {
					e.call(cb, vm.ToValue(err.Error()), goja.Null())
				} else {
					e.call(cb, goja.Null(), vm.ToValue(res))
				}
			})
		}()
		return nil
	})
	api.Set("net", n)

	a := vm.NewObject()
	a.Set("oauth", func(opt *goja.Object, cb goja.Callable) error {
		if err := e.need("auth"); err != nil {
			return err
		}
		if opt == nil || cb == nil {
			return errors.New(i18n.T("oauth({authUrl, tokenUrl, clientId, …}, callback) の引数が正しくありません"))
		}
		if e.authBusy {
			return errors.New(i18n.T("サインインの途中です（ブラウザーを見てください）"))
		}
		au, err := url.Parse(propString(opt, "authUrl"))
		if err != nil || au.Scheme != "https" || au.Host == "" {
			return errors.New(i18n.T("authUrl は https の URL にしてください"))
		}
		tu, err := e.checkURL(propString(opt, "tokenUrl"))
		if err != nil {
			return err
		}
		f := oauthFlow{auth: au, token: tu.String(), client: propString(opt, "clientId"), secret: propString(opt, "clientSecret"),
			scopes: propList(opt, "scopes"), params: propStrings(opt, "params")}
		if f.client == "" {
			return errors.New(i18n.T("clientId がありません"))
		}
		link, wait, err := f.start()
		if err != nil {
			return err
		}
		e.authBusy = true
		e.h.Env.OpenURL(link)
		go func() {
			tok, err := wait(e.doFetch)
			e.h.Env.Post(func() { e.authBusy = false })
			e.later(func() {
				if err != nil {
					e.call(cb, vm.ToValue(err.Error()), goja.Null())
				} else {
					e.call(cb, goja.Null(), vm.ToValue(tok))
				}
			})
		}()
		return nil
	})
	api.Set("auth", a)

	s := vm.NewObject()
	s.Set("get", func(key string) (goja.Value, error) {
		if err := e.need("secrets"); err != nil {
			return nil, err
		}
		v, ok, err := e.secretGet(key)
		if err != nil || !ok {
			return goja.Null(), err
		}
		return vm.ToValue(v), nil
	})
	s.Set("set", func(key, value string) error {
		if err := e.need("secrets"); err != nil {
			return err
		}
		return e.secretSet(key, &value)
	})
	s.Set("delete", func(key string) error {
		if err := e.need("secrets"); err != nil {
			return err
		}
		return e.secretSet(key, nil)
	})
	api.Set("secrets", s)

	k := vm.NewObject()
	k.Set("provide", func(opt *goja.Object) error {
		if err := e.need("kernel"); err != nil {
			return err
		}
		if opt == nil {
			return errors.New(i18n.T("provide({id, label, connect}) の引数がありません"))
		}
		p := KernelProvider{Ext: e.Manifest.ID, ID: clip(propString(opt, "id"), 40), Label: clip(propString(opt, "label"), 60),
			Detail: clip(propString(opt, "detail"), 120)}
		if v := opt.Get("connect"); v != nil {
			p.connect, _ = goja.AssertFunction(v)
		}
		if p.ID == "" || p.Label == "" || p.connect == nil {
			return errors.New(i18n.T("provide には id・label・connect（関数）が要ります"))
		}
		for i, q := range e.kernels {
			if q.ID == p.ID {
				e.kernels[i] = p
				return nil
			}
		}
		if len(e.kernels) >= maxKernels {
			return i18n.Errorf("カーネルは %d 個までです", maxKernels)
		}
		e.kernels = append(e.kernels, p)
		return nil
	})
	api.Set("kernel", k)
}

// doFetch sends one request. A redirect must stay with the allowed hosts.
func (e *Ext) doFetch(method, raw string, hdr map[string]string, body string, timeout time.Duration) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, raw, rd)
	if err != nil {
		return nil, err
	}
	for k, v := range hdr {
		if !strings.EqualFold(k, "host") {
			req.Header.Set(k, v)
		}
	}
	c := &http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New(i18n.T("リダイレクトが多すぎます"))
		}
		_, err := e.checkURL(r.URL.String())
		return err
	}}
	res, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxBody {
		return nil, errors.New(i18n.T("応答が大きすぎます（4 MB まで）"))
	}
	h := map[string]any{}
	for k, v := range res.Header {
		h[strings.ToLower(k)] = strings.Join(v, ", ")
	}
	return map[string]any{"status": res.StatusCode, "headers": h, "body": string(b)}, nil
}

// ---- OAuth 2.0 in the browser (authorization code with PKCE, loopback)

type oauthFlow struct {
	auth           *url.URL
	token          string
	client, secret string
	scopes         []string
	params         map[string]string
}

func randomString(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// start listens on 127.0.0.1 and returns the link to open, and wait, which
// waits for the browser to come back and trades the code for the tokens.
func (f oauthFlow) start() (string, func(fetch func(string, string, map[string]string, string, time.Duration) (map[string]any, error)) (map[string]any, error), error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	redirect := fmt.Sprintf("http://127.0.0.1:%d", ln.Addr().(*net.TCPAddr).Port)
	verifier, state := randomString(48), randomString(24)
	sum := sha256.Sum256([]byte(verifier))
	q := f.auth.Query()
	q.Set("client_id", f.client)
	q.Set("redirect_uri", redirect)
	q.Set("response_type", "code")
	q.Set("scope", strings.Join(f.scopes, " "))
	q.Set("state", state)
	q.Set("code_challenge", base64.RawURLEncoding.EncodeToString(sum[:]))
	q.Set("code_challenge_method", "S256")
	for k, v := range f.params {
		q.Set(k, v)
	}
	link := *f.auth
	link.RawQuery = q.Encode()

	type answer struct{ code, err string }
	got := make(chan answer, 1)
	var once sync.Once
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query()
		if v.Get("state") != state {
			http.NotFound(w, r)
			return
		}
		a := answer{code: v.Get("code"), err: v.Get("error")}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		msg := i18n.T("サインインしました。Radgin に戻ってください。このタブは閉じてかまいません。")
		if a.code == "" {
			msg = i18n.T("サインインできませんでした。Radgin に戻ってください。")
		}
		fmt.Fprintf(w, "<!doctype html><meta charset=utf-8><title>Radgin</title><p style=\"font:16px sans-serif;margin:3em\">%s</p>", msg)
		once.Do(func() { got <- a })
	})}
	go srv.Serve(ln)
	wait := func(fetch func(string, string, map[string]string, string, time.Duration) (map[string]any, error)) (map[string]any, error) {
		defer srv.Close()
		var a answer
		select {
		case a = <-got:
		case <-time.After(authWait):
			return nil, errors.New(i18n.T("サインインが 5 分以内に終わりませんでした"))
		}
		if a.code == "" {
			if a.err == "" {
				a.err = "no code"
			}
			return nil, i18n.Errorf("サインインできませんでした: %s", a.err)
		}
		form := url.Values{"grant_type": {"authorization_code"}, "code": {a.code}, "redirect_uri": {redirect},
			"client_id": {f.client}, "code_verifier": {verifier}}
		if f.secret != "" {
			form.Set("client_secret", f.secret)
		}
		res, err := fetch("POST", f.token, map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, form.Encode(), fetchDefault)
		if err != nil {
			return nil, err
		}
		var tok map[string]any
		if json.Unmarshal([]byte(res["body"].(string)), &tok) != nil {
			return nil, errors.New(i18n.T("鍵の応答を読めません"))
		}
		if st := res["status"].(int); st >= 300 {
			return nil, i18n.Errorf("鍵をもらえませんでした（%d）: %v", st, tok["error_description"])
		}
		return tok, nil
	}
	return link.String(), wait, nil
}

// ---- secrets: kept per extension, encrypted for this Windows user (DPAPI)

var keyRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

func (e *Ext) secretFile() string {
	return filepath.Join(Dir(), ".secrets", e.Manifest.ID+".json")
}

func (e *Ext) secrets() map[string]string {
	m := map[string]string{}
	if b, err := os.ReadFile(e.secretFile()); err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}

func (e *Ext) secretGet(key string) (string, bool, error) {
	if !keyRe.MatchString(key) {
		return "", false, errors.New(i18n.T("キーは英数字と . _ - の 64 文字までです"))
	}
	enc, ok := e.secrets()[key]
	if !ok {
		return "", false, nil
	}
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err == nil {
		raw, err = unprotect(raw)
	}
	if err != nil {
		return "", false, errors.New(i18n.T("保存した値を読めません（別のユーザーか PC で保存されたものです）"))
	}
	return string(raw), true, nil
}

// secretSet stores value (nil deletes the key).
func (e *Ext) secretSet(key string, value *string) error {
	if !keyRe.MatchString(key) {
		return errors.New(i18n.T("キーは英数字と . _ - の 64 文字までです"))
	}
	m := e.secrets()
	if value == nil {
		delete(m, key)
	} else {
		if len(*value) > maxSecret {
			return errors.New(i18n.T("値が大きすぎます（64 KB まで）"))
		}
		enc, err := protect([]byte(*value))
		if err != nil {
			return err
		}
		m[key] = base64.StdEncoding.EncodeToString(enc)
	}
	b, _ := json.Marshal(m)
	f := e.secretFile()
	if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
		return err
	}
	return os.WriteFile(f, b, 0o600)
}

// ---- notebook kernels

// KernelProvider is a kernel an extension offers for notebooks.
type KernelProvider struct {
	Ext, ID, Label, Detail string
	connect                goja.Callable
}

// Kernels are the kernels the running extensions offer.
func (h *Host) Kernels() []KernelProvider {
	var out []KernelProvider
	for _, e := range h.exts {
		if !e.dead && e.Err == "" && e.granted["kernel"] {
			out = append(out, e.kernels...)
		}
	}
	return out
}

// ConnectKernel asks the extension where its kernel is. done is called once
// on the UI thread: with the Jupyter server's URL and the headers to send, or
// with an error.
func (h *Host) ConnectKernel(ext, id string, done func(url string, headers map[string]string, err error)) {
	e := h.Ext(ext)
	var p *KernelProvider
	if e != nil && !e.dead && e.Err == "" {
		for i := range e.kernels {
			if e.kernels[i].ID == id {
				p = &e.kernels[i]
			}
		}
	}
	if p == nil {
		done("", nil, errors.New(i18n.T("このカーネルを出していた拡張機能が動いていません")))
		return
	}
	var once sync.Once
	finish := func(u string, hdr map[string]string, err error) { once.Do(func() { done(u, hdr, err) }) }
	cb := func(c goja.FunctionCall) goja.Value {
		if a := c.Argument(0); !goja.IsUndefined(a) && !goja.IsNull(a) {
			finish("", nil, errors.New(clip(a.String(), 300)))
			return goja.Undefined()
		}
		o, _ := c.Argument(1).(*goja.Object)
		if o == nil {
			finish("", nil, errors.New(i18n.T("connect が接続先を返しませんでした")))
			return goja.Undefined()
		}
		raw := propString(o, "url")
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" || !(u.Scheme == "https" || u.Scheme == "http" && isLoopback(u.Hostname())) {
			finish("", nil, i18n.Errorf("カーネルの URL が正しくありません: %s", clip(raw, 80)))
			return goja.Undefined()
		}
		finish(raw, propStrings(o, "headers"), nil)
		return goja.Undefined()
	}
	if e.call(p.connect, e.vm.ToValue(cb)) == nil { // it threw, or the extension stopped
		finish("", nil, errors.New(i18n.T("connect がエラーになりました（拡張機能のログを見てください）")))
	}
}

// ---- reading options

// propStrings reads an object of strings ({"a": "b"}); other values are skipped.
func propStrings(o *goja.Object, key string) map[string]string {
	out := map[string]string{}
	if v := o.Get(key); v != nil {
		if m, ok := v.Export().(map[string]any); ok {
			for k, x := range m {
				if s, ok := x.(string); ok {
					out[k] = s
				}
			}
		}
	}
	return out
}

// propList reads an array of strings.
func propList(o *goja.Object, key string) []string {
	var out []string
	if v := o.Get(key); v != nil {
		if a, ok := v.Export().([]any); ok {
			for _, x := range a {
				if s, ok := x.(string); ok {
					out = append(out, s)
				}
			}
		}
	}
	return out
}
