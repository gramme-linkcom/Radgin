package jupyter

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"radgin/i18n"
	"runtime"
	"sort"
	"strings"
	"sync"

	"radgin/core"
)

// ---------------------------------------------------------------- Python environments and Jupyter kernels

type PyEnv struct {
	Path         string // python.exe
	Version      string // "3.12.4"
	Where        string // ".venv", "uv", "PATH"...
	Prefix       string // sys.prefix
	HasIPyKernel bool   // ipykernel is installed
	HasDebugpy   bool
}

func (e PyEnv) Label() string {
	s := "Python"
	if e.Version != "" {
		s += " " + e.Version
	}
	if e.Where != "" {
		s += " (" + e.Where + ")"
	}
	return s
}

// KernelSpec is an installed Jupyter kernel (kernel.json).
type KernelSpec struct {
	Name    string // the folder name
	Display string
	Lang    string
	Argv    []string
	Env     map[string]string
	Dir     string
	IntMode string // interrupt_mode
}

var pyCache struct {
	sync.Mutex
	root     string
	envs     []PyEnv
	specs    []KernelSpec
	scanning bool
	done     bool
	manual   []string // interpreters set by hand (SetManual)
}

func exeName(n string) string {
	if runtime.GOOS == "windows" {
		return n + ".exe"
	}
	return n
}

func venvPython(dir string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(dir, "Scripts", "python.exe")
	}
	return filepath.Join(dir, "bin", "python")
}

// probePython asks an interpreter about itself.
func probePython(path string) (PyEnv, bool) {
	c := exec.Command(path, "-c", `import sys,importlib.util as u
print(".".join(map(str,sys.version_info[:3])))
print(sys.prefix)
print(int(u.find_spec("ipykernel") is not None), int(u.find_spec("debugpy") is not None))`)
	core.HideWindow(c)
	out, err := c.Output()
	if err != nil {
		return PyEnv{}, false
	}
	ls := strings.Split(strings.ReplaceAll(strings.TrimSpace(string(out)), "\r", ""), "\n")
	if len(ls) < 3 {
		return PyEnv{}, false
	}
	f := strings.Fields(ls[2])
	e := PyEnv{Path: path, Version: ls[0], Prefix: ls[1]}
	e.HasIPyKernel = len(f) > 0 && f[0] == "1"
	e.HasDebugpy = len(f) > 1 && f[1] == "1"
	return e, true
}

