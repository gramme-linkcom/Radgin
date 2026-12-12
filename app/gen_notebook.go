package main

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"

	"radgin/core"
	"radgin/editor"
	"radgin/jupyter"
)

// ---------------------------------------------------------------- notebooks (.ipynb)
//
// A notebook tab, laid out like VS Code's: code and Markdown cells, each
// code cell with its outputs; a kernel chosen from the installed Jupyter
// kernels and the Python environments runs them.

const (
	cellIdle = iota
	cellQueued
	cellRunning
)

type nbCell struct {
	raw     map[string]any
	kind    string // code, markdown, raw
	ed      *editor.CodeEditor
	outs    []*jupyter.Output
	count   int // execution count, 0 when none
	state   int
	editing bool // a Markdown cell shows its source
	clearOn bool // clear_output(wait=True) pending
	display map[string]*jupyter.Output

	area                   int // tag for clicks on the cell
	bRun, bUp, bDown, bDel widget.Clickable
	bAddCode, bAddMd       widget.Clickable
	outTag                 int
}

type notebook struct {
	u        *UI
	path     string
	file     *jupyter.File
	cells    []*nbCell
	active   int
	ver      int
	savedVer int
	list     layout.List
	sbar     widget.Scrollbar
	heights  []int // each row's height when last drawn, 0 if never: the scrollbar's measure
	keys     int   // focus tag for the command mode
	lastD    bool
	lastD2   bool
	last0    bool
	scrollTo int // the cell to bring into view, or -1

	k        *jupyter.Kernel
	choice   string // kernel choice key
	kLabel   string
	kLang    string
	kState   string // "", 起動中, idle, busy, 停止
	starting bool
	pending  []*nbCell // to run once the kernel is up

	bKernel, bRunAll, bRestart, bInterrupt, bClear, bAddCode, bAddMd widget.Clickable
	vars                                                             nbVarsUI // gen_notebook_vars.go
	kMenu                                                            bool
	kAway                                                            int
	kBtns                                                            []widget.Clickable
	bEndCode, bEndMd                                                 widget.Clickable
}

func isNotebook(path string) bool { return strings.EqualFold(filepath.Ext(path), ".ipynb") }

func (nb *notebook) dirty() bool { return nb.ver != nb.savedVer }

func (nb *notebook) touch() {
	nb.ver++
	nb.u.stateDirty = true
}

func (u *UI) newCellEditor(nb *notebook, kind, text string) *editor.CodeEditor {
	e := editor.NewCodeEditor(u.f)
	e.FontSize = unit.Sp(u.cfg.FontSize)
	switch kind {
	case "markdown":
		e.Lang = editor.LangMarkdown
	case "raw":
		e.Lang = editor.LangPlain
	default:
		e.Lang = editor.LangFor("x" + nbLangExt(nb.kLang))
	}
	e.NoBreakpoints = true
	e.Fit = true
	e.NoLint = func() bool { return u.cfg.NoLiveCheck }
	e.LintSyntaxOnly = true // the other cells define names this one uses
	e.Snippets = func() []core.Snippet { return core.WithLibrary(u.cfg.Snippets) }
	e.SetText(text)
	e.OnChange = func() { nb.touch() }
	e.OnKey = func(gtx layout.Context, k key.Event) bool { return u.nbEditorKey(gtx, nb, e, k) }
	return e
}

func nbLangExt(lang string) string {
	switch strings.ToLower(lang) {
	case "", "python":
		return ".py"
	case "julia":
		return ".jl"
	case "r":
		return ".r"
	case "c++", "cpp":
		return ".cpp"
	case "javascript":
		return ".js"
	case "typescript":
		return ".ts"
	case "go":
		return ".go"
	case "rust":
		return ".rs"
	case "java":
		return ".java"
	}
	return "." + strings.ToLower(lang)
}

