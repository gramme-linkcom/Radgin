package jupyter

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ---------------------------------------------------------------- activating an environment for its kernel
//
// VS Code starts a kernel as if its environment were activated: a venv's
// Scripts (bin) folder first on PATH and VIRTUAL_ENV set, or conda's
// folders and CONDA_PREFIX. Commands run from a notebook (!uv pip install,
// !python, !pip) then use that environment, not whatever comes first on
// PATH. ActivationEnv gives the same variables for an interpreter.

// ActivationEnv is the environment that activating python's venv or conda
// environment would set; nil for an interpreter outside one.
func ActivationEnv(python string) map[string]string {
	if !filepath.IsAbs(python) {
		return nil
	}
	bin := filepath.Dir(python)
	sep := string(os.PathListSeparator)
	path := os.Getenv("PATH")
	// a venv: <prefix>/Scripts/python.exe (bin/python elsewhere) and <prefix>/pyvenv.cfg
	if prefix := filepath.Dir(bin); isFile(filepath.Join(prefix, "pyvenv.cfg")) {
		return map[string]string{
			"VIRTUAL_ENV": prefix,
			"PATH":        bin + sep + path,
		}
	}
	// conda: <prefix>/python.exe (bin/python elsewhere) and <prefix>/conda-meta
	prefix := bin
	if runtime.GOOS != "windows" {
		prefix = filepath.Dir(bin)
	}
	if fi, err := os.Stat(filepath.Join(prefix, "conda-meta")); err == nil && fi.IsDir() {
		dirs := []string{prefix}
		if runtime.GOOS == "windows" {
			dirs = append(dirs, filepath.Join(prefix, "Library", "mingw-w64", "bin"),
				filepath.Join(prefix, "Library", "usr", "bin"), filepath.Join(prefix, "Library", "bin"),
				filepath.Join(prefix, "Scripts"))
		} else {
			dirs = []string{bin}
		}
		return map[string]string{
			"CONDA_PREFIX":      prefix,
			"CONDA_DEFAULT_ENV": filepath.Base(prefix),
			"PATH":              strings.Join(dirs, sep) + sep + path,
		}
	}
	return nil
}
