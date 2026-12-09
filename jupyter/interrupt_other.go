//go:build !windows

package jupyter

import (
	"os"
	"os/exec"
)

func setupInterrupt(c *exec.Cmd) func() {
	return func() {
		if c.Process != nil {
			c.Process.Signal(os.Interrupt)
		}
	}
}