// loadNotebook opens a notebook from data (the file, or unsaved text).
func (u *UI) loadNotebook(path string, data []byte) (*genTab, error) {
	f, err := jupyter.Parse(data)
	if err != nil {
		return nil, err
	}
	nb := &notebook{u: u, path: path, file: f, scrollTo: -1}
	nb.list.Axis = layout.Vertical
	if md, ok := f.Raw["metadata"].(map[string]any); ok {
		if li, ok := md["language_info"].(map[string]any); ok {
			nb.kLang, _ = li["name"].(string)
		}
		if ks, ok := md["kernelspec"].(map[string]any); ok {
			if l, ok := ks["language"].(string); ok && l != "" {
				nb.kLang = l
			}
		}
	}
	for _, raw := range f.Cells {
		kind, _ := raw["cell_type"].(string)
		if kind == "" {
			kind = "code"
		}
		c := &nbCell{raw: raw, kind: kind}
		c.ed = u.newCellEditor(nb, kind, jupyter.SourceText(raw["source"]))
		if kind == "code" {
			if n, ok := raw["execution_count"].(float64); ok {
				c.count = int(n)
			}
			if os, ok := raw["outputs"].([]any); ok {
				for _, o := range os {
					if m, ok := o.(map[string]any); ok {
						c.outs = append(c.outs, jupyter.DecodeOutput(m))
					}
				}
			}
		}
		nb.cells = append(nb.cells, c)
	}
	if len(nb.cells) == 0 {
		nb.cells = append(nb.cells, u.newCell(nb, "code", ""))
	}
	t := u.newTab(path)
	t.nb = nb
	nb.autoChooseKernel()
	return t, nil
}

func (u *UI) newCell(nb *notebook, kind, text string) *nbCell {
	raw := map[string]any{"cell_type": kind, "metadata": map[string]any{}, "source": []any{}}
	if kind == "code" {
		raw["outputs"], raw["execution_count"] = []any{}, nil
	}
	if minor, _ := nb.file.Raw["nbformat_minor"].(float64); minor >= 5 || nb.file.Raw["nbformat_minor"] == 5 {
		raw["id"] = jupyter.NewID()[:8]
	}
	c := &nbCell{raw: raw, kind: kind, ed: u.newCellEditor(nb, kind, text)}
	if kind == "markdown" {
		c.editing = true
	}
	return c
}

// encode gives the notebook's JSON as it is now.
func (nb *notebook) encode() []byte {
	var cells []map[string]any
	for _, c := range nb.cells {
		raw := c.raw
		raw["cell_type"] = c.kind
		raw["source"] = jupyter.SplitSource(c.ed.Text())
		if c.kind == "code" {
			outs := []any{}
			for _, o := range c.outs {
				outs = append(outs, o.Raw)
			}
			raw["outputs"] = outs
			if c.count > 0 {
				raw["execution_count"] = c.count
			} else {
				raw["execution_count"] = nil
			}
		} else {
			delete(raw, "outputs")
			delete(raw, "execution_count")
		}
		cells = append(cells, raw)
	}
	return jupyter.Encode(nb.file.Raw, cells)
}

func (u *UI) saveNotebook(t *genTab, quiet bool) {
	nb := t.nb
	if t.path == "" {
		u.status("ノートブックはエクスプローラーで .ipynb ファイルを作って開いてください", msgBad)
		return
	}
	ver := nb.ver
	if err := os.WriteFile(t.path, nb.encode(), 0o644); err != nil {
		u.status(err.Error(), msgBad)
		return
	}
	nb.savedVer = ver
	u.refreshDirOf(t.path)
	u.stateDirty = true
	if !quiet {
		u.status("保存しました", msgNormal)
	}
}

func (nb *notebook) close() {
	jupyter.DropImages() // the open notebooks decode theirs again when drawn
	if nb.k != nil {
		nb.k.Shutdown()
		nb.k = nil
	}
}

func (nb *notebook) curEditor() *editor.CodeEditor {
	if nb.active < 0 || nb.active >= len(nb.cells) {
		nb.active = 0
	}
	return nb.cells[nb.active].ed
}

// ---------------------------------------------------------------- kernels

type kernelChoice struct {
	key, label, detail string
	argv               []string
	env                map[string]string
	intMode, lang      string
	py                 *jupyter.PyEnv // a Python environment (ipykernel may be missing)
}

