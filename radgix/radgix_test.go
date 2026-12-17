package radgix

import (
	"archive/zip"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// makePack writes a .rep with the given files (name -> content).
func makePack(t *testing.T, files map[string]string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "x.rep")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for n, c := range files {
		w, _ := zw.Create(n)
		w.Write([]byte(c))
	}
	zw.Close()
	f.Close()
	return p
}

const goodManifest = `{"id":"hello","name":"Hello","version":"1.0.0","api":1,"permissions":["ui","editor.read"]}`

func TestParseManifest(t *testing.T) {
	m, err := ParseManifest([]byte(goodManifest))
	if err != nil || m.Main != "main.js" || !m.Has("ui") || m.Has("editor.write") {
		t.Fatalf("%+v, %v", m, err)
	}
	bad := map[string]string{
		"id":     `{"id":"Bad Id","name":"n","version":"1","api":1}`,
		"api":    `{"id":"ok","name":"n","version":"1","api":99}`,
		"noapi":  `{"id":"ok","name":"n","version":"1"}`,
		"perm":   `{"id":"ok","name":"n","version":"1","api":1,"permissions":["process"]}`,
		"dup":    `{"id":"ok","name":"n","version":"1","api":1,"permissions":["ui","ui"]}`,
		"main":   `{"id":"ok","name":"n","version":"1","api":1,"main":"../x.js"}`,
		"mainjs": `{"id":"ok","name":"n","version":"1","api":1,"main":"x.txt"}`,
		"name":   `{"id":"ok","name":"","version":"1","api":1}`,
		"json":   `{`,
	}
	for k, v := range bad {
		if _, err := ParseManifest([]byte(v)); err == nil {
			t.Errorf("%s: should be refused", k)
		}
	}
}

func TestInspectAndInstall(t *testing.T) {
	p := makePack(t, map[string]string{"extension.json": goodManifest, "main.js": "1", "lib/a.js": "2"})
	info, err := Inspect(p)
	if err != nil || info.Manifest.ID != "hello" || len(info.SHA256) != 64 || info.File != "x.rep" || info.Files != 3 {
		t.Fatalf("%+v, %v", info, err)
	}
	root := t.TempDir()
	// a wrong checksum stops before anything is written
	if _, err := Install(p, root, strings.Repeat("0", 64)); err == nil {
		t.Fatal("a wrong checksum was accepted")
	}
	if ents, _ := os.ReadDir(root); len(ents) != 0 {
		t.Errorf("written despite the wrong checksum: %v", ents)
	}
	// the right one (typed with sha256: and upper case) installs
	if _, err := Install(p, root, "SHA256:"+strings.ToUpper(info.SHA256)); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"extension.json", "main.js", "lib/a.js"} {
		if _, err := os.Stat(filepath.Join(root, "hello", filepath.FromSlash(f))); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
	// installing again replaces it and leaves nothing behind
	if _, err := Install(p, root, ""); err != nil {
		t.Fatal(err)
	}
	ents, _ := os.ReadDir(root)
	if len(ents) != 1 {
		t.Errorf("leftovers: %v", ents)
	}
	if !SumMatches(" sha256:"+info.SHA256, info.SHA256) || SumMatches("", info.SHA256) {
		t.Error("SumMatches")
	}
}

func TestPackRefusals(t *testing.T) {
	cases := map[string]map[string]string{
		"zip-slip":    {"extension.json": goodManifest, "main.js": "1", "../evil.js": "x"},
		"absolute":    {"extension.json": goodManifest, "main.js": "1", "/etc/x": "x"},
		"backslash":   {"extension.json": goodManifest, "main.js": "1", `..\evil.js`: "x"},
		"drive":       {"extension.json": goodManifest, "main.js": "1", "C:/evil.js": "x"},
		"no manifest": {"main.js": "1"},
		"no main":     {"extension.json": goodManifest},
		"bad json":    {"extension.json": "{", "main.js": "1"},
	}
	for name, files := range cases {
		p := makePack(t, files)
		root := t.TempDir()
		if _, err := Install(p, root, ""); err == nil {
			t.Errorf("%s: installed", name)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(root), "evil.js")); err == nil {
			t.Errorf("%s: wrote outside", name)
		}
	}
	// not a zip at all
	junk := filepath.Join(t.TempDir(), "j.rep")
	os.WriteFile(junk, []byte("not a zip"), 0o644)
	if _, err := Inspect(junk); err == nil {
		t.Error("junk accepted")
	}
	if !IsPack("A.REP") || IsPack("a.zip") {
		t.Error("IsPack")
	}
}

