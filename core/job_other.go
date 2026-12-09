//go:build !windows

package core

import "os"

type jobHandle struct{}

func killWithUs(*os.Process) jobHandle { return jobHandle{} }
func (jobHandle) close()               {}