func (u *UI) kernelChoices() ([]kernelChoice, bool) {
	envs, specs, done := jupyter.Scan(u.gen.root, false, func() { u.w.Invalidate() })
	var out []kernelChoice
	for _, s := range specs {
		out = append(out, kernelChoice{key: "spec:" + s.Dir, label: s.Display, detail: s.Dir, argv: s.Argv,
			env: s.Env, intMode: s.IntMode, lang: s.Lang})
	}
	for _, e := range envs {
		out = append(out, pyChoice(e))
	}
	for _, s := range u.S.Remotes {
		out = append(out, remoteChoice(s))
	}
	out = append(out, kernelChoice{key: "remote-new", label: "リモートの Jupyter サーバーに接続…", detail: "http://ホスト:8888/?token=… の URL で", lang: "python"})
	out = append(out, kernelChoice{key: "py-manual", label: "Python のパスを指定…", detail: "python.exe を選んで環境に加えます", lang: "python"})
	return out, done
}

func (nb *notebook) autoChooseKernel() {
	u := nb.u
	key := u.S.NbKernels[nb.path]
	want := ""
	if md, ok := nb.file.Raw["metadata"].(map[string]any); ok {
		if ks, ok := md["kernelspec"].(map[string]any); ok {
			want, _ = ks["name"].(string)
		}
	}
	cs, _ := u.kernelChoices()
	for _, c := range cs {
		if key != "" && c.key == key || key == "" && want != "" && strings.HasPrefix(c.key, "spec:") && filepath.Base(c.detail) == want {
			nb.choice, nb.kLabel = c.key, c.label
			return
		}
	}
	if key != "" { // not scanned yet: keep the key, the label comes later
		nb.choice = key
		nb.kLabel = strings.TrimPrefix(strings.TrimPrefix(key, "py:"), "spec:")
		if strings.HasPrefix(key, "py:") {
			nb.kLabel = "Python (" + filepath.Base(filepath.Dir(filepath.Dir(nb.kLabel))) + ")"
		}
	}
}

func (u *UI) chooseKernel(nb *notebook, c kernelChoice) {
	nb.kMenu = false
	if c.key == "py-manual" {
		u.pickPythonPath(func(e jupyter.PyEnv) { u.chooseKernel(nb, pyChoice(e)) })
		return
	}
	if c.key == "remote-new" {
		u.askText("Jupyter サーバーの URL（例: http://192.168.0.10:8888/lab?token=…）", "", func(s string) {
			if _, _, err := jupyter.ParseServer(s); err != nil {
				u.status(err.Error(), msgBad)
				return
			}
			u.rememberRemote(s)
			u.chooseKernel(nb, remoteChoice(s))
		})
		return
	}
	if c.py != nil && !c.py.HasIPyKernel {
		py := c.py.Path
		u.askConfirm(c.label+" には ipykernel がありません。ターミナルでインストールしますか？（pip install ipykernel）", func() {
			cmd := u.runCommandPip(py, "ipykernel")
			u.runInTerminal(cmd)
			jupyter.Scan(u.gen.root, true, func() { u.w.Invalidate() })
			u.status("インストールが終わったら、もう一度カーネルを選んでください", msgNormal)
		})
		return
	}
	if nb.k != nil {
		nb.k.Shutdown()
		nb.k = nil
	}
	nb.choice, nb.kLabel, nb.kState = c.key, c.label, ""
	if u.S.NbKernels == nil {
		u.S.NbKernels = map[string]string{}
	}
	u.S.NbKernels[nb.path] = c.key
	if c.py != nil {
		u.S.PyEnv = c.py.Path
		u.lintGen++ // the Python syntax check follows it
	}
	u.stateDirty = true
	// record it in the notebook, as Jupyter and VS Code do
	md, _ := nb.file.Raw["metadata"].(map[string]any)
	if md != nil {
		name := "python3"
		if strings.HasPrefix(c.key, "spec:") {
			name = filepath.Base(c.detail)
		}
		md["kernelspec"] = map[string]any{"name": name, "display_name": c.label, "language": c.lang}
		nb.kLang = c.lang
		nb.touch()
	}
	u.startNbKernel(nb, &c)
}

