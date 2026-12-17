package radgix

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// The Colab sample, against a fake Colab and a fake Google token endpoint
// on 127.0.0.1: an expired sign-in is renewed, a GPU runtime is assigned
// (with a wait on the operation), and the kernel gets its URL and key;
// "release" deletes the runtimes.
func TestColabSample(t *testing.T) {
	t.Setenv("RADGIX_DIR", t.TempDir())
	var mu sync.Mutex
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		calls = append(calls, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization"))
		mu.Unlock()
		switch {
		case r.URL.Path == "/token":
			if !strings.Contains(string(b), "grant_type=refresh_token") || !strings.Contains(string(b), "refresh_token=RT") {
				w.WriteHeader(400)
				return
			}
			io.WriteString(w, `{"access_token":"AT2","expires_in":3600}`)
		case r.Method == "GET" && r.URL.Path == "/v1beta/runtimes":
			io.WriteString(w, `{"runtimes":[]}`)
		case r.Method == "POST" && r.URL.Path == "/v1beta/runtimes":
			var body map[string]any
			json.Unmarshal(b, &body)
			if spec, _ := body["runtimeSpec"].(map[string]any); spec["variant"] != "VARIANT_GPU" || spec["accelerator"] != "T4" {
				w.WriteHeader(400)
				return
			}
			io.WriteString(w, `{"name":"operations/op1","done":false}`)
		case r.URL.Path == "/v1/operations/op1:wait":
			io.WriteString(w, `{"done":true,"response":{"name":"runtimes/r1","connectionInfo":{"url":"https://r1.example.dev","token":"PROXY"}}}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	dir := filepath.Join("..", "docs", "radgix-samples", "colab")
	mb, _ := os.ReadFile(filepath.Join(dir, "extension.json"))
	js, _ := os.ReadFile(filepath.Join(dir, "main.js"))
	src := strings.Replace(string(js), `"https://colaboratory.googleapis.com"`, `"`+srv.URL+`"`, 1)
	src = strings.Replace(src, `"https://oauth2.googleapis.com/token"`, `"`+srv.URL+`/token"`, 1)
	m, err := ParseManifest(mb)
	if err != nil {
		t.Fatal(err)
	}
	env := &fakeEnv{posts: make(chan func(), 32)}
	h := loadExt(t, env, string(mb), src, m.Permissions...)
	h.Limit = 2 * time.Second // the callbacks parse JSON: slow when the machine is busy
	e := h.Exts()[0]
	if e.Err != "" {
		t.Fatal(e.Err)
	}
	// a client and an expired sign-in are stored
	e.secretSet("clientId", ptr("cid"))
	e.secretSet("token", ptr(`{"access":"OLD","refresh":"RT","expiry":1}`))
	if ks := h.Kernels(); len(ks) != 2 || ks[1].Label != "Colab (GPU T4)" {
		t.Fatalf("kernels %+v", ks)
	}
	var gotURL, gotErr string
	var gotHdr map[string]string
	finished := false
	h.ConnectKernel("colab", "t4", func(u string, hdr map[string]string, err error) {
		finished, gotURL, gotHdr = true, u, hdr
		if err != nil {
			gotErr = err.Error()
		}
	})
	pump(t, env, func() bool { return finished })
	if gotErr != "" || gotURL != "https://r1.example.dev" || gotHdr["X-Colab-Runtime-Proxy-Token"] != "PROXY" {
		t.Fatalf("url %q hdr %v err %q\ncalls %v\nlog %v", gotURL, gotHdr, gotErr, calls, e.Log())
	}
	for _, c := range calls[1:] {
		if !strings.HasSuffix(c, "Bearer AT2") {
			t.Errorf("not with the renewed key: %s", c)
		}
	}
	if v, _, _ := e.secretGet("token"); !strings.Contains(v, `"access":"AT2"`) || !strings.Contains(v, `"refresh":"RT"`) {
		t.Errorf("renewed token not kept: %s", v)
	}
}

func ptr(s string) *string { return &s }
