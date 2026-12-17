package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"radgin/jupyter"
)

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
	if u.rgx != nil && u.rgx.host != nil { // kernels from extensions (Colab, …)
		for _, k := range u.rgx.host.Kernels() {
			out = append(out, kernelChoice{key: "ext:" + k.Ext + ":" + k.ID, label: k.Label, detail: k.Detail + "（" + u.rgxName(k.Ext) + "）", lang: "python"})
		}
	}
	out = append(out, kernelChoice{key: "remote-new", label: tr("リモートの Jupyter サーバーに接続…"), detail: tr("http://ホスト:8888/?token=… の URL で"), lang: "python"})
	out = append(out, kernelChoice{key: "py-manual", label: tr("Python のパスを指定…"), detail: tr("python.exe を選んで環境に加えます"), lang: "python"})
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
		u.askText(tr("Jupyter サーバーの URL（例: http://192.168.0.10:8888/lab?token=…）"), "", func(s string) {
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
		u.askConfirm(trf("%s には ipykernel がありません。ターミナルでインストールしますか？（pip install ipykernel）", c.label), func() {
			cmd := u.runCommandPip(py, "ipykernel")
			u.runInTerminal(cmd)
			jupyter.Scan(u.gen.root, true, func() { u.w.Invalidate() })
			u.status(tr("インストールが終わったら、もう一度カーネルを選んでください"), msgNormal)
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
			u.status(tr("カーネルを選んでください"), msgNormal)
			return
		}
	}
	nb.starting, nb.kState = true, "起動中"
	argv, env, im, dir := c.argv, c.env, c.intMode, filepath.Dir(nb.path)
	label := c.label
	server, isRemote := strings.CutPrefix(c.key, "remote:")
	start := func() (*jupyter.Kernel, error) {
		if isRemote {
			return jupyter.StartRemote(server, "")
		}
		return jupyter.StartKernel(argv, env, im, dir)
	}
	if ext, ok := strings.CutPrefix(c.key, "ext:"); ok { // an extension finds the server first
		isRemote = true
		extID, id, _ := strings.Cut(ext, ":")
		if u.rgx == nil || u.rgx.host == nil {
			nb.starting = false
			u.status(tr("このカーネルには Radgix（拡張機能）が要ります"), msgBad)
			return
		}
		u.rgx.host.ConnectKernel(extID, id, func(url string, hdr map[string]string, err error) {
			server = url
			if err != nil {
				u.launchNbKernel(nb, label, argv, isRemote, server, func() (*jupyter.Kernel, error) { return nil, err })
				return
			}
			u.launchNbKernel(nb, label, argv, isRemote, server, func() (*jupyter.Kernel, error) {
				return jupyter.StartRemoteWith(url, "", hdr, "")
			})
		})
		return
	}
	u.launchNbKernel(nb, label, argv, isRemote, server, start)
}

// launchNbKernel starts the kernel (start runs in a goroutine) and, when it is
// up, runs the cells that were waiting for it.
func (u *UI) launchNbKernel(nb *notebook, label string, argv []string, isRemote bool, server string, start func() (*jupyter.Kernel, error)) {
	go func() {
		k, err := start()
		u.post(func() {
			nb.starting = false
			if err != nil {
				nb.kState = "停止"
				u.nbKernelErr(nb, nb.pending, err)
				for _, x := range nb.pending {
					x.state = cellIdle
				}
				nb.pending = nil
				detail := tr("カーネルを起動できません: ") + label
				if isRemote {
					detail += tr("\nサーバー: ") + serverBase(server)
				} else {
					detail += tr("\nコマンド: ") + strings.Join(argv, " ")
				}
				u.appLog("Jupyter", detail+"\n"+err.Error())
				u.showLog()
				u.status(tr("カーネルを起動できません（詳しくは「ログ」タブ）"), msgBad)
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
					u.appLog("Jupyter", tr("カーネルが停止しました: ")+nb.kLabel+"\n"+strings.TrimSpace(err.Error()))
					u.status(tr("カーネルが停止しました: ")+strings.TrimSpace(err.Error()), msgBad)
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
				u.status(tr("カーネルを選んでください"), msgNormal)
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
			u.notifyDone(fmt.Sprintf(tr("Notebook のセル [%d]"), c.count), time.Since(began))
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