func TestStore(t *testing.T) {
	root := t.TempDir()
	s := &Store{Root: root}
	p := makePack(t, map[string]string{"extension.json": goodManifest, "main.js": "1"})
	if _, err := Install(p, root, ""); err != nil {
		t.Fatal(err)
	}
	l := s.List()
	if len(l) != 1 || l[0].State.Enabled || len(l[0].Granted()) != 0 {
		t.Fatalf("%+v", l)
	}
	s.Update("hello", func(st *State) { st.Enabled, st.Approved = true, []string{"ui", "process"} })
	l = s.List()
	if !l[0].State.Enabled || len(l[0].Granted()) != 1 || l[0].Granted()[0] != "ui" {
		t.Errorf("granted = %v", l[0].Granted()) // only what is both asked and approved
	}
	// a broken extension is listed with the reason and never enabled
	os.MkdirAll(filepath.Join(root, "broken"), 0o755)
	os.WriteFile(filepath.Join(root, "broken", "extension.json"), []byte("{"), 0o644)
	s.Update("broken", func(st *State) { st.Enabled = true })
	for _, it := range s.List() {
		if it.Manifest.ID == "broken" && (it.Err == "" || it.State.Enabled) {
			t.Errorf("broken: %+v", it)
		}
	}
	if err := s.Remove("hello"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "hello")); err == nil {
		t.Error("not removed")
	}
	if s.Remove("../x") == nil {
		t.Error("removed a path outside")
	}
}

// ---- host

type fakeEnv struct {
	notes, statuses []string
	path, text, sel string
	ws              string
	redraws         int
	posts           chan func()
	opened          []string
}

func (f *fakeEnv) Notify(ext, m string)      { f.notes = append(f.notes, ext+":"+m) }
func (f *fakeEnv) Status(ext, s, tip string) { f.statuses = append(f.statuses, s) }
func (f *fakeEnv) EditorPath() string        { return f.path }
func (f *fakeEnv) EditorText() string        { return f.text }
func (f *fakeEnv) EditorSelection() string   { return f.sel }
func (f *fakeEnv) ReplaceSelection(s string) { f.text = strings.Replace(f.text, f.sel, s, 1) }
func (f *fakeEnv) SetText(s string)          { f.text = s }
func (f *fakeEnv) WorkspaceDir() string      { return f.ws }
func (f *fakeEnv) Redraw()                   { f.redraws++ }
func (f *fakeEnv) OpenURL(u string)          { f.opened = append(f.opened, u) }
func (f *fakeEnv) Post(fn func()) {
	if f.posts == nil {
		panic("Post without posts")
	}
	f.posts <- fn
}

// loadExt installs a one-file extension and loads it with the permissions given.
func loadExt(t *testing.T, env *fakeEnv, manifest, js string, approved ...string) *Host {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "ext")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "extension.json"), []byte(manifest), 0o644)
	os.WriteFile(filepath.Join(dir, "main.js"), []byte(js), 0o644)
	m, err := ParseManifest([]byte(manifest))
	if err != nil {
		t.Fatal(err)
	}
	h := &Host{Env: env, Limit: 150 * time.Millisecond}
	h.Load([]Installed{{Manifest: m, Dir: dir, State: State{Enabled: true, Approved: approved}}})
	return h
}

const man = `{"id":"ext","name":"Ext","version":"1","api":1,"permissions":["ui","editor.read","editor.write","fs.read"]}`

func TestHostCommandsEventsStatus(t *testing.T) {
	env := &fakeEnv{path: "a.cpp", text: "hello world", sel: "world"}
	h := loadExt(t, env, man, `
		let n = 0;
		radgix.command("hi", "あいさつ", function(){ radgix.ui.notify("hi " + radgix.editor.getSelection()); });
		radgix.on("save", function(e){ n++; radgix.ui.status("saved " + n + " " + e.path); });
		radgix.command("up", "大文字にする", function(){ radgix.editor.replaceSelection(radgix.editor.getSelection().toUpperCase()); });
	`, "ui", "editor.read", "editor.write")
	if e := h.Exts()[0]; e.Err != "" {
		t.Fatal(e.Err)
	}
	cmds := h.Commands()
	if len(cmds) != 2 || cmds[0].Title != "あいさつ" {
		t.Fatalf("commands = %+v", cmds)
	}
	h.RunCommand("ext", "hi")
	if len(env.notes) != 1 || env.notes[0] != "ext:hi world" {
		t.Errorf("notes = %v", env.notes)
	}
	h.Emit("save", map[string]any{"path": "a.cpp"})
	h.Emit("save", map[string]any{"path": "b.cpp"})
	if len(env.statuses) != 2 || env.statuses[1] != "saved 2 b.cpp" {
		t.Errorf("statuses = %v", env.statuses)
	}
	h.RunCommand("ext", "up")
	if env.text != "hello WORLD" {
		t.Errorf("text = %q", env.text)
	}
}

