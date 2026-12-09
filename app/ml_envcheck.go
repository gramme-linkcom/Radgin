package main

import (
	"os"
	"path/filepath"

	"radgin/core"
)

// ---------------------------------------------------------------- ML: check the Python environment (versions, CUDA, GPU)

const envCheckPy = `import importlib, platform, shutil, subprocess, sys
print("== Radgin 環境チェック ==")
print("Python      ", sys.version.split()[0], "(" + sys.executable + ")")
print("OS          ", platform.platform())
for name in ["numpy", "pandas", "scipy", "sklearn", "matplotlib", "torch", "torchvision", "tensorflow", "jax", "transformers", "datasets", "accelerate", "lightning", "onnx", "onnxruntime", "safetensors", "ipykernel"]:
    try:
        m = importlib.import_module(name)
        print(f"{name:<12}", getattr(m, "__version__", "?"))
    except Exception:
        print(f"{name:<12}", "-")
try:
    import torch
    print("CUDA (torch)", torch.cuda.is_available(), "| CUDA", torch.version.cuda, "| cuDNN", torch.backends.cudnn.version())
    for i in range(torch.cuda.device_count()):
        p = torch.cuda.get_device_properties(i)
        print(f"  GPU {i}: {p.name}  {p.total_memory / 2**30:.1f} GiB  compute {p.major}.{p.minor}")
    if hasattr(torch.backends, "mps") and torch.backends.mps.is_available():
        print("MPS (Apple) available")
except Exception:
    pass
if shutil.which("nvidia-smi"):
    r = subprocess.run(["nvidia-smi", "--query-gpu=name,driver_version,memory.total", "--format=csv,noheader"], capture_output=True, text=True)
    print("nvidia-smi  ", r.stdout.strip() or r.stderr.strip())
else:
    print("nvidia-smi   見つかりません（NVIDIA の GPU / ドライバーがない）")
`

// envCheck runs the check in the terminal, with the Python that runs
// there (the virtual environment, if one is active).
func (u *UI) envCheck() {
	p := filepath.Join(core.ConfigDir(), "envcheck.py")
	if err := os.WriteFile(p, []byte(envCheckPy), 0o644); err != nil {
		u.status(err.Error(), msgBad)
		return
	}
	s := u.curTerm()
	shell := ""
	if s != nil {
		shell = s.shell
	}
	u.runInTerminal("python " + shellQuote(shell, p))
}
