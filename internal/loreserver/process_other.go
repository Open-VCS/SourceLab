//go:build !unix

package loreserver

import (
	"os"
	"os/exec"
)

func configureProcess(_ *exec.Cmd) {}

func terminateProcess(process *os.Process, force bool) error {
	if process == nil {
		return nil
	}
	if force {
		return process.Kill()
	}
	return process.Signal(os.Interrupt)
}