func TestHostPermissions(t *testing.T) {
	env := &fakeEnv{text: "secret"}
	// asked for but not approved, and not asked for at all
	h := loadExt(t, env, `{"id":"ext","name":"E","version":"1","api":1,"permissions":["editor.read"]}`, `
		radgix.command("a", "a", function(){ radgix.editor.getText(); });
		radgix.command("b", "b", function(){ radgix.ui.notify("x"); });
		radgix.command("c", "c", function(){ radgix.editor.setText("x"); });
	`) // nothing approved
	for _, c := range []string{"a", "b", "c"} {
		h.RunCommand("ext", c)
	}
	if len(env.notes) != 0 || env.text != "secret" {
		t.Errorf("a call got through: notes %v text %q", env.notes, env.text)
	}
	log := strings.Join(h.Exts()[0].Log(), "\n")
	if !strings.Contains(log, "許可されていません") || !strings.Contains(log, "permissions に書いてください") {
		t.Errorf("log = %s", log)
	}
}

func TestHostTimeout(t *testing.T) {
	env := &fakeEnv{}
	h := loadExt(t, env, man, `
		radgix.command("loop", "loop", function(){ while(true){} });
		radgix.command("ok", "ok", function(){ radgix.ui.notify("alive"); });
	`, "ui")
	start := time.Now()
	h.RunCommand("ext", "loop")
	if time.Since(start) > 2*time.Second {
		t.Fatal("the loop was not interrupted")
	}
	h.RunCommand("ext", "ok") // the runtime still works after one interrupt
	if len(env.notes) != 1 {
		t.Errorf("after an interrupt: %v", env.notes)
	}
	h.RunCommand("ext", "loop")
	h.RunCommand("ext", "loop") // the third stops it
	e := h.Exts()[0]
	if !e.dead || e.Err == "" {
		t.Errorf("not stopped: dead=%v err=%q", e.dead, e.Err)
	}
	h.RunCommand("ext", "ok")
	if len(env.notes) != 1 {
		t.Error("a stopped extension still runs")
	}
	if len(h.Commands()) != 0 {
		t.Error("a stopped extension keeps its commands")
	}
	// an infinite loop at load time
	h = loadExt(t, env, man, `while(true){}`)
	if h.Exts()[0].Err == "" {
		t.Error("a loop in main.js was not stopped")
	}
}

func TestHostPanel(t *testing.T) {
	env := &fakeEnv{}
	h := loadExt(t, env, man, `
		let items = ["a", "b"], renders = 0;
		radgix.ui.panel({
			title: "Todo",
			render: function(){ renders++; return {type:"column", children:[
				{type:"heading", text:"List " + renders},
				{type:"list", id:"l", items: items},
				{type:"button", id:"add", text:"add"},
				{type:"table", header:["k","v"], rows:[["x", 1]]},
			]}; },
			onEvent: function(id, v){ if(id==="add") items.push("n"+items.length); if(id==="l") radgix.ui.notify("picked "+v); },
		});
	`, "ui")
	e := h.Exts()[0]
	if e.PanelTitle() != "Todo" {
		t.Fatalf("title = %q (%s)", e.PanelTitle(), e.Err)
	}
	n, err := e.PanelNode()
	if err != "" || n == nil || len(n.Children) != 4 || n.Children[0].Text != "List 1" {
		t.Fatalf("node = %+v, %q", n, err)
	}
	if n.Children[3].Rows[0][1] != "1" {
		t.Errorf("table cell = %q", n.Children[3].Rows[0][1])
	}
	// drawn again with no change: render() is not run again
	if n2, _ := e.PanelNode(); n2.Children[0].Text != "List 1" {
		t.Error("render ran without a change")
	}
	e.PanelEvent("add", "")
	n, _ = e.PanelNode()
	if n.Children[0].Text != "List 2" || len(n.Children[1].Items) != 3 {
		t.Errorf("after the event: %+v", n.Children[:2])
	}
	e.PanelEvent("l", "2")
	if len(env.notes) != 1 || env.notes[0] != "ext:picked 2" {
		t.Errorf("notes = %v", env.notes)
	}
}

