//go:build !windows

package probe

import (
	"errors"
	"syscall"
)

// killProcessGroup sends SIGKILL to the process group led by pid. A group
// that no longer exists is not an error: Linux reports ESRCH, while macOS
// reports EPERM once the leader has been reaped and the group is empty.
func killProcessGroup(pid int) error {
	err := syscall.Kill(-pid, syscall.SIGKILL)
	if err == nil || errors.Is(err, syscall.ESRCH) || errors.Is(err, syscall.EPERM) {
		return nil
	}
	return err
}

// killLeftovers kills whatever remains of the target's process group after
// Wait has returned (background children of the target). The group id stays
// reserved while any member is alive, so this cannot hit an unrelated process.
func killLeftovers(pid int) error { return killProcessGroup(pid) }
