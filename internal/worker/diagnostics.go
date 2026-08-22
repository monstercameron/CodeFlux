package worker

import (
	"sync"
)

// Worker crash diagnostics (PIPE-148p).
//
// WHAT WAS LOST. Launch wired both command.Stdout and command.Stderr to
// io.Discard, and nothing downstream captured them: the supervisor recorded an
// exit code and nothing else. A worker that died by panic, by OOM kill, or by a
// Go runtime error took its only explanation with it, and recovery then
// classified the crash while the one artifact that would have explained it was
// already gone.
//
// That contradicts the recovery rule directly -- a frozen failure retains
// redacted diagnostics -- and it contradicts it in the case that matters most,
// because a worker that exits cleanly needs no explanation and a worker that
// panics is the only one anybody will ask about.
//
// WHY BOUNDED, AND WHY A TAIL. A crashing process can write without limit, and
// AGENTS.md forbids unbounded output buffers. The tail is kept rather than the
// head because a Go panic prints its message and stack LAST: keeping the first
// 8KB of a runaway logger would retain the least useful bytes available and
// discard the panic itself.

// maximumWorkerDiagnosticBytes bounds what one worker's diagnostics may retain.
//
// Sixteen kilobytes holds a Go panic with a deep stack -- the case this exists
// for -- with room to spare, and is small enough that a worker looping on
// stderr cannot consume meaningful memory. It is a tail, so a process that
// writes a gigabyte still costs this much.
const maximumWorkerDiagnosticBytes = 16 << 10

// diagnosticTail is an io.Writer that retains only the last
// maximumWorkerDiagnosticBytes it was given.
//
// It is safe for concurrent use because exec.Cmd writes stdout and stderr from
// separate goroutines when both are non-file writers, and Diagnostics may be
// read from the reaping goroutine while the process is still exiting.
type diagnosticTail struct {
	mutex    sync.Mutex
	buffer   []byte
	overflow bool
}

// Write retains the tail of everything written, never blocking and never
// failing: a diagnostic sink that can fail the process it is observing would
// be worse than the discard it replaces.
func (tail *diagnosticTail) Write(payload []byte) (int, error) {
	written := len(payload)
	tail.mutex.Lock()
	defer tail.mutex.Unlock()
	if len(payload) >= maximumWorkerDiagnosticBytes {
		// The write alone overflows, so nothing previously retained can
		// survive and only this write's own tail is kept.
		tail.buffer = append(tail.buffer[:0], payload[len(payload)-maximumWorkerDiagnosticBytes:]...)
		tail.overflow = true
		return written, nil
	}
	tail.buffer = append(tail.buffer, payload...)
	if excess := len(tail.buffer) - maximumWorkerDiagnosticBytes; excess > 0 {
		tail.buffer = append(tail.buffer[:0], tail.buffer[excess:]...)
		tail.overflow = true
	}
	return written, nil
}

// snapshot returns the retained tail and whether anything was dropped.
func (tail *diagnosticTail) snapshot() (string, bool) {
	if tail == nil {
		return "", false
	}
	tail.mutex.Lock()
	defer tail.mutex.Unlock()
	return string(tail.buffer), tail.overflow
}

// Diagnostics returns the tail of what this worker wrote to stdout and stderr.
//
// The truncation is MARKED rather than silent. A reader who cannot tell that
// bytes were dropped will read the retained tail as the whole output and draw
// conclusions about a beginning that is not there -- which is the failure mode
// this whole capture exists to prevent, reintroduced one level down.
//
// It is safe to call before the process exits; it returns what has been written
// so far. The supervisor calls it after Wait, when the streams are closed.
func (process *Process) Diagnostics() string {
	if process == nil {
		return ""
	}
	tail, overflow := process.diagnostics.snapshot()
	if tail == "" {
		return ""
	}
	if overflow {
		return "[earlier output dropped; retaining the last " +
			itoaBytes(maximumWorkerDiagnosticBytes) + " bytes]\n" + tail
	}
	return tail
}

// itoaBytes formats without importing strconv into this file's narrow purpose.
func itoaBytes(value int) string {
	if value == 0 {
		return "0"
	}
	digits := make([]byte, 0, 8)
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}
