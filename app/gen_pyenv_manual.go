package main

import (
	"regexp"
	"strings"

	"radgin/jupyter"
)

// ---------------------------------------------------------------- Python environments set by hand
//
// The kernel menu's "Python のパスを指定…" adds a python.exe that the scan
// does not find (a venv somewhere else, a portable Python...). The paths
// are kept in state.json and listed first, marked 手動.

const maxPyPaths = 10

func pyChoice(e jupyter.PyEnv) kernelChoice {
	return kernelChoice{key: "py:" + e.Path, label: e.Label(), detail: e.Path,
		argv: []string{e.Path, "-m", "ipykernel_launcher", "-f", "{connection_file}"}, lang: "python", py: &e}
}

// pickPythonPath asks for a python.exe, checks it, keeps it and hands it on.
func (u *UI) pickPythonPath(then func(jupyter.PyEnv)) {
	hwnd := u.hwnd
	go func() {
		p, err := pickFile(hwnd, "Python のインタープリター（python.exe）を選ぶ", "Python (python*.exe)", "python*.exe;*.exe")
		if err == errCancelled {
			return
		}
		if err != nil { // no dialog on this OS: type the path
			u.post(func() {
				u.askText("Python のインタープリターのパス", "", func(s string) {
					u.usePythonPath(strings.Trim(strings.TrimSpace(s), `"`), then)
				})
			})
			return
		}
		u.usePythonPath(p, then)
	}()
}

// usePythonPath probes p (off the UI thread) and keeps it when it works.
func (u *UI) usePythonPath(p string, then func(jupyter.PyEnv)) {
	if p == "" {
		return
	}
	go func() {
		e, err := jupyter.Probe(p)
		u.post(func() {
			if err != nil {
				u.appLog("Python", err.Error())
				u.status("Python として使えません（詳しくは「ログ」タブ）", msgBad)
				u.showLog()
				return
			}
			u.addPyPath(e.Path)
			msg := "環境を追加しました: " + e.Label() + "  " + e.Path
			if !e.HasIPyKernel {
				msg += "（ipykernel はまだ入っていません）"
			}
			u.appLog("Python", msg)
			then(e)
		})
	}()
}

func (u *UI) addPyPath(p string) {
	list := []string{p}
	for _, x := range u.S.PyPaths {
		if !strings.EqualFold(x, p) && len(list) < maxPyPaths {
			list = append(list, x)
		}
	}
	u.S.PyPaths = list
	u.stateDirty = true
	u.syncPyPaths(true)
}

// clearPyPaths forgets every path set by hand (palette).
func (u *UI) clearPyPaths() {
	if len(u.S.PyPaths) == 0 {
		u.status("手動で追加した Python はありません", msgNormal)
		return
	}
	u.S.PyPaths = nil
	u.stateDirty = true
	u.syncPyPaths(true)
	u.status("手動で追加した Python の環境を消しました", msgNormal)
}

// syncPyPaths tells the scanner about the paths; rescan looks again now.
func (u *UI) syncPyPaths(rescan bool) {
	jupyter.SetManual(u.S.PyPaths)
	if rescan {
		w := u.w
		jupyter.Scan(u.gen.root, true, func() {
			if w != nil {
				w.Invalidate()
			}
		})
	}
}

// serverBase is a Jupyter server URL without its token (for the log).
func serverBase(s string) string {
	if base, _, err := jupyter.ParseServer(s); err == nil {
		return base
	}
	return "(URL)"
}

var reNoModule = regexp.MustCompile(`No module named '([A-Za-z0-9_.]+)'`)

// missingModule is the package a Python error says is missing ("psutil"
// for "No module named 'psutil'", "a" for "a.b"), or "".
func missingModule(s string) string {
	m := reNoModule.FindAllStringSubmatch(s, -1)
	if len(m) == 0 {
		return ""
	}
	mod, _, _ := strings.Cut(m[len(m)-1][1], ".")
	return pipName(mod)
}

// pipName is the package that provides import name mod, where they differ.
func pipName(mod string) string {
	switch mod {
	case "zmq":
		return "pyzmq"
	case "yaml":
		return "pyyaml"
	case "PIL":
		return "pillow"
	case "sklearn":
		return "scikit-learn"
	case "cv2":
		return "opencv-python"
	case "dateutil":
		return "python-dateutil"
	}
	return mod
}

// offerModule offers to install a package the kernel could not import,
// in the terminal (where pip's output shows).
func (u *UI) offerModule(py, pkg string) {
	u.askConfirm("カーネルの起動に必要な "+pkg+" が入っていません。ターミナルでインストールしますか？（pip install "+pkg+"）", func() {
		u.runInTerminal(u.runCommandPip(py, pkg))
		u.status("インストールが終わったら、もう一度セルを実行してください", msgNormal)
	})
}
