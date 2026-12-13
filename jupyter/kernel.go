// Package jupyter runs Jupyter kernels (ZeroMQ + the Jupyter message protocol),
// reads and writes .ipynb files and finds Python environments and kernelspecs.
package jupyter

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"radgin/i18n"
	"strings"
	"sync"
	"time"

	"radgin/core"
)

// ---------------------------------------------------------------- Jupyter kernel client
//
// Starts a kernel from its argv (kernel.json), connects to its shell,
// control and iopub channels and runs code. Messages follow the Jupyter
// messaging protocol 5.3.

type Msg struct {
	Header       map[string]any `json:"header"`
	ParentHeader map[string]any `json:"parent_header"`
	Metadata     map[string]any `json:"metadata"`
	Content      map[string]any `json:"content"`
}

func (m *Msg) MsgType() string { s, _ := m.Header["msg_type"].(string); return s }
func (m *Msg) ParentID() string {
	s, _ := m.ParentHeader["msg_id"].(string)
	return s
}

type Kernel struct {
	cmd                   *exec.Cmd
	key                   []byte
	session               string
	shell, control, iopub *zsock
	connFile              string
	intMode               string
	interruptFn           func()
	rem                   *remote // a kernel on a Jupyter server (remote.go)

	mu      sync.Mutex
	waiters map[string]func(*Msg) // msg_id -> iopub and shell messages for it
	dead    bool
	OnDeath func(error)
	OnState func(busy bool)
}

func NewID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func freePorts(n int) ([]int, error) {
	var ls []net.Listener
	defer func() {
		for _, l := range ls {
			l.Close()
		}
	}()
	var ports []int
	for i := 0; i < n; i++ {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, err
		}
		ls = append(ls, l)
		ports = append(ports, l.Addr().(*net.TCPAddr).Port)
	}
	return ports, nil
}

// StartKernel launches argv ({connection_file} is replaced) in dir and
// connects to it.
func StartKernel(argv []string, env map[string]string, intMode, dir string) (*Kernel, error) {
	ports, err := freePorts(5)
	if err != nil {
		return nil, err
	}
	k := &Kernel{key: []byte(NewID()), session: NewID(), waiters: map[string]func(*Msg){}, intMode: intMode}
	conn := map[string]any{
		"shell_port": ports[0], "iopub_port": ports[1], "stdin_port": ports[2], "control_port": ports[3], "hb_port": ports[4],
		"ip": "127.0.0.1", "key": string(k.key), "transport": "tcp", "signature_scheme": "hmac-sha256", "kernel_name": "",
	}
	b, _ := json.Marshal(conn)
	cf := filepath.Join(os.TempDir(), "radgin-kernel-"+k.session[:12]+".json")
	if err := os.WriteFile(cf, b, 0o600); err != nil {
		return nil, err
	}
	k.connFile = cf
	args := make([]string, len(argv))
	for i, a := range argv {
		args[i] = strings.ReplaceAll(a, "{connection_file}", cf)
	}
	c := exec.Command(args[0], args[1:]...)
	c.Dir = dir
	c.Env = os.Environ()
	// as if the environment were activated (activate.go); the kernel's own
	// env (kernel.json) comes after, so it wins
	for kk, v := range ActivationEnv(args[0]) {
		c.Env = append(c.Env, kk+"="+v)
	}
	for kk, v := range env {
		c.Env = append(c.Env, kk+"="+v)
	}
	c.Env = append(c.Env, "PYTHONIOENCODING=utf-8", "PYDEVD_DISABLE_FILE_VALIDATION=1")
	core.HideWindow(c)
	k.interruptFn = setupInterrupt(c)
	stderr := &core.LimitBuffer{Max: 8 << 10}
	c.Stderr = stderr
	if err := c.Start(); err != nil {
		os.Remove(cf)
		return nil, err
	}
	k.cmd = c
	exited := make(chan error, 1)
	go func() { exited <- c.Wait() }()
	type res struct {
		z   *zsock
		err error
	}
	dial := func(port int, typ string) chan res {
		ch := make(chan res, 1)
		go func() {
			z, err := zdial(fmt.Sprintf("127.0.0.1:%d", port), typ, 60*time.Second)
			ch <- res{z, err}
		}()
		return ch
	}
	chs := []chan res{dial(ports[0], "DEALER"), dial(ports[3], "DEALER"), dial(ports[1], "SUB")}
	var socks []*zsock
	for _, ch := range chs {
		select {
		case r := <-ch:
			if r.err != nil {
				k.Kill()
				return nil, r.err
			}
			socks = append(socks, r.z)
		case err := <-exited:
			for _, s := range socks {
				s.Close()
			}
			os.Remove(cf)
			msg := strings.TrimSpace(stderr.String())
			if msg == "" && err != nil {
				msg = err.Error()
			}
			return nil, errors.New(i18n.T("カーネルが起動直後に終了しました: ") + lastLines(msg, 20))
		}
	}
	k.shell, k.control, k.iopub = socks[0], socks[1], socks[2]
	k.iopub.Subscribe("")
	go k.readLoop(k.iopub)
	go k.readLoop(k.shell)
	go k.readLoop(k.control)
	go func() {
		err := <-exited
		k.mu.Lock()
		wasDead := k.dead
		k.dead = true
		cb := k.OnDeath
		k.mu.Unlock()
		if !wasDead && cb != nil {
			if err == nil {
				err = errors.New(i18n.T("カーネルが終了しました"))
			}
			cb(errors.New(lastLines(strings.TrimSpace(stderr.String()), 20) + " " + err.Error()))
		}
	}()
	// wait until it answers (iopub subscriptions take a moment to settle)
	ok := make(chan bool, 1)
	for i := 0; i < 40; i++ {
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
		case err := <-exited:
			os.Remove(cf)
			return nil, i18n.Errorf("カーネルが終了しました: %v %s", err, lastLines(stderr.String(), 20))
		case <-time.After(1500 * time.Millisecond):
			k.forget(id)
		}
	}
	k.Kill()
	return nil, errors.New(i18n.T("カーネルが応答しません"))
}