func TestNodeLimits(t *testing.T) {
	env := &fakeEnv{}
	for name, js := range map[string]string{
		"unknown type":  `{type:"iframe"}`,
		"no id":         `{type:"button", text:"x"}`,
		"not an object": `"text"`,
		"deep":          `(function d(n){ return n===0 ? {type:"text",text:"x"} : {type:"row", children:[d(n-1)]}; })(20)`,
		"many":          `{type:"column", children: Array.from({length:1000}, function(){ return {type:"text",text:"x"}; })}`,
	} {
		h := loadExt(t, env, man, `radgix.ui.panel({render: function(){ return `+js+`; }});`, "ui")
		n, err := h.Exts()[0].PanelNode()
		if n != nil || err == "" {
			t.Errorf("%s: accepted (%q)", name, err)
		}
	}
}

func TestHostFsRead(t *testing.T) {
	ws := t.TempDir()
	os.WriteFile(filepath.Join(ws, "in.txt"), []byte("inside"), 0o644)
	outside := filepath.Join(filepath.Dir(ws), "outside-"+filepath.Base(ws)+".txt")
	os.WriteFile(outside, []byte("outside"), 0o644)
	defer os.Remove(outside)
	env := &fakeEnv{ws: ws}
	h := loadExt(t, env, man, `
		radgix.command("t", "t", function(){
			const out = [];
			for (const p of ["in.txt", "../`+filepath.Base(outside)+`", "missing.txt"]) {
				try { out.push(radgix.fs.read(p)); } catch (e) { out.push("ERR"); }
			}
			radgix.ui.notify(out.join("|"));
		});
	`, "ui", "fs.read")
	h.RunCommand("ext", "t")
	if len(env.notes) != 1 || env.notes[0] != "ext:inside|ERR|ERR" {
		t.Errorf("notes = %v (log %v)", env.notes, h.Exts()[0].Log())
	}
}

func TestHostBrokenAndDisabled(t *testing.T) {
	env := &fakeEnv{}
	h := loadExt(t, env, man, `syntax error here (`)
	if e := h.Exts()[0]; e.Err == "" {
		t.Error("a script error was not reported")
	}
	if len(h.Commands()) != 0 {
		t.Error("a broken extension offers commands")
	}
	// a disabled extension is not loaded at all
	m, _ := ParseManifest([]byte(man))
	h2 := &Host{Env: env}
	h2.Load([]Installed{{Manifest: m, Dir: t.TempDir(), State: State{Enabled: false}}})
	if len(h2.Exts()) != 0 {
		t.Error("a disabled extension was loaded")
	}
}

// TestAPITableMatchesRuntime: what a script sees under radgix.* is exactly
// the API table the type definitions are made from.
func TestAPITableMatchesRuntime(t *testing.T) {
	env := &fakeEnv{}
	h := loadExt(t, env, man, `
		const paths = [];
		function walk(prefix, o) {
			for (const k of Object.keys(o)) {
				const v = o[k], p = prefix ? prefix + "." + k : k;
				if (typeof v === "object" && v !== null) walk(p, v); else paths.push(p);
			}
		}
		walk("", radgix);
		radgix.command("dump", "dump", function(){ radgix.ui.notify(paths.sort().join(",")); });
	`, "ui")
	h.RunCommand("ext", "dump")
	if len(env.notes) != 1 {
		t.Fatalf("no dump: %v", h.Exts()[0].Log())
	}
	got := strings.TrimPrefix(env.notes[0], "ext:")
	var want []string
	for _, e := range API {
		want = append(want, e.Path)
	}
	sort.Strings(want)
	if got != strings.Join(want, ",") {
		t.Errorf("the runtime and the API table differ:\n runtime: %s\n table:   %s", got, strings.Join(want, ","))
	}
	dts := DTS()
	for _, e := range API {
		name := e.Path[strings.LastIndexByte(e.Path, '.')+1:]
		if !strings.Contains(dts, name) {
			t.Errorf("%s is missing from radgix.d.ts", e.Path)
		}
		if e.Perm != "" {
			if _, ok := Permissions[e.Perm]; !ok {
				t.Errorf("%s needs an unknown permission %q", e.Path, e.Perm)
			}
		}
	}
	if !strings.Contains(dts, "namespace ui") || !strings.Contains(dts, "interface PanelNode") {
		t.Error("radgix.d.ts is missing a section")
	}
}

