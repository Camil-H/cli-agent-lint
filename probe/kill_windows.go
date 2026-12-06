//go:build windows

package probe

import (
	"errors"
	"os"
)

// killProcessGroup kills the process. Windows has no process groups in the
// POSIX sense; WaitDelay in Run covers children that hold the pipes open.
// A process that has already exited is not an error.
func killProcessGroup(pid int) error {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return nil // process is gone
	}
	if err := proc.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	return nil
}

// killLeftovers is a no-op on Windows: after Wait the PID may already have
// been reused, and there is no process group to target.
func killLeftovers(int) error { return nil }
