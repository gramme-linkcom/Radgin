//go:build !windows

package term

import (
	"errors"
	"radgin/i18n"
)

// PTY is not available on this OS yet.
type PTY struct{}

var errNoPTY = errors.New(i18n.T("このOSではターミナルは未対応です"))

func StartPTY(cmdline, dir string, env []string, cols, rows int) (*PTY, error) { return nil, errNoPTY }
func (p *PTY) Read(b []byte) (int, error)                                      { return 0, errNoPTY }
func (p *PTY) Write(b []byte) (int, error)                                     { return 0, errNoPTY }
func (p *PTY) Resize(cols, rows int)                                           {}
func (p *PTY) Wait() int                                                       { return 0 }
func (p *PTY) Close()                                                          {}
func DefaultShells() []string                                                  { return []string{"sh"} }
