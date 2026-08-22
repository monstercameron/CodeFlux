package worker

import (
	"strings"
	"testing"
)

// PIPE-148p. The capture is only worth having if it keeps the bytes that
// explain a crash, and only safe to have if it cannot grow without bound.

func TestPIPE148p_ShortOutputIsRetainedWhole(t *testing.T) {
	process := &Process{}
	if _, err := process.diagnostics.Write([]byte("panic: nil map write\n")); err != nil {
		t.Fatal(err)
	}
	if got := process.Diagnostics(); got != "panic: nil map write\n" {
		t.Fatalf("diagnostics = %q", got)
	}
}

func TestPIPE148p_NothingWrittenIsNothingReported(t *testing.T) {
	process := &Process{}
	if got := process.Diagnostics(); got != "" {
		t.Fatalf("a silent worker reported %q", got)
	}
	// And a nil process is safe: reap runs on paths where the launch failed.
	var absent *Process
	if got := absent.Diagnostics(); got != "" {
		t.Fatalf("a nil process reported %q", got)
	}
}

// TestPIPE148p_TheTailIsKeptNotTheHead is the substance of the choice.
//
// A Go panic prints its message and stack LAST. Keeping the first 16 KiB of a
// worker that logged steadily before dying would retain the least useful bytes
// available and discard the panic itself -- a capture that looks like evidence
// and answers nothing.
func TestPIPE148p_TheTailIsKeptNotTheHead(t *testing.T) {
	process := &Process{}
	noise := strings.Repeat("routine log line that nobody will read\n", 2000)
	if _, err := process.diagnostics.Write([]byte(noise)); err != nil {
		t.Fatal(err)
	}
	panicText := "panic: runtime error: index out of range [5] with length 3\n\ngoroutine 1 [running]:\n"
	if _, err := process.diagnostics.Write([]byte(panicText)); err != nil {
		t.Fatal(err)
	}

	captured := process.Diagnostics()
	if !strings.Contains(captured, "panic: runtime error") {
		t.Fatal("the panic was dropped in favour of earlier noise; the head was kept, not the tail")
	}
	if !strings.HasSuffix(captured, panicText) {
		t.Fatalf("the capture does not end at the last thing written: %q", captured[len(captured)-80:])
	}
}

func TestPIPE148p_TheCaptureIsBounded(t *testing.T) {
	process := &Process{}
	for round := 0; round < 50; round++ {
		if _, err := process.diagnostics.Write([]byte(strings.Repeat("x", 4096))); err != nil {
			t.Fatal(err)
		}
	}
	captured := process.Diagnostics()
	// The marker adds a line, so the bound is on the retained payload.
	if len(captured) > maximumWorkerDiagnosticBytes+128 {
		t.Fatalf("capture grew to %d bytes against a %d bound",
			len(captured), maximumWorkerDiagnosticBytes)
	}
}

// TestPIPE148p_TruncationIsMarked. A reader who cannot tell that bytes were
// dropped reads the retained tail as the whole output and draws conclusions
// about a beginning that is not there -- the same failure the capture exists to
// prevent, one level down.
func TestPIPE148p_TruncationIsMarked(t *testing.T) {
	process := &Process{}
	if _, err := process.diagnostics.Write([]byte(strings.Repeat("y", maximumWorkerDiagnosticBytes*2))); err != nil {
		t.Fatal(err)
	}
	captured := process.Diagnostics()
	if !strings.HasPrefix(captured, "[earlier output dropped;") {
		t.Fatalf("truncation is silent: %q", captured[:60])
	}

	// A capture that fits is NOT marked, or the marker means nothing.
	small := &Process{}
	if _, err := small.diagnostics.Write([]byte("clean exit\n")); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(small.Diagnostics(), "dropped") {
		t.Fatal("an untruncated capture claims truncation")
	}
}

// TestPIPE148p_ASingleOversizeWriteKeepsItsOwnTail covers the branch where one
// write alone exceeds the bound, which is how a process dumping a large buffer
// in one call arrives.
func TestPIPE148p_ASingleOversizeWriteKeepsItsOwnTail(t *testing.T) {
	process := &Process{}
	if _, err := process.diagnostics.Write([]byte("earlier\n")); err != nil {
		t.Fatal(err)
	}
	oversize := strings.Repeat("z", maximumWorkerDiagnosticBytes) + "THE-END"
	if _, err := process.diagnostics.Write([]byte(oversize)); err != nil {
		t.Fatal(err)
	}
	captured := process.Diagnostics()
	if !strings.HasSuffix(captured, "THE-END") {
		t.Fatal("the oversize write's own tail was not kept")
	}
	// The retained PAYLOAD must not contain the earlier write. The assertion
	// is made after the truncation marker rather than over the whole string,
	// because the marker's own wording contains the word "earlier" and a naive
	// Contains check fails on the capture being correct.
	payload := captured
	if index := strings.Index(captured, "\n"); strings.HasPrefix(captured, "[earlier output dropped;") && index >= 0 {
		payload = captured[index+1:]
	}
	if strings.Contains(payload, "earlier\n") {
		t.Fatal("content that cannot fit was retained anyway")
	}
}

// TestPIPE148p_WritesNeverFail. A diagnostic sink that can fail the process it
// is observing is worse than the io.Discard it replaces.
func TestPIPE148p_WritesNeverFail(t *testing.T) {
	process := &Process{}
	for _, payload := range [][]byte{nil, {}, []byte("a"), []byte(strings.Repeat("b", 1<<20))} {
		written, err := process.diagnostics.Write(payload)
		if err != nil {
			t.Fatalf("write failed: %v", err)
		}
		if written != len(payload) {
			t.Fatalf("write reported %d of %d bytes", written, len(payload))
		}
	}
}