func lastLines(s string, n int) string {
	ls := strings.Split(strings.TrimSpace(s), "\n")
	if len(ls) > n {
		ls = ls[len(ls)-n:]
	}
	return strings.Join(ls, "\n")
}

func (k *Kernel) sign(parts ...[]byte) []byte {
	h := hmac.New(sha256.New, k.key)
	for _, p := range parts {
		h.Write(p)
	}
	return []byte(hex.EncodeToString(h.Sum(nil)))
}

// request sends a message and routes what comes back for it to fn.
func (k *Kernel) request(z *zsock, typ string, content map[string]any, fn func(*Msg)) string {
	id := NewID()
	hdr := map[string]any{"msg_id": id, "session": k.session, "username": "radgin", "date": time.Now().UTC().Format(time.RFC3339Nano),
		"msg_type": typ, "version": "5.3"}
	h, _ := json.Marshal(hdr)
	p, _ := json.Marshal(map[string]any{})
	md := p
	c, _ := json.Marshal(content)
	if fn != nil {
		k.mu.Lock()
		k.waiters[id] = fn
		k.mu.Unlock()
	}
	if k.rem != nil {
		k.sendWS(z.ch, hdr, content)
		return id
	}
	z.Send([][]byte{[]byte("<IDS|MSG>"), k.sign(h, p, md, c), h, p, md, c})
	return id
}

func (k *Kernel) forget(id string) {
	k.mu.Lock()
	delete(k.waiters, id)
	k.mu.Unlock()
}

