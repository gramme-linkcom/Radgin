package radgix

import (
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// pump runs what the goroutines posted to the UI thread until cond holds.
func pump(t *testing.T, env *fakeEnv, cond func() bool) {
	t.Helper()
	end := time.After(10 * time.Second)
	for !cond() {
		select {
		case fn := <-env.posts:
			fn()
		case <-end:
			t.Fatal("timed out")
		}
	}
}

func TestHostsInManifest(t *testing.T) {
	for _, c := range []struct {
		m  string
		ok bool
	}{
		{`{"id":"x1","name":"X","version":"1","api":2,"permissions":["net"],"hosts":["api.example.com","*.example.org"]}`, true},
		{`{"id":"x1","name":"X","version":"1","api":2,"permissions":["net"]}`, false},
		{`{"id":"x1","name":"X","version":"1","api":2,"permissions":["net"],"hosts":["https://a.com"]}`, false},
		{`{"id":"x1","name":"X","version":"1","api":2,"permissions":["net"],"hosts":["*"]}`, false},
	} {
		if _, err := ParseManifest([]byte(c.m)); (err == nil) != c.ok {
			t.Errorf("%s: err %v", c.m, err)
		}
	}
	m := Manifest{Hosts: []string{"api.example.com", "*.example.org"}}
	for h, want := range map[string]bool{"api.example.com": true, "API.example.com": true, "x.example.com": false,
		"a.example.org": true, "a.b.example.org": true, "example.org": false, "evil-example.org": false} {
		if m.hostAllowed(h) != want {
			t.Errorf("%s: %v", h, !want)
		}
	}
}

func TestNetFetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Got", r.Method+" "+r.Header.Get("X-Key")+" "+string(b))
		w.WriteHeader(201)
		io.WriteString(w, "hello")
	}))
	defer srv.Close()
	env := &fakeEnv{posts: make(chan func(), 16)}
	h := loadExt(t, env, `{"id":"ext","name":"E","version":"1","api":2,"permissions":["net"],"hosts":["api.example.com"]}`, `
		var got = "", bad = "", refused = "";
		radgix.command("go", "go", function(){
			radgix.net.fetch({url: "`+srv.URL+`/x", method: "post", headers: {"X-Key": "k"}, body: "b"}, function(err, res){
				got = err ? "ERR " + err : res.status + " " + res.body + " " + res.headers["x-got"];
				radgix.log("answered");
			});
			try { radgix.net.fetch({url: "https://other.example.com/"}, function(){}); } catch (e) { refused = "" + e; }
			try { radgix.net.fetch({url: "http://api.example.com/"}, function(){}); } catch (e) { bad = "" + e; }
		});
		radgix.command("result", "r", function(){ radgix.log(got + "|" + bad + "|" + refused); });
	`, "net")
	e := h.Exts()[0]
	if e.Err != "" {
		t.Fatal(e.Err)
	}
	h.RunCommand("ext", "go")
	pump(t, env, func() bool { return len(e.Log()) > 0 && e.inflight == 0 })
	h.RunCommand("ext", "result")
	log := strings.Join(e.Log(), "\n")
	if !strings.Contains(log, "201 hello POST k b|") || !strings.Contains(log, "https") || !strings.Contains(log, "hosts") {
		t.Fatalf("log %q", log)
	}
	// without the permission
	h2 := loadExt(t, &fakeEnv{posts: make(chan func(), 4)}, `{"id":"ext","name":"E","version":"1","api":2,"permissions":["net"],"hosts":["a.com"]}`,
		`radgix.command("go","go",function(){ radgix.net.fetch({url:"`+srv.URL+`"}, function(){}); });`)
	h2.RunCommand("ext", "go")
	if l := strings.Join(h2.Exts()[0].Log(), ""); !strings.Contains(l, "net") {
		t.Errorf("no refusal: %q", l)
	}
}