func (u *UI) runCommandPip(py, pkg string) string {
	if u.termIsCmd() {
		return cmdQuote(py) + " -m pip install -U " + pkg
	}
	return "& " + psQuote(py) + " -m pip install -U " + pkg
}

func (u *UI) startNbKernel(nb *notebook, c *kernelChoice) {
	if nb.starting {
		return
	}
	if c == nil {
		cs, _ := u.kernelChoices()
		for i := range cs {
			if cs[i].key == nb.choice {
				c = &cs[i]
				break
			}
		}
		if c == nil {
			nb.kMenu = true
			u.status("カーネルを選んでください", msgNormal)
			return
		}
	}
	nb.starting, nb.kState = true, "起動中"
	argv, env, im, dir := c.argv, c.env, c.intMode, filepath.Dir(nb.path)
	label := c.label
	server, isRemote := strings.CutPrefix(c.key, "remote:")
	go func() {
		var k *jupyter.Kernel
		var err error
		if isRemote {
			k, err = jupyter.StartRemote(server, "")
		} else {
			k, err = jupyter.StartKernel(argv, env, im, dir)
		}
		u.post(func() {
			nb.starting = false
			if err != nil {
				nb.kState = "停止"
				u.nbKernelErr(nb, nb.pending, err)
				for _, x := range nb.pending {
					x.state = cellIdle
				}
				nb.pending = nil
				detail := "カーネルを起動できません: " + label
				if isRemote {
					detail += "\nサーバー: " + serverBase(server)
				} else {
					detail += "\nコマンド: " + strings.Join(argv, " ")
				}
				u.appLog("Jupyter", detail+"\n"+err.Error())
				u.showLog()
				u.status("カーネルを起動できません（詳しくは「ログ」タブ）", msgBad)
				if mod := missingModule(err.Error()); mod != "" && !isRemote && len(argv) > 0 {
					u.offerModule(argv[0], mod)
				}
				return
			}
			nb.k = k
			nb.kState = "idle"
			k.OnState = func(busy bool) {
				u.post(func() {
					if nb.k == k {
						nb.kState = map[bool]string{true: "busy", false: "idle"}[busy]
					}
				})
			}
			k.OnDeath = func(err error) {
				u.post(func() {
					if nb.k != k {
						return
					}
					nb.k, nb.kState = nil, "停止"
					var running []*nbCell
					for _, x := range nb.cells {
						if x.state != cellIdle {
							running = append(running, x)
						}
					}
					u.nbKernelErr(nb, running, err)
					for _, x := range nb.cells {
						x.state = cellIdle
					}
					u.appLog("Jupyter", "カーネルが停止しました: "+nb.kLabel+"\n"+strings.TrimSpace(err.Error()))
					u.status("カーネルが停止しました: "+strings.TrimSpace(err.Error()), msgBad)
				})
			}
			p := nb.pending
			nb.pending = nil
			for _, x := range p {
				u.execCell(nb, x)
			}
		})
	}()
}

// runCell runs a code cell (a Markdown cell is just rendered).
func (u *UI) runCell(nb *notebook, c *nbCell) {
	if c.kind != "code" {
		c.editing = false
		return
	}
	if strings.TrimSpace(c.ed.Text()) == "" {
		return
	}
	c.state = cellQueued
	if nb.k == nil {
		nb.pending = append(nb.pending, c)
		if !nb.starting {
			if nb.choice == "" {
				nb.kMenu = true
				u.status("カーネルを選んでください", msgNormal)
				return
			}
			u.startNbKernel(nb, nil)
		}
		return
	}
	u.execCell(nb, c)
}

func (u *UI) execCell(nb *notebook, c *nbCell) {
	k := nb.k
	if k == nil {
		c.state = cellIdle
		return
	}
	c.state = cellQueued
	started := false
	began := time.Now()
	k.Execute(c.ed.Text(), func(m *jupyter.Msg) {
		u.post(func() {
			if !started {
				started = true
				c.outs, c.display = nil, nil
				nb.touch()
			}
			u.nbMessage(nb, c, m)
		})
	}, func() {
		u.post(func() {
			c.state = cellIdle
			u.w.Invalidate()
			u.notifyDone(fmt.Sprintf("Notebook のセル [%d]", c.count), time.Since(began))
			nb.vars.runs++
		})
	})
}

