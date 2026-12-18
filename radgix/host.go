package radgix

import (
	"errors"
	"os"
	"path/filepath"
	"radgin/i18n"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
)

// Env is what the app gives the host: the few things an extension may do to
// the editor. Every method is called on the UI thread, from inside a script
// call the host made on that thread.
type Env interface {
	Notify(ext, msg string)
	Status(ext, text, tip string)
	EditorPath() string
	EditorText() string
	EditorSelection() string
	ReplaceSelection(s string)
	SetText(s string)
	WorkspaceDir() string
	Redraw()
	// Post runs fn on the UI thread soon (from any goroutine).
	Post(fn func())
	// OpenURL opens a page in the user's browser.
	OpenURL(u string)
}

// Command is a palette command an extension registered.
type Command struct{ Ext, ID, Title string }

const (
	defaultLimit = 500 * time.Millisecond // one call into a script
	loadLimit    = 2 * time.Second        // running main.js the first time
	maxScript    = 1 << 20
	maxLog       = 200
	maxTimeouts  = 3 // after this many, the extension is stopped
	maxFileRead  = 2 << 20
)

// Host runs the enabled extensions. All its methods are for the UI thread:
// scripts run there, each call under a time limit (a script that loops is
// interrupted), so there is no locking between scripts and the editor.
type Host struct {
	Env   Env
	Limit time.Duration // one call; 0 is the default

	mu   sync.Mutex // guards Log only (read by the UI while drawing)
	exts []*Ext
}

// Ext is one running extension.
type Ext struct {
	Manifest Manifest
	Dir      string
	Err      string // why it stopped, or failed to start

	h        *Host
	granted  map[string]bool
	vm       *goja.Runtime
	handlers map[string][]goja.Callable
	cmds     []Command
	cmdFns   map[string]goja.Callable
	panel    *panelState
	logs     []string
	timeouts int
	dead     bool

	inflight int  // net.fetch calls not answered yet
	timers   int  // radgix.after calls not fired yet
	authBusy bool // a sign-in is waiting for the browser
	kernels  []KernelProvider
}

type panelState struct {
	title   string
	render  goja.Callable
	onEvent goja.Callable
	node    *Node
	dirty   bool
	err     string
	tab     bool   // its own tab in the activity bar (else under 拡張機能)
	icon    string // the tab's icon: a name of Radgin's icons, or "" for the title's first letter
}

// Load starts the enabled, loadable extensions of items (the previous ones
// are dropped).
func (h *Host) Load(items []Installed) {
	for _, e := range h.exts { // their late callbacks are dropped
		e.dead = true
	}
	h.exts = nil
	for _, it := range items {
		if !it.State.Enabled || it.Err != "" {
			continue
		}
		e := &Ext{Manifest: it.Manifest, Dir: it.Dir, h: h, granted: map[string]bool{}}
		for _, p := range it.Granted() {
			e.granted[p] = true
		}
		h.exts = append(h.exts, e)
		e.start()
	}
	h.Emit("start", nil)
}

// Exts are the loaded extensions, including those that failed (see Err).
func (h *Host) Exts() []*Ext { return h.exts }

// Ext finds a loaded extension.
func (h *Host) Ext(id string) *Ext {
	for _, e := range h.exts {
		if e.Manifest.ID == id {
			return e
		}
	}
	return nil
}

func (h *Host) limit() time.Duration {
	if h.Limit > 0 {
		return h.Limit
	}
	return defaultLimit
}

func (e *Ext) fail(msg string) {
	e.Err = msg
	e.addLog(i18n.Tf("エラー: %s", msg))
}

func (e *Ext) addLog(s string) {
	if len(s) > 500 {
		s = s[:500]
	}
	e.h.mu.Lock()
	e.logs = append(e.logs, time.Now().Format("15:04:05 ")+s)
	if len(e.logs) > maxLog {
		e.logs = e.logs[len(e.logs)-maxLog:]
	}
	e.h.mu.Unlock()
}

// Log returns the extension's own log (console.log, radgix.log, errors).
func (e *Ext) Log() []string {
	e.h.mu.Lock()
	defer e.h.mu.Unlock()
	return append([]string(nil), e.logs...)
}

// Commands are the palette commands of the extensions still running.
func (h *Host) Commands() []Command {
	var out []Command
	for _, e := range h.exts {
		if !e.dead && e.Err == "" {
			out = append(out, e.cmds...)
		}
	}
	return out
}

// RunCommand runs a command of an extension.
func (h *Host) RunCommand(extID, cmdID string) {
	if e := h.Ext(extID); e != nil && !e.dead {
		if fn := e.cmdFns[cmdID]; fn != nil {
			e.call(fn)
			h.Env.Redraw()
		}
	}
}

// Emit sends an event ("start", "open", "save") to the extensions that
// listen for it. payload is a plain map.
func (h *Host) Emit(event string, payload map[string]any) {
	for _, e := range h.exts {
		if e.dead || e.Err != "" {
			continue
		}
		for _, fn := range e.handlers[event] {
			e.call(fn, e.vm.ToValue(payload))
		}
	}
}