// scanPythons looks for interpreters: the folder's virtual environments,
// the py launcher's list, conda and PATH.
func scanPythons(root string, manual []string) []PyEnv {
	type cand struct{ path, where string }
	var cands []cand
	for _, p := range manual {
		cands = append(cands, cand{p, i18n.T("手動")})
	}
	if root != "" {
		for _, d := range []string{".venv", "venv", "env", ".env"} {
			if p := venvPython(filepath.Join(root, d)); isFile(p) {
				cands = append(cands, cand{p, d})
			}
		}
	}
	if runtime.GOOS == "windows" {
		c := exec.Command("py", "-0p")
		core.HideWindow(c)
		if out, err := c.Output(); err == nil {
			for _, l := range strings.Split(string(out), "\n") {
				l = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "*"))
				if i := strings.Index(strings.ToLower(l), `:\`); i > 0 {
					p := strings.TrimSpace(l[i-1:])
					where := "py"
					if strings.Contains(strings.ToLower(p), `\uv\`) {
						where = "uv"
					}
					cands = append(cands, cand{p, where})
				}
			}
		}
	}
	home, _ := os.UserHomeDir()
	for _, base := range []string{"anaconda3", "miniconda3", "miniforge3", "mambaforge"} {
		d := filepath.Join(home, base)
		p := filepath.Join(d, exeName("python"))
		if runtime.GOOS != "windows" {
			p = filepath.Join(d, "bin", "python")
		}
		if isFile(p) {
			cands = append(cands, cand{p, "conda base"})
		}
		if ents, err := os.ReadDir(filepath.Join(d, "envs")); err == nil {
			for _, en := range ents {
				p := filepath.Join(d, "envs", en.Name(), exeName("python"))
				if runtime.GOOS != "windows" {
					p = filepath.Join(d, "envs", en.Name(), "bin", "python")
				}
				if isFile(p) {
					cands = append(cands, cand{p, "conda: " + en.Name()})
				}
			}
		}
	}
	for _, n := range []string{"python", "python3"} {
		if p, err := exec.LookPath(n); err == nil && !strings.Contains(strings.ToLower(p), "windowsapps") {
			cands = append(cands, cand{p, "PATH"})
		}
	}
	var out []PyEnv
	seen := map[string]bool{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i, c := range cands {
		k := strings.ToLower(filepath.Clean(c.path))
		if seen[k] {
			continue
		}
		seen[k] = true
		wg.Add(1)
		go func(i int, c cand) {
			defer wg.Done()
			if e, ok := probePython(c.path); ok {
				e.Where = c.where
				mu.Lock()
				out = append(out, e)
				mu.Unlock()
			}
		}(i, c)
	}
	wg.Wait()
	order := map[string]int{}
	for i, c := range cands {
		if _, ok := order[strings.ToLower(c.path)]; !ok {
			order[strings.ToLower(c.path)] = i
		}
	}
	sort.SliceStable(out, func(a, b int) bool {
		return order[strings.ToLower(out[a].Path)] < order[strings.ToLower(out[b].Path)]
	})
	return out
}

// scanKernelSpecs reads the installed Jupyter kernels.
func scanKernelSpecs(envs []PyEnv) []KernelSpec {
	var dirs []string
	if a := os.Getenv("APPDATA"); a != "" {
		dirs = append(dirs, filepath.Join(a, "jupyter", "kernels"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".local", "share", "jupyter", "kernels"),
			filepath.Join(home, "Library", "Jupyter", "kernels"))
	}
	if p := os.Getenv("PROGRAMDATA"); p != "" {
		dirs = append(dirs, filepath.Join(p, "jupyter", "kernels"))
	}
	if p := os.Getenv("JUPYTER_PATH"); p != "" {
		for _, d := range filepath.SplitList(p) {
			dirs = append(dirs, filepath.Join(d, "kernels"))
		}
	}
	for _, e := range envs {
		dirs = append(dirs, filepath.Join(e.Prefix, "share", "jupyter", "kernels"))
	}
	var out []KernelSpec
	seen := map[string]bool{}
	for _, d := range dirs {
		ents, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, en := range ents {
			kd := filepath.Join(d, en.Name())
			b, err := os.ReadFile(filepath.Join(kd, "kernel.json"))
			if err != nil {
				continue
			}
			var j struct {
				Argv          []string          `json:"argv"`
				DisplayName   string            `json:"display_name"`
				Language      string            `json:"language"`
				Env           map[string]string `json:"env"`
				InterruptMode string            `json:"interrupt_mode"`
			}
			if json.Unmarshal(b, &j) != nil || len(j.Argv) == 0 {
				continue
			}
			key := strings.ToLower(strings.Join(j.Argv, "\x00"))
			if seen[key] {
				continue
			}
			seen[key] = true
			for i, a := range j.Argv {
				j.Argv[i] = strings.ReplaceAll(a, "{resource_dir}", kd)
			}
			out = append(out, KernelSpec{Name: en.Name(), Display: j.DisplayName, Lang: j.Language, Argv: j.Argv,
				Env: j.Env, Dir: kd, IntMode: j.InterruptMode})
		}
	}
	return out
}

// Scan returns what is known now and starts a scan when the
// folder changed or force is set; done tells whether the scan finished.
func Scan(root string, force bool, then func()) ([]PyEnv, []KernelSpec, bool) {
	pyCache.Lock()
	defer pyCache.Unlock()
	if (force || pyCache.root != root || !pyCache.done) && !pyCache.scanning {
		pyCache.scanning = true
		pyCache.root = root
		manual := pyCache.manual
		go func() {
			envs := scanPythons(root, manual)
			specs := scanKernelSpecs(envs)
			pyCache.Lock()
			pyCache.envs, pyCache.specs, pyCache.scanning, pyCache.done = envs, specs, false, true
			pyCache.Unlock()
			if then != nil {
				then()
			}
		}()
	}
	return pyCache.envs, pyCache.specs, pyCache.done && !pyCache.scanning
}

// FindPythons gives the environments found so far (never waits).
func FindPythons(root string) []PyEnv {
	envs, _, _ := Scan(root, false, nil)
	return envs
}

// isFile reports whether path is a non-empty regular file.
func isFile(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir() && fi.Size() > 0
}

// SetManual sets the interpreters chosen by hand; they are listed first
// from the next scan on.
func SetManual(paths []string) {
	pyCache.Lock()
	pyCache.manual = append([]string(nil), paths...)
	pyCache.Unlock()
}

// Probe checks that path is a Python interpreter, with the reason when it
// is not (for the log).
func Probe(path string) (PyEnv, error) {
	if !isFile(path) {
		return PyEnv{}, i18n.Errorf("ファイルがありません: %s", path)
	}
	if e, ok := probePython(path); ok {
		e.Where = i18n.T("手動")
		return e, nil
	}
	c := exec.Command(path, "--version")
	core.HideWindow(c)
	out, err := c.CombinedOutput()
	msg := strings.TrimSpace(string(out))
	if err != nil {
		msg = strings.TrimSpace(msg + " " + err.Error())
	}
	return PyEnv{}, i18n.Errorf("Python として起動できません: %s\n%s", path, msg)
}