func (u *UI) nbMessage(nb *notebook, c *nbCell, m *jupyter.Msg) {
	ct := m.Content
	add := func(raw map[string]any) *jupyter.Output {
		if c.clearOn {
			c.outs, c.clearOn = nil, false
		}
		o := jupyter.DecodeOutput(raw)
		c.outs = append(c.outs, o)
		nb.touch()
		return o
	}
	switch m.MsgType() {
	case "status":
		if st, _ := ct["execution_state"].(string); st == "busy" && c.state == cellQueued {
			c.state = cellRunning
		}
	case "execute_input":
		c.state = cellRunning
		if n, ok := ct["execution_count"].(float64); ok {
			c.count = int(n)
			nb.touch()
		}
	case "stream":
		name, _ := ct["name"].(string)
		text, _ := ct["text"].(string)
		if c.clearOn {
			c.outs, c.clearOn = nil, false
		}
		if n := len(c.outs); n > 0 && c.outs[n-1].Raw["output_type"] == "stream" && c.outs[n-1].Raw["name"] == name {
			last := c.outs[n-1]
			merged := jupyter.CollapseCR(jupyter.SourceText(last.Raw["text"]) + text)
			last.Raw["text"] = merged
			c.outs[n-1] = jupyter.DecodeOutput(last.Raw)
			nb.touch()
			return
		}
		add(map[string]any{"output_type": "stream", "name": name, "text": jupyter.CollapseCR(text)})
	case "execute_result":
		add(map[string]any{"output_type": "execute_result", "execution_count": ct["execution_count"],
			"data": ct["data"], "metadata": orEmpty(ct["metadata"])})
	case "display_data":
		o := add(map[string]any{"output_type": "display_data", "data": ct["data"], "metadata": orEmpty(ct["metadata"])})
		if tr, ok := ct["transient"].(map[string]any); ok {
			if id, ok := tr["display_id"].(string); ok {
				if c.display == nil {
					c.display = map[string]*jupyter.Output{}
				}
				c.display[id] = o
			}
		}
	case "update_display_data":
		if tr, ok := ct["transient"].(map[string]any); ok {
			if id, ok := tr["display_id"].(string); ok {
				for _, x := range nb.cells {
					if o := x.display[id]; o != nil {
						o.Raw["data"] = ct["data"]
						*o = *jupyter.DecodeOutput(o.Raw)
						nb.touch()
					}
				}
			}
		}
	case "error":
		add(map[string]any{"output_type": "error", "ename": ct["ename"], "evalue": ct["evalue"], "traceback": ct["traceback"]})
	case "clear_output":
		if w, _ := ct["wait"].(bool); w {
			c.clearOn = true
		} else {
			c.outs = nil
			nb.touch()
		}
	case "execute_reply":
		if st, _ := ct["status"].(string); st == "error" || st == "aborted" {
			// the kernel drops what was queued after a failing cell
			if st == "aborted" {
				c.state = cellIdle
			}
		}
	}
}

func orEmpty(v any) any {
	if v == nil {
		return map[string]any{}
	}
	return v
}

func (u *UI) restartKernel(nb *notebook) {
	if nb.k != nil {
		nb.k.Shutdown()
		nb.k = nil
	}
	for _, c := range nb.cells {
		c.state = cellIdle
	}
	u.startNbKernel(nb, nil)
}

// ---------------------------------------------------------------- keys

