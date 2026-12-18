package radgix

import (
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

// The Colab sample, against a fake Colab and a fake Google token endpoint on
// 127.0.0.1: an expired sign-in is renewed; the account's GPUs become
// kernels; an L4 runtime is assigned (GET for the XSRF token, then POST);
// the kernel gets the proxy URL and its headers; the usage is read and shown
// in the panel. Every request says which client it is.
func TestColabSample(t *testing.T) {
	t.Run("with account info", func(t *testing.T) { testColab(t, false) })
	t.Run("private API refused", func(t *testing.T) { testColab(t, true) })
}

// noGapi: colab.pa.googleapis.com answers 403 (a user's own client project),
// as for real; assigning, usage and releasing still work.
func testColab(t *testing.T, noGapi bool) {
	t.Setenv("RADGIX_DIR", t.TempDir())
	var mu sync.Mutex
	var calls []string
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		calls = append(calls, r.Method+" "+r.URL.Path)
		mu.Unlock()
		if r.URL.Path != "/token" && r.Header.Get("X-Colab-Client-Agent") == "" {
			w.WriteHeader(403)
			return
		}
		auth := r.Header.Get("Authorization")
		if noGapi && strings.HasPrefix(r.URL.Path, "/v1/") {
			w.WriteHeader(403)
			io.WriteString(w, `{"error":{"code":403,"message":"Colab Private API has not been used in project 1 before or it is disabled."}}`)
			return
		}
		switch {
		case r.URL.Path == "/token":
			if !strings.Contains(string(b), "grant_type=refresh_token") || !strings.Contains(string(b), "refresh_token=RT") {
				w.WriteHeader(400)
				return
			}
			io.WriteString(w, `{"access_token":"AT2","expires_in":3600}`)
		case r.URL.Path == "/v1/user-info" && auth == "Bearer AT2":
			io.WriteString(w, `{"subscriptionTier":"SUBSCRIPTION_TIER_NONE","paidComputeUnitsBalance":0,"consumptionRateHourly":1.5,"assignmentsCount":0,
				"freeCcuQuotaInfo":{"remainingTokens":"4500"},
				"eligibleAccelerators":[{"variant":"VARIANT_GPU","models":["T4","l4"]}],"ineligibleAccelerators":[{"variant":"VARIANT_GPU","models":["A100"]}]}`)
		case r.URL.Path == "/tun/m/assign" && auth == "Bearer AT2":
			q := r.URL.Query()
			if q.Get("variant") != "GPU" || q.Get("accelerator") != "L4" || q.Get("authuser") != "0" || q.Get("nbh") == "" {
				w.WriteHeader(400)
				return
			}
			if r.Method == "GET" {
				io.WriteString(w, ")]}'\n"+`{"token":"XS","acc":"L4","nbh":"x","p":false,"variant":"GPU"}`)
				return
			}
			if r.Header.Get("X-Goog-Colab-Token") != "XS" {
				w.WriteHeader(403)
				return
			}
			io.WriteString(w, ")]}'\n"+`{"endpoint":"ep1","outcome":4,"runtimeProxyInfo":{"url":"`+srvURL+`/proxy","token":"PROXY","tokenExpiresInSeconds":3600}}`)
		case r.URL.Path == "/tun/m/unassign/ep1" && r.Method == "GET":
			io.WriteString(w, ")]}'\n"+`{"token":"UX"}`)
		case r.URL.Path == "/tun/m/unassign/ep1" && r.Header.Get("X-Goog-Colab-Token") == "UX":
			io.WriteString(w, `{}`)
		case r.URL.Path == "/v1/assignments":
			io.WriteString(w, `{"assignments":[{"endpoint":"ep1"}]}`)
		case r.URL.Path == "/proxy/api/colab/resources" && r.Header.Get("X-Colab-Runtime-Proxy-Token") == "PROXY":
			io.WriteString(w, `{"memory":{"totalBytes":13958643712,"freeBytes":10737418240},"disks":[],
				"gpus":[{"name":"NVIDIA L4","memoryUsedBytes":1073741824,"memoryTotalBytes":24159191040,"gpuUtilization":0.37}]}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL
	dir := filepath.Join("..", "docs", "radgix-samples", "colab")
	mb, _ := os.ReadFile(filepath.Join(dir, "extension.json"))
	js, _ := os.ReadFile(filepath.Join(dir, "main.js"))
	src := string(js)
	for _, u := range []string{"https://colab.research.google.com", "https://colab.pa.googleapis.com"} {
		src = strings.Replace(src, `"`+u+`"`, `"`+srv.URL+`"`, 1)
	}
	src = strings.Replace(src, `"https://oauth2.googleapis.com/token"`, `"`+srv.URL+`/token"`, 1)
	m, err := ParseManifest(mb)
	if err != nil {
		t.Fatal(err)
	}
	env := &fakeEnv{posts: make(chan func(), 64)}
	h := loadExt(t, env, string(mb), src, m.Permissions...)
	h.Limit = 2 * time.Second // the callbacks parse JSON: slow when the machine is busy
	e := h.Exts()[0]
	if e.Err != "" {
		t.Fatal(e.Err)
	}
	// a client and an expired sign-in are stored
	e.secretSet("clientId", ptr("cid"))
	e.secretSet("token", ptr(`{"access":"OLD","refresh":"RT","expiry":1}`))
	// the well-known kinds are kernels from the start
	if ks := h.Kernels(); len(ks) != 7 || ks[1].Label != "Colab (GPU T4)" || ks[2].ID != "gpu-l4" || ks[6].Label != "Colab (TPU V6E1)" {
		t.Fatalf("kernels %+v", ks)
	}
	e.PanelEvent("reload", "")
	var gotURL, gotErr string
	var gotHdr map[string]string
	finished := false
	h.ConnectKernel("colab", "gpu-l4", func(u string, hdr map[string]string, err error) {
		finished, gotURL, gotHdr = true, u, hdr
		if err != nil {
			gotErr = err.Error()
		}
	})
	pump(t, env, func() bool { return finished })
	if gotErr != "" || gotURL != srv.URL+"/proxy" || gotHdr["X-Colab-Runtime-Proxy-Token"] != "PROXY" || gotHdr["X-Colab-Client-Agent"] == "" {
		t.Fatalf("url %q hdr %v err %q\ncalls %v\nlog %v", gotURL, gotHdr, gotErr, calls, e.Log())
	}
	if v, _, _ := e.secretGet("token"); !strings.Contains(v, `"access":"AT2"`) || !strings.Contains(v, `"refresh":"RT"`) {
		t.Errorf("renewed token not kept: %s", v)
	}
	// the usage comes into the panel
	panel := func() string {
		n, _ := e.PanelNode()
		if n == nil {
			return ""
		}
		var b strings.Builder
		var walk func(Node)
		walk = func(n Node) {
			b.WriteString(n.Text + " ")
			for _, r := range n.Rows {
				b.WriteString(strings.Join(r, " ") + " ")
			}
			for _, c := range n.Children {
				walk(c)
			}
		}
		walk(*n)
		return b.String()
	}
	pump(t, env, func() bool { return strings.Contains(panel(), "37%") })
	p := panel()
	want := []string{"Colab (GPU L4)", "NVIDIA L4", "3.0 / 13.0 GB", "GPU T4、GPU L4", "A100", "約 3 時間 0 分"}
	if noGapi {
		want = []string{"Colab (GPU L4)", "NVIDIA L4", "3.0 / 13.0 GB", "このクライアントでは読めません"}
	}
	for _, w := range want {
		if !strings.Contains(p, w) {
			t.Errorf("panel has no %q:\n%s", w, p)
		}
	}
	if strings.Contains(p, "エラー:") {
		t.Errorf("an error in the panel:\n%s", p)
	}
	// releasing: the list (or, refused, the runtimes this extension assigned)
	e.PanelEvent("release", "")
	pump(t, env, func() bool { return strings.Contains(panel(), "1 個のランタイムを解放しました") })
	mu.Lock()
	unassigned := strings.Contains(strings.Join(calls, ","), "POST /tun/m/unassign/ep1")
	mu.Unlock()
	if !unassigned {
		t.Errorf("not unassigned: %v", calls)
	}
}

func ptr(s string) *string { return &s }
