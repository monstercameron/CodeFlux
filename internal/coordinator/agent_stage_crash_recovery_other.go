//go:build !windows

package coordinator

import (
	"os/exec"
	"syscall"
)

// crashRecoveryConfinement is a no-op on non-Windows platforms. Not
// verified against a Unix confinement mechanism (cgroups, PR_SET_PDEATHSIG)
// on this Windows development machine, so none is claimed here -- the same
// stance internal/executor/process_unix.go takes for its own confinement
// stub.
type crashRecoveryConfinement struct{}

func beginCrashRecoveryConfinement(*exec.Cmd) (*crashRecoveryConfinement, error) {
	return &crashRecoveryConfinement{}, nil
}

func (confinement *crashRecoveryConfinement) release() error {
	return nil
}

// crashRecoveryProcessRunning reports whether pid is still running, by
// sending it the null signal (POSIX kill(pid, 0) semantics): an error means
// the process is gone or unreachable, which this reports as not running.
func crashRecoveryProcessRunning(pid int) (bool, error) {
	if err := syscall.Kill(pid, syscall.Signal(0)); err != nil {
		return false, nil
	}
	return true, nil
}