// nbEditorKey handles the notebook's keys while a cell is being edited.
func (u *UI) nbEditorKey(gtx layout.Context, nb *notebook, e *editor.CodeEditor, k key.Event) bool {
	i := nb.indexOf(e)
	if i < 0 {
		return false
	}
	c := nb.cells[i]
	shift, ctrl, alt := k.Modifiers.Contain(key.ModShift), k.Modifiers.Contain(key.ModShortcut), k.Modifiers.Contain(key.ModAlt)
	switch k.Name {
	case key.NameReturn, key.NameEnter:
		switch {
		case shift: // run, then go to the next cell (adding one at the end)
			u.runCell(nb, c)
			if i == len(nb.cells)-1 {
				u.insertCell(nb, i+1, "code")
			}
			nb.active = i + 1
			nb.focusActive(gtx, true)
			return true
		case ctrl:
			u.runCell(nb, c)
			if c.kind != "code" {
				nb.focusActive(gtx, false)
			}
			return true
		case alt:
			u.runCell(nb, c)
			u.insertCell(nb, i+1, "code")
			nb.active = i + 1
			nb.focusActive(gtx, true)
			return true
		}
	case key.NameEscape:
		if e.Completing() {
			return false
		}
		if c.kind == "markdown" {
			c.editing = false
		}
		gtx.Execute(key.FocusCmd{Tag: &nb.keys})
		return true
	}
	return false
}

func (nb *notebook) indexOf(e *editor.CodeEditor) int {
	for i, c := range nb.cells {
		if c.ed == e {
			return i
		}
	}
	return -1
}

// focusActive puts the keyboard on the active cell's editor (edit) or on
// the notebook (command mode).
func (nb *notebook) focusActive(gtx layout.Context, edit bool) {
	if nb.active < 0 || nb.active >= len(nb.cells) {
		return
	}
	c := nb.cells[nb.active]
	nb.scrollTo = nb.active
	if edit {
		if c.kind == "markdown" {
			c.editing = true
		}
		c.ed.Focus()
		return
	}
	gtx.Execute(key.FocusCmd{Tag: &nb.keys})
}

func (u *UI) insertCell(nb *notebook, at int, kind string) {
	at = min(max(at, 0), len(nb.cells))
	c := u.newCell(nb, kind, "")
	nb.cells = append(nb.cells, nil)
	copy(nb.cells[at+1:], nb.cells[at:])
	nb.cells[at] = c
	nb.active = at
	nb.touch()
}

func (u *UI) deleteCell(nb *notebook, i int) {
	if i < 0 || i >= len(nb.cells) {
		return
	}
	nb.cells = append(nb.cells[:i], nb.cells[i+1:]...)
	if len(nb.cells) == 0 {
		nb.cells = append(nb.cells, u.newCell(nb, "code", ""))
	}
	nb.active = min(i, len(nb.cells)-1)
	nb.touch()
}

func (u *UI) moveCell(nb *notebook, i, d int) {
	j := i + d
	if i < 0 || j < 0 || i >= len(nb.cells) || j >= len(nb.cells) {
		return
	}
	nb.cells[i], nb.cells[j] = nb.cells[j], nb.cells[i]
	nb.active = j
	nb.touch()
}

func (u *UI) setCellKind(nb *notebook, i int, kind string) {
	c := nb.cells[i]
	if c.kind == kind {
		return
	}
	c.kind = kind
	text := c.ed.Text()
	c.ed = u.newCellEditor(nb, kind, text)
	c.outs, c.count = nil, 0
	c.editing = false
	nb.touch()
}

