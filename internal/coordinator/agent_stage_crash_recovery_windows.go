//go:build windows

package coordinator

import (
	"fmt"
	"os/exec"
	"unsafe"

	"golang.org/x/sys/windows"
)

// crashRecoveryConfinement is the crash-recovery stage's own Windows Job
// Object confinement for the produced program it launches and kills.
//
// This mirrors, in a file the crash-recovery stage owns rather than
// editing, the same JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE mechanism
// internal/executor/process_windows.go's beginProcessConfinement uses for a
// mediated command (PIPE-132a, PIPE-133). It is a deliberate, narrow
// duplication rather than a shared call: that function is unexported in
// package executor and scoped to ExecuteAuthorizedTool's authorization
// boundary, which this stage's launch of an arbitrary produced binary does
// not go through and should not be made to. What PIPE-036 needs is the
// same guarantee that stage's own comment states -- every process ever
// assigned to the job, at any depth, terminates the instant the job handle
// closes -- applied to the produced program this stage kills, so a killed
// parent that had already spawned a child before the kill lands leaves
// nothing running behind it.
type crashRecoveryConfinement struct {
	job    windows.Handle
	closed bool
}

// beginCrashRecoveryConfinement creates the job and assigns the given
// already-started command's process to it. Must be called after
// command.Start() succeeds.
func beginCrashRecoveryConfinement(command *exec.Cmd) (*crashRecoveryConfinement, error) {
	if command.Process == nil {
		return nil, fmt.Errorf("confine crash-recovery process: command has not started")
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, fmt.Errorf("create crash-recovery job object: %w", err)
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(job)
		return nil, fmt.Errorf("configure crash-recovery job object: %w", err)
	}
	var assignErr error
	handleErr := command.Process.WithHandle(func(handle uintptr) {
		assignErr = windows.AssignProcessToJobObject(job, windows.Handle(handle))
	})
	if handleErr != nil {
		_ = windows.CloseHandle(job)
		return nil, fmt.Errorf("obtain crash-recovery process handle: %w", handleErr)
	}
	if assignErr != nil {
		_ = windows.CloseHandle(job)
		return nil, fmt.Errorf("assign crash-recovery process to job: %w", assignErr)
	}
	return &crashRecoveryConfinement{job: job}, nil
}

// release closes the job object, terminating the produced program's own
// process if it is somehow still running and every descendant it spawned at
// any depth. Safe to call more than once and safe to call after the
// process has already exited.
func (confinement *crashRecoveryConfinement) release() error {
	if confinement == nil || confinement.closed {
		return nil
	}
	confinement.closed = true
	if err := windows.CloseHandle(confinement.job); err != nil {
		return fmt.Errorf("close crash-recovery job object: %w", err)
	}
	return nil
}

// stillActive is STILL_ACTIVE (0x103), the exit code Windows reports for a
// process handle that has not yet exited. Not exposed by golang.org/x/sys/
// windows as a named constant.
const stillActive = 259

// crashRecoveryProcessRunning reports whether the process named by pid is
// still running, so the orphan-child assertion can tell a confined child
// that died with its job from one that is still there. A pid Windows no
// longer recognises (OpenProcess fails) reports not running rather than an
// error -- that is the expected, common case once the job has closed.
func crashRecoveryProcessRunning(pid int) (bool, error) {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false, nil
	}
	defer func() { _ = windows.CloseHandle(handle) }()
	var exitCode uint32
	if err := windows.GetExitCodeProcess(handle, &exitCode); err != nil {
		return false, fmt.Errorf("get exit code for pid %d: %w", pid, err)
	}
	return exitCode == stillActive, nil
}
