//go:build unix

package procs

import (
	"errors"
	"syscall"
)

// end sends the process with pid SIGTERM, or SIGKILL with force, and reports whether one
// has it. A pid ValidPID refuses is never signaled.
func end(pid int, force bool) (bool, error) {
	if !ValidPID(pid) {
		return false, syscall.EINVAL
	}

	sig := syscall.SIGTERM
	if force {
		sig = syscall.SIGKILL
	}

	err := syscall.Kill(pid, sig)
	if errors.Is(err, syscall.ESRCH) {
		return false, nil
	}

	return err == nil, err
}