// nbCommandKeys: the command mode (no cell editor focused), as in Jupyter.
func (u *UI) nbCommandKeys(gtx layout.Context, nb *notebook) {
	tag := &nb.keys
	for {
		ev, ok := gtx.Event(
			key.Filter{Focus: tag, Name: key.NameReturn, Optional: key.ModShift | key.ModShortcut | key.ModAlt},
			key.Filter{Focus: tag, Name: key.NameEnter, Optional: key.ModShift | key.ModShortcut},
			key.Filter{Focus: tag, Name: key.NameUpArrow},
			key.Filter{Focus: tag, Name: key.NameDownArrow},
			key.Filter{Focus: tag, Name: "A"}, key.Filter{Focus: tag, Name: "B"},
			key.Filter{Focus: tag, Name: "D"}, key.Filter{Focus: tag, Name: "M"},
			key.Filter{Focus: tag, Name: "Y"}, key.Filter{Focus: tag, Name: "J"},
			key.Filter{Focus: tag, Name: "K"}, key.Filter{Focus: tag, Name: "I"},
			key.Filter{Focus: tag, Name: "0"},
		)
		if !ok {
			break
		}
		k, ok := ev.(key.Event)
		if !ok || k.State != key.Press {
			continue
		}
		i := nb.active
		dd := false
		switch k.Name {
		case key.NameReturn, key.NameEnter:
			switch {
			case k.Modifiers.Contain(key.ModShift):
				u.runCell(nb, nb.cells[i])
				if i == len(nb.cells)-1 {
					u.insertCell(nb, i+1, "code")
					nb.active = i + 1
					nb.focusActive(gtx, true)
				} else {
					nb.active = i + 1
					nb.scrollTo = nb.active
				}
			case k.Modifiers.Contain(key.ModShortcut):
				u.runCell(nb, nb.cells[i])
			default:
				nb.focusActive(gtx, true)
			}
		case key.NameUpArrow, "K":
			nb.active = max(i-1, 0)
			nb.scrollTo = nb.active
		case key.NameDownArrow, "J":
			nb.active = min(i+1, len(nb.cells)-1)
			nb.scrollTo = nb.active
		case "A":
			u.insertCell(nb, i, "code")
		case "B":
			u.insertCell(nb, i+1, "code")
		case "D":
			if nb.lastD {
				u.deleteCell(nb, i)
			} else {
				dd = true
			}
		case "M":
			u.setCellKind(nb, i, "markdown")
		case "Y":
			u.setCellKind(nb, i, "code")
		case "I":
			if nb.lastD2 && nb.k != nil {
				nb.k.Interrupt()
			} else {
				nb.lastD2 = true
				continue
			}
		case "0":
			if nb.last0 {
				u.restartKernel(nb)
			} else {
				nb.last0 = true
				continue
			}
		}
		nb.lastD = dd
		nb.lastD2, nb.last0 = false, false
	}
}

// newNotebook asks where to save a new notebook and opens it.
func (u *UI) newNotebook() {
	go func() {
		wc, err := u.expl.CreateFile("Untitled.ipynb")
		if err != nil {
			return
		}
		_, err = wc.Write(jupyter.NewNotebookJSON())
		wc.Close()
		name := ""
		if f, ok := wc.(interface{ Name() string }); ok {
			name = f.Name()
		}
		u.post(func() {
			if err != nil || name == "" {
				if err != nil {
					u.status(err.Error(), msgBad)
				}
				return
			}
			u.refreshDirOf(name)
			u.openPath(name)
		})
	}()
}

// nbKernelErr puts why the kernel could not start or stopped into the first
// of cells (else the active cell) as an error output, where all of it can be
// read and copied; the status bar has room for only a part.
func (u *UI) nbKernelErr(nb *notebook, cells []*nbCell, err error) {
	var c *nbCell
	if len(cells) > 0 {
		c = cells[0]
	} else if nb.active >= 0 && nb.active < len(nb.cells) {
		c = nb.cells[nb.active]
	}
	if c == nil {
		return
	}
	msg := "[Radgin] カーネルのエラー:\n" + strings.TrimSpace(err.Error()) + "\n"
	if strings.Contains(err.Error(), "No module named") && strings.Contains(err.Error(), "ipykernel") {
		msg += "\nこの Python には ipykernel が入っていません。ターミナルで次を実行してください:\n  python -m pip install ipykernel\n"
	}
	c.outs = append(c.outs, jupyter.DecodeOutput(map[string]any{"output_type": "stream", "name": "stderr", "text": msg}))
	nb.touch()
}

// remoteChoice is a kernel on a Jupyter server.
func remoteChoice(server string) kernelChoice {
	label := server
	if u, err := url.Parse(server); err == nil && u.Host != "" {
		label = u.Host
	}
	return kernelChoice{key: "remote:" + server, label: "リモート: " + label, detail: "Jupyter サーバー（既定のカーネル）", lang: "python"}
}

// rememberRemote keeps the server at the top of the list (five at most).
func (u *UI) rememberRemote(s string) {
	out := []string{s}
	for _, x := range u.S.Remotes {
		if x != s && len(out) < 5 {
			out = append(out, x)
		}
	}
	u.S.Remotes = out
	u.stateDirty = true
}