func (k *Kernel) readLoop(z *zsock) {
	for {
		parts, err := z.Recv()
		if err != nil {
			return
		}
		i := 0
		for i < len(parts) && string(parts[i]) != "<IDS|MSG>" {
			i++
		}
		if len(parts) < i+6 {
			continue
		}
		f := parts[i+1:]
		if !hmac.Equal(f[0], k.sign(f[1], f[2], f[3], f[4])) {
			continue
		}
		m := &Msg{}
		json.Unmarshal(f[1], &m.Header)
		json.Unmarshal(f[2], &m.ParentHeader)
		json.Unmarshal(f[3], &m.Metadata)
		json.Unmarshal(f[4], &m.Content)
		if m.MsgType() == "status" && z == k.iopub {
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

// Execute runs code; fn gets every message about it. done is called once
// the kernel is idle again after it (outputs are complete).
func (k *Kernel) Execute(code string, fn func(*Msg), done func()) string {
	var once sync.Once
	var id string
	gotReply, gotIdle := false, false
	var mu sync.Mutex
	finish := func() {
		once.Do(func() {
			k.forget(id)
			done()
		})
	}
	id = k.request(k.shell, "execute_request", map[string]any{
		"code": code, "silent": false, "store_history": true, "user_expressions": map[string]any{},
		"allow_stdin": false, "stop_on_error": true,
	}, func(m *Msg) {
		fn(m)
		mu.Lock()
		switch m.MsgType() {
		case "execute_reply":
			gotReply = true
		case "status":
			if st, _ := m.Content["execution_state"].(string); st == "idle" {
				gotIdle = true
			}
		}
		end := gotReply && gotIdle
		mu.Unlock()
		if end {
			finish()
		}
	})
	return id
}

// Complete asks for completions at a cursor position.
func (k *Kernel) Complete(code string, pos int, fn func(matches []string, start, end int)) {
	var id string
	id = k.request(k.shell, "complete_request", map[string]any{"code": code, "cursor_pos": pos}, func(m *Msg) {
		if m.MsgType() != "complete_reply" {
			return
		}
		k.forget(id)
		var ms []string
		if a, ok := m.Content["matches"].([]any); ok {
			for _, x := range a {
				if s, ok := x.(string); ok {
					ms = append(ms, s)
				}
			}
		}
		st, _ := m.Content["cursor_start"].(float64)
		en, _ := m.Content["cursor_end"].(float64)
		fn(ms, int(st), int(en))
	})
}

func (k *Kernel) Interrupt() {
	k.request(k.control, "interrupt_request", map[string]any{}, nil)
	if k.intMode != "message" && k.interruptFn != nil {
		k.interruptFn()
	}
}

func (k *Kernel) Shutdown() {
	k.mu.Lock()
	if k.dead {
		k.mu.Unlock()
		return
	}
	k.dead = true
	k.mu.Unlock()
	k.request(k.control, "shutdown_request", map[string]any{"restart": false}, nil)
	go func() {
		time.Sleep(800 * time.Millisecond)
		k.Kill()
	}()
}

func (k *Kernel) Kill() {
	k.mu.Lock()
	k.dead = true
	k.mu.Unlock()
	for _, z := range []*zsock{k.shell, k.control, k.iopub} {
		if z != nil && z.c != nil {
			z.Close()
		}
	}
	if k.cmd != nil && k.cmd.Process != nil {
		core.KillTree(k.cmd.Process.Pid)
	}
	if k.connFile != "" {
		os.Remove(k.connFile)
	}
	if r := k.rem; r != nil {
		r.ws.Close()
		go r.do("DELETE", "/api/kernels/"+r.id, nil)
	}
}

// Eval works out a Python expression quietly (no output, no history, the
// cell counter unchanged) and gives its repr.
func (k *Kernel) Eval(expr string, fn func(repr string, ok bool)) {
	var once sync.Once
	var id string
	id = k.request(k.shell, "execute_request", map[string]any{
		"code": "", "silent": true, "store_history": false,
		"user_expressions": map[string]any{"v": expr}, "allow_stdin": false, "stop_on_error": false,
	}, func(m *Msg) {
		if m.MsgType() != "execute_reply" {
			return
		}
		once.Do(func() {
			k.forget(id)
			ue, _ := m.Content["user_expressions"].(map[string]any)
			v, _ := ue["v"].(map[string]any)
			if st, _ := v["status"].(string); st != "ok" {
				fn("", false)
				return
			}
			data, _ := v["data"].(map[string]any)
			s, _ := data["text/plain"].(string)
			fn(s, true)
		})
	})
}
