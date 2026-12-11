package jupyter

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestActivationEnv(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("paths below are Windows'")
	}
	root := t.TempDir()
	venv := filepath.Join(root, ".venv")
	py := filepath.Join(venv, "Scripts", "python.exe")
	os.MkdirAll(filepath.Dir(py), 0o755)
	os.WriteFile(py, []byte("x"), 0o644)
	os.WriteFile(filepath.Join(venv, "pyvenv.cfg"), []byte("home = x\n"), 0o644)
	e := ActivationEnv(py)
	if e["VIRTUAL_ENV"] != venv || !strings.HasPrefix(e["PATH"], filepath.Join(venv, "Scripts")+";") {
		t.Fatalf("venv: %v", e)
	}
	conda := filepath.Join(root, "envs", "ml")
	cpy := filepath.Join(conda, "python.exe")
	os.MkdirAll(filepath.Join(conda, "conda-meta"), 0o755)
	os.WriteFile(cpy, []byte("x"), 0o644)
	e = ActivationEnv(cpy)
	if e["CONDA_PREFIX"] != conda || !strings.Contains(e["PATH"], filepath.Join(conda, "Scripts")) {
		t.Fatalf("conda: %v", e)
	}
	plain := filepath.Join(root, "py", "python.exe")
	os.MkdirAll(filepath.Dir(plain), 0o755)
	os.WriteFile(plain, []byte("x"), 0o644)
	if e := ActivationEnv(plain); e != nil {
		t.Fatalf("plain: %v", e)
	}
	if ActivationEnv("python") != nil {
		t.Fatal("a bare name")
	}
}
