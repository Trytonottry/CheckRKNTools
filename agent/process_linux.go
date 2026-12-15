//go:build linux

package main

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// configureCommandCancellation gives the scanner its own process group.
// CommandContext's default cancellation only kills the direct child; killing
// the group also prevents helper processes from surviving an interrupted job.
func configureCommandCancellation(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
	command.Cancel = func() error {
		if command.Process == nil || command.ProcessState != nil {
			return os.ErrProcessDone
		}
		err := syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}
