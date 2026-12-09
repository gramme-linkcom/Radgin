package core

import (
	"os"
	"testing"

	"radgin/core/lsptest"
)

// Tests must not touch the user's real settings (or migrate them), so point
// the config directory at a temporary folder.
func TestMain(m *testing.M) {
	if mode := os.Getenv("RADGIN_LINT_HELPER"); mode != "" {
		lintHelper(mode) // the test binary plays an external checker (lint_test.go)
		return
	}
	if os.Getenv("RADGIN_LSP_HELPER") != "" {
		lsptest.Serve(os.Stdin, os.Stdout) // or a language server (lsp_test.go)
		return
	}
	dir, err := os.MkdirTemp("", "radgin-test")
	if err != nil {
		panic(err)
	}
	os.Setenv("APPDATA", dir)
	os.Setenv("XDG_CONFIG_HOME", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
