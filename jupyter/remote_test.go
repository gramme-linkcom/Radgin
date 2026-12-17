package jupyter

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// serverFrame writes an unmasked frame, as a server does.
func serverFrame(w io.Writer, p []byte) {
	h := []byte{0x81}
	if len(p) < 126 {
		h = append(h, byte(len(p)))
	} else {
		h = append(h, 126)
		h = binary.BigEndian.AppendUint16(h, uint16(len(p)))
	}
	w.Write(append(h, p...))
}

// a Jupyter server with one fake kernel: it answers kernel_info and
// execute requests (printing the code back on iopub).
func fakeServer(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token secret" && r.Header.Get("X-Proxy-Token") != "P" { // a token, or a proxy key header (Colab)
			w.WriteHeader(403)
			return
		}
		switch {
		case r.Method == "POST" && r.URL.Path == "/api/kernels":
			w.Write([]byte(`{"id":"k1","name":"python3"}`))
			return
		case r.Method == "DELETE":
			w.WriteHeader(204)
			return
		case strings.HasSuffix(r.URL.Path, "/channels"):
		default:
			w.WriteHeader(404)
			return
		}
		h := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		c, brw, _ := w.(http.Hijacker).Hijack()
		defer c.Close()
		brw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + base64.StdEncoding.EncodeToString(h[:]) + "\r\n\r\n")
		brw.Flush()
		ws := &wsConn{c: c, r: bufio.NewReader(brw)}
		for {
			b, err := ws.Read()
			if err != nil {
				return
			}
			var m wsMsg
			json.Unmarshal(b, &m)
			reply := func(ch, typ string, content map[string]any) {
				out, _ := json.Marshal(wsMsg{Header: map[string]any{"msg_type": typ, "msg_id": NewID()}, ParentHeader: m.Header, Content: content, Channel: ch})
				serverFrame(c, out)
			}
			switch m.Header["msg_type"] {
			case "kernel_info_request":
				reply("shell", "kernel_info_reply", map[string]any{"status": "ok"})
			case "execute_request":
				reply("iopub", "status", map[string]any{"execution_state": "busy"})
				reply("iopub", "stream", map[string]any{"name": "stdout", "text": m.Content["code"]})
				reply("shell", "execute_reply", map[string]any{"status": "ok"})
				reply("iopub", "status", map[string]any{"execution_state": "idle"})
			}
		}
	}))
}

func TestRemoteKernel(t *testing.T) {
	srv := fakeServer(t)
	defer srv.Close()
	base, tok, _ := ParseServer(srv.URL + "/lab?token=secret")
	if base != srv.URL || tok != "secret" {
		t.Fatalf("parse: %s %s", base, tok)
	}
	if _, err := StartRemote(srv.URL+"/lab?token=wrong", ""); err == nil {
		t.Fatal("a wrong token should fail")
	}
	k, err := StartRemote(srv.URL+"/lab?token=secret", "")
	if err != nil {
		t.Fatal(err)
	}
	defer k.Kill()
	got := make(chan string, 4)
	k.Execute("print(1)", func(m *Msg) {
		if m.MsgType() == "stream" {
			got <- m.Content["text"].(string)
		}
	}, func() { got <- "done" })
	for _, want := range []string{"print(1)", "done"} {
		select {
		case s := <-got:
			if s != want {
				t.Fatalf("got %q want %q", s, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no answer")
		}
	}
}

// A server behind a proxy that wants its own header on every request (REST
// and WebSocket), as the Colab runtimes do.
func TestRemoteKernelWithHeaders(t *testing.T) {
	srv := fakeServer(t)
	defer srv.Close()
	if _, err := StartRemoteWith(srv.URL+"/", "", map[string]string{"X-Proxy-Token": "wrong"}, ""); err == nil {
		t.Fatal("a wrong key should fail")
	}
	k, err := StartRemoteWith(srv.URL+"/", "", map[string]string{"X-Proxy-Token": "P"}, "")
	if err != nil {
		t.Fatal(err)
	}
	defer k.Kill()
	done := make(chan bool, 1)
	k.Execute("1", func(*Msg) {}, func() { done <- true })
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("no answer")
	}
}