// call runs a script function under the time limit. It reports errors in the
// extension's log, and stops an extension that keeps running too long.
func (e *Ext) call(fn goja.Callable, args ...goja.Value) goja.Value {
	t := time.AfterFunc(e.h.limit(), func() { e.vm.Interrupt(i18n.T("実行時間の制限を超えました")) })
	v, err := fn(goja.Undefined(), args...)
	if !t.Stop() {
		e.vm.ClearInterrupt()
	}
	if err != nil {
		var ie *goja.InterruptedError
		if errors.As(err, &ie) {
			e.timeouts++
			if e.timeouts >= maxTimeouts {
				e.dead = true
				e.fail(i18n.Tf("実行時間の制限を %d 回超えたので止めました", maxTimeouts))
				return nil
			}
		}
		e.addLog(i18n.Tf("エラー: %s", firstLine(err.Error())))
		return nil
	}
	return v
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// start reads main.js and runs it once (it registers what it offers).
func (e *Ext) start() {
	src, err := os.ReadFile(filepath.Join(e.Dir, filepath.FromSlash(e.Manifest.Main)))
	if err != nil {
		e.fail(i18n.Tf("main を読めません: %v", err))
		return
	}
	if len(src) > maxScript {
		e.fail(i18n.T("main.js が大きすぎます"))
		return
	}
	e.vm = goja.New()
	e.handlers = map[string][]goja.Callable{}
	e.cmdFns = map[string]goja.Callable{}
	e.installAPI()
	t := time.AfterFunc(loadLimit, func() { e.vm.Interrupt(i18n.T("読み込みに時間がかかりすぎました")) })
	_, err = e.vm.RunScript(e.Manifest.Main, string(src))
	if !t.Stop() {
		e.vm.ClearInterrupt()
	}
	if err != nil {
		e.fail(firstLine(err.Error()))
	}
}

// need fails when the extension was not given the permission.
func (e *Ext) need(p string) error {
	if e.granted[p] {
		return nil
	}
	if e.Manifest.Has(p) {
		return i18n.Errorf("権限「%s」は、許可されていません", p)
	}
	return i18n.Errorf("権限「%s」が要ります（extension.json の permissions に書いてください）", p)
}

func (e *Ext) installAPI() {
	vm := e.vm
	env := e.h.Env
	api := vm.NewObject()
	api.Set("api", APIVersion)
	logf := func(c goja.FunctionCall) goja.Value {
		var parts []string
		for _, a := range c.Arguments {
			parts = append(parts, a.String())
		}
		e.addLog(strings.Join(parts, " "))
		return goja.Undefined()
	}
	api.Set("log", logf)
	con := vm.NewObject()
	con.Set("log", logf)
	con.Set("error", logf)
	con.Set("warn", logf)
	vm.Set("console", con)

	api.Set("after", func(ms int64, fn goja.Callable) error {
		if fn == nil {
			return errors.New(i18n.T("after(ms, callback) の引数が正しくありません"))
		}
		if e.timers >= maxTimers {
			return i18n.Errorf("待っているタイマーは %d 個までです", maxTimers)
		}
		e.timers++
		d := min(max(time.Duration(ms)*time.Millisecond, time.Second), time.Hour)
		time.AfterFunc(d, func() {
			e.h.Env.Post(func() { e.timers-- })
			e.later(func() { e.call(fn) })
		})
		return nil
	})
	api.Set("command", func(id, title string, fn goja.Callable) error {
		if id == "" || fn == nil || len(id) > 80 || len(title) > 120 {
			return errors.New(i18n.T("command(id, title, fn) の引数が正しくありません"))
		}
		if len(e.cmds) >= 50 {
			return errors.New(i18n.T("コマンドは 50 個までです"))
		}
		e.cmds = append(e.cmds, Command{Ext: e.Manifest.ID, ID: id, Title: title})
		e.cmdFns[id] = fn
		return nil
	})
	api.Set("on", func(event string, fn goja.Callable) error {
		switch event {
		case "start", "open", "save":
		default:
			return i18n.Errorf("知らないイベント: %q（start / open / save）", event)
		}
		e.handlers[event] = append(e.handlers[event], fn)
		return nil
	})

	ui := vm.NewObject()
	ui.Set("status", func(text string, tip goja.Value) error {
		if err := e.need("ui"); err != nil {
			return err
		}
		t := ""
		if tip != nil && !goja.IsUndefined(tip) && !goja.IsNull(tip) {
			t = tip.String()
		}
		env.Status(e.Manifest.ID, clip(text, 60), clip(t, 200))
		return nil
	})
	ui.Set("notify", func(text string) error {
		if err := e.need("ui"); err != nil {
			return err
		}
		env.Notify(e.Manifest.ID, clip(text, 300))
		return nil
	})
	ui.Set("panel", func(opt *goja.Object) error {
		if err := e.need("ui"); err != nil {
			return err
		}
		if opt == nil {
			return errors.New(i18n.T("panel({title, render, onEvent}) の引数がありません"))
		}
		render, ok := goja.Callable(nil), false
		if v := opt.Get("render"); v != nil {
			render, ok = goja.AssertFunction(v)
		}
		if !ok {
			return errors.New(i18n.T("render は関数にしてください"))
		}
		p := &panelState{title: clip(propString(opt, "title"), 60), render: render, dirty: true, icon: clip(propString(opt, "icon"), 20)}
		if v := opt.Get("tab"); v != nil {
			p.tab = v.ToBoolean()
		}
		if v := opt.Get("onEvent"); v != nil {
			if on, ok := goja.AssertFunction(v); ok {
				p.onEvent = on
			}
		}
		if p.title == "" {
			p.title = e.Manifest.Name
		}
		e.panel = p
		return nil
	})
	ui.Set("refresh", func() error {
		if e.panel != nil {
			e.panel.dirty = true
			env.Redraw()
		}
		return nil
	})
	api.Set("ui", ui)

	ed := vm.NewObject()
	ed.Set("path", func() (string, error) {
		if err := e.need("editor.read"); err != nil {
			return "", err
		}
		return env.EditorPath(), nil
	})
	ed.Set("getText", func() (string, error) {
		if err := e.need("editor.read"); err != nil {
			return "", err
		}
		return env.EditorText(), nil
	})
	ed.Set("getSelection", func() (string, error) {
		if err := e.need("editor.read"); err != nil {
			return "", err
		}
		return env.EditorSelection(), nil
	})
	ed.Set("replaceSelection", func(s string) error {
		if err := e.need("editor.write"); err != nil {
			return err
		}
		env.ReplaceSelection(s)
		return nil
	})
	ed.Set("setText", func(s string) error {
		if err := e.need("editor.write"); err != nil {
			return err
		}
		env.SetText(s)
		return nil
	})
	api.Set("editor", ed)

	fs := vm.NewObject()
	fs.Set("read", func(rel string) (string, error) {
		if err := e.need("fs.read"); err != nil {
			return "", err
		}
		return readInside(env.WorkspaceDir(), rel)
	})
	api.Set("fs", fs)
	e.installNet(api)
	vm.Set("radgix", api)
}

// propString reads a string property; a missing or non-string one is "".
// (goja's Get returns nil for a property that is not there.)
func propString(o *goja.Object, key string) string {
	if v := o.Get(key); v != nil {
		if s, ok := v.Export().(string); ok {
			return s
		}
	}
	return ""
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// readInside reads a file of the opened folder; a path that leaves it (also
// through a link) or a big file is refused.
func readInside(root, rel string) (string, error) {
	if root == "" {
		return "", errors.New(i18n.T("フォルダーが開かれていません"))
	}
	rel = filepath.FromSlash(rel)
	if filepath.IsAbs(rel) {
		return "", errors.New(i18n.T("フォルダーからの相対パスにしてください"))
	}
	p := filepath.Join(root, rel)
	rr, err1 := filepath.EvalSymlinks(root)
	rp, err2 := filepath.EvalSymlinks(p)
	if err1 != nil || err2 != nil {
		return "", errors.New(i18n.T("ファイルを開けません"))
	}
	if r, err := filepath.Rel(rr, rp); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", errors.New(i18n.T("開いているフォルダーの外は読めません"))
	}
	fi, err := os.Stat(rp)
	if err != nil || fi.IsDir() || fi.Size() > maxFileRead {
		return "", errors.New(i18n.T("読めないファイルです（フォルダー、または 2 MB を超えています）"))
	}
	b, err := os.ReadFile(rp)
	return string(b), err
}

// ---- panels

// PanelTitle is the title of the extension's panel ("" when it has none).
func (e *Ext) PanelTitle() string {
	if e.panel == nil {
		return ""
	}
	return e.panel.title
}

// PanelTab says whether the panel wants its own tab in the activity bar,
// and with which icon.
func (e *Ext) PanelTab() (bool, string) {
	if e.panel == nil || e.dead || e.Err != "" {
		return false, ""
	}
	return e.panel.tab, e.panel.icon
}

// PanelNode returns what the panel shows now. The script's render() runs
// only when something changed (a start, an event, refresh()), not per frame.
func (e *Ext) PanelNode() (*Node, string) {
	p := e.panel
	if p == nil || e.dead || e.Err != "" {
		return nil, ""
	}
	if p.dirty {
		p.dirty = false
		v := e.call(p.render)
		switch {
		case v == nil:
			p.err = i18n.T("render がエラーになりました（ログを見てください）")
		default:
			n, err := toNode(v.Export())
			if err != nil {
				p.err = err.Error()
			} else {
				p.node, p.err = &n, ""
			}
		}
	}
	return p.node, p.err
}

// PanelEvent tells the panel's onEvent that a button was pressed, a list row
// chosen or a field entered.
func (e *Ext) PanelEvent(id, value string) {
	p := e.panel
	if p == nil || p.onEvent == nil || e.dead {
		return
	}
	e.call(p.onEvent, e.vm.ToValue(id), e.vm.ToValue(value))
	p.dirty = true
	e.h.Env.Redraw()
}
