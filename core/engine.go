// Package core is the UI-independent part: compiling, judging, AtCoder samples,
// precompiled headers and the gdb/MI debugger.
package core

import "sync"

type Engine struct {
	mu       sync.RWMutex
	settings Settings

	buildMu sync.Mutex

	dbgMu sync.Mutex
	dbg   *gdbSession

	// Emit receives asynchronous events ("debug:stopped", "debug:exited",
	// "debug:running", "debug:log", "pch:status"). It is called from background goroutines.
	Emit func(name string, data interface{})

	// PythonHint, if set, gives the Python the user chose; the Python
	// syntax check uses it before looking on PATH.
	PythonHint func() string
}

func New() *Engine {
	return &Engine{settings: loadSettings()}
}

func (a *Engine) cfg() Settings {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.settings
}

func (a *Engine) emit(name string, data ...interface{}) {
	if a.Emit == nil {
		return
	}
	var d interface{}
	if len(data) > 0 {
		d = data[0]
	}
	a.Emit(name, d)
}

// Close stops any running debug session.
func (a *Engine) Close() { a.DebugStop() }