// TestScaffold: the "new extension" files are a valid extension that runs.
func TestScaffold(t *testing.T) {
	root := t.TempDir()
	dir, err := WriteScaffold(root, "my-ext", "My Ext")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := WriteScaffold(root, "my-ext", "again"); err == nil {
		t.Error("an existing id was overwritten")
	}
	if _, err := WriteScaffold(root, "../bad", "x"); err == nil {
		t.Error("a bad id was accepted")
	}
	s := &Store{Root: root}
	s.Update("my-ext", func(st *State) { st.Enabled, st.Approved = true, []string{"ui"} })
	env := &fakeEnv{}
	h := &Host{Env: env, Limit: time.Second}
	h.Load(s.List())
	if len(h.Exts()) != 1 || h.Exts()[0].Err != "" {
		t.Fatalf("scaffold does not run: %+v", h.Exts())
	}
	h.Emit("save", map[string]any{"path": "a"})
	h.RunCommand("my-ext", "hello")
	n, perr := h.Exts()[0].PanelNode()
	if perr != "" || n == nil || n.Children[0].Text != "保存した回数: 1" || len(env.statuses) != 1 || len(env.notes) != 1 {
		t.Errorf("panel %+v %q, statuses %v, notes %v", n, perr, env.statuses, env.notes)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "radgix.d.ts")); string(b) != DTS() {
		t.Error("radgix.d.ts was not written")
	}
}

// TestSamples: the sample extensions of docs/radgix-samples are valid, run
// with the permissions they ask for, and do what the docs say.
func TestSamples(t *testing.T) {
	root := filepath.Join("..", "docs", "radgix-samples")
	ents, err := os.ReadDir(root)
	if err != nil || len(ents) == 0 {
		t.Fatal("no samples", err)
	}
	for _, e := range ents {
		s := &Store{Root: root}
		var item Installed
		for _, it := range s.List() {
			if it.Manifest.ID == e.Name() {
				item = it
			}
		}
		if item.Manifest.ID == "" || item.Err != "" {
			t.Fatalf("%s: %+v", e.Name(), item)
		}
		item.State = State{Enabled: true, Approved: item.Manifest.Permissions}
		env := &fakeEnv{text: "あい う\nえお", sel: ""}
		h := &Host{Env: env, Limit: time.Second}
		h.Load([]Installed{item})
		x := h.Ext(item.Manifest.ID)
		if x == nil || x.Err != "" {
			t.Fatalf("%s: %+v", e.Name(), x)
		}
		switch e.Name() {
		case "word-count":
			h.RunCommand("word-count", "count")
			if len(env.statuses) == 0 || env.statuses[len(env.statuses)-1] != "2 行 / 3 語 / 7 文字" {
				t.Errorf("word-count: %v %v", env.statuses, x.Log())
			}
		case "todo-list":
			n, perr := x.PanelNode()
			if perr != "" || n.Children[1].Type != "text" {
				t.Fatalf("todo first: %+v %q", n, perr)
			}
			x.PanelEvent("add", "牛乳")
			x.PanelEvent("add", "  ")
			n, _ = x.PanelNode()
			if n.Children[1].Type != "list" || len(n.Children[1].Items) != 1 || env.statuses[len(env.statuses)-1] != "Todo 1" {
				t.Errorf("todo add: %+v %v", n, env.statuses)
			}
			x.PanelEvent("todo", "0")
			n, _ = x.PanelNode()
			if n.Children[1].Type != "text" {
				t.Errorf("todo remove: %+v", n)
			}
		}
	}
}

// TestBuildThenInstall: a pack made by Build is accepted by Install, and
// leaves out hidden folders and old packs.
func TestBuildThenInstall(t *testing.T) {
	src := filepath.Join("..", "docs", "radgix-samples", "todo-list")
	tmp := t.TempDir()
	cp := filepath.Join(tmp, "todo-list")
	os.MkdirAll(filepath.Join(cp, ".git"), 0o755)
	for _, n := range []string{"extension.json", "main.js"} {
		b, _ := os.ReadFile(filepath.Join(src, n))
		os.WriteFile(filepath.Join(cp, n), b, 0o644)
	}
	os.WriteFile(filepath.Join(cp, ".git", "x"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(cp, "old.rep"), []byte("x"), 0o644)
	out := filepath.Join(tmp, "todo-list-1.0.0.rep")
	if _, err := Build(cp, out); err != nil {
		t.Fatal(err)
	}
	info, err := Inspect(out)
	if err != nil || info.Files != 2 || info.Manifest.ID != "todo-list" {
		t.Fatalf("%+v %v", info, err)
	}
	root := filepath.Join(tmp, "installed")
	if _, err := Install(out, root, info.SHA256); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(filepath.Join(tmp, "nothing"), filepath.Join(tmp, "x.rep")); err == nil {
		t.Error("built from a folder without a manifest")
	}
}