func TestOAuthLoopback(t *testing.T) {
	var verifier, code string
	tok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		verifier, code = r.PostForm.Get("code_verifier"), r.PostForm.Get("code")
		io.WriteString(w, `{"access_token":"AT","refresh_token":"RT","expires_in":3599}`)
	}))
	defer tok.Close()
	env := &fakeEnv{posts: make(chan func(), 16)}
	h := loadExt(t, env, `{"id":"ext","name":"E","version":"1","api":2,"permissions":["auth"],"hosts":["accounts.example.com"]}`, `
		var r = "";
		radgix.command("in", "in", function(){
			radgix.auth.oauth({authUrl: "https://accounts.example.com/auth", tokenUrl: "`+tok.URL+`/token",
				clientId: "cid", scopes: ["a", "b"], params: {access_type: "offline"}}, function(err, t){
				r = err ? "ERR " + err : t.access_token + "/" + t.refresh_token;
				radgix.log(r);
			});
		});
	`, "auth")
	e := h.Exts()[0]
	if e.Err != "" {
		t.Fatal(e.Err)
	}
	h.RunCommand("ext", "in")
	if len(env.opened) != 1 {
		t.Fatalf("opened %v (log %v)", env.opened, e.Log())
	}
	link, _ := url.Parse(env.opened[0])
	q := link.Query()
	if q.Get("client_id") != "cid" || q.Get("scope") != "a b" || q.Get("access_type") != "offline" || q.Get("code_challenge_method") != "S256" {
		t.Fatalf("link %s", link)
	}
	// a wrong state is not taken; then the browser comes back
	res, _ := http.Get(q.Get("redirect_uri") + "/?state=wrong&code=X")
	res.Body.Close()
	res, err := http.Get(q.Get("redirect_uri") + "/?state=" + url.QueryEscape(q.Get("state")) + "&code=C1")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	pump(t, env, func() bool { return len(e.Log()) > 0 })
	if l := e.Log()[0]; !strings.HasSuffix(l, "AT/RT") {
		t.Fatalf("log %q", l)
	}
	sum := sha256.Sum256([]byte(verifier))
	if code != "C1" || base64.RawURLEncoding.EncodeToString(sum[:]) != q.Get("code_challenge") {
		t.Errorf("code %q, verifier does not match the challenge", code)
	}
}

func TestSecrets(t *testing.T) {
	t.Setenv("RADGIX_DIR", t.TempDir())
	env := &fakeEnv{}
	h := loadExt(t, env, `{"id":"ext","name":"E","version":"1","api":2,"permissions":["secrets"]}`, `
		radgix.command("set", "s", function(){ radgix.secrets.set("tok", "秘密 value"); });
		radgix.command("get", "g", function(){ radgix.log("got " + radgix.secrets.get("tok")); });
		radgix.command("del", "d", function(){ radgix.secrets.delete("tok"); });
		radgix.command("bad", "b", function(){ radgix.secrets.set("../x", "v"); });
	`, "secrets")
	e := h.Exts()[0]
	for _, c := range []string{"set", "get", "del", "get", "bad"} {
		h.RunCommand("ext", c)
	}
	l := e.Log()
	if len(l) != 3 || !strings.HasSuffix(l[0], "got 秘密 value") || !strings.HasSuffix(l[1], "got null") || !strings.Contains(l[2], "キー") {
		t.Fatalf("log %q", l)
	}
	h.RunCommand("ext", "set")
	b, _ := readFileString(e.secretFile())
	if strings.Contains(b, "value") || strings.Contains(b, base64.StdEncoding.EncodeToString([]byte("秘密 value"))) {
		t.Errorf("stored in the clear: %s", b)
	}
}

func TestKernelProvider(t *testing.T) {
	env := &fakeEnv{posts: make(chan func(), 4)}
	h := loadExt(t, env, `{"id":"ext","name":"E","version":"1","api":2,"permissions":["kernel"]}`, `
		radgix.kernel.provide({id: "gpu", label: "Remote (GPU)", detail: "d", connect: function(done){
			done(null, {url: "https://k.example.com/base", headers: {"X-Token": "t"}});
		}});
		radgix.kernel.provide({id: "bad", label: "Bad", connect: function(done){ done("no quota"); }});
		radgix.kernel.provide({id: "throws", label: "T", connect: function(done){ throw new Error("boom"); }});
	`, "kernel")
	ks := h.Kernels()
	if len(ks) != 3 || ks[0].Label != "Remote (GPU)" {
		t.Fatalf("kernels %+v (%s)", ks, h.Exts()[0].Err)
	}
	var gotURL, gotErr string
	var gotHdr map[string]string
	done := func(u string, hdr map[string]string, err error) {
		gotURL, gotHdr = u, hdr
		if err != nil {
			gotErr = err.Error()
		}
	}
	h.ConnectKernel("ext", "gpu", done)
	if gotURL != "https://k.example.com/base" || gotHdr["X-Token"] != "t" {
		t.Errorf("url %q hdr %v", gotURL, gotHdr)
	}
	h.ConnectKernel("ext", "bad", done)
	if gotErr != "no quota" {
		t.Errorf("err %q", gotErr)
	}
	gotErr = ""
	h.ConnectKernel("ext", "throws", done)
	if gotErr == "" {
		t.Error("a throwing connect gave no error")
	}
}

func readFileString(p string) (string, error) {
	b, err := os.ReadFile(p)
	return string(b), err
}
