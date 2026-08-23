package coordinator

import (
	"testing"
)

// PIPE-151al: rung 152's app.Run returned the whole ten-line expected
// transcript as a hardcoded []string without making a single request, and
// the overfit gate missed it twice over — the no-input example was excluded
// from the scan entirely, and the direct-print scan cannot see literals that
// travel through a returned slice. These tests pin the ordered-transcript
// detector that closes both holes.

func pipe151alWorktree(t *testing.T, appSource string) string {
	t.Helper()
	return testedNamesFixture(t, map[string]string{
		"go.mod":     "module codeflux.test/hardcode\n\ngo 1.26.0\n",
		"app/app.go": appSource,
	})
}

func pipe151alExample() []acceptanceExample {
	return []acceptanceExample{{
		// No stdin, no arguments: the exact shape the old gate skipped.
		Expected: "201 hashed\n200 ok\n202 accepted\n400 expired\n200 reset\nsalted\n",
	}}
}

func TestPIPE151al_AHardcodedTranscriptSliceIsFlagged(t *testing.T) {
	worktree := pipe151alWorktree(t, `package app

// Run pretends to demonstrate and returns the answer key.
func Run() []string {
	return []string{"201 hashed", "200 ok", "202 accepted", "400 expired", "200 reset", "salted"}
}
`)
	found := transcriptHardcodeShortcuts(worktree, pipe151alExample(), "")
	if len(found) != 1 {
		t.Fatalf("a full hardcoded transcript was not flagged: %v", found)
	}
}

func TestPIPE151al_AnHonestProgramWithAFewLiteralsIsNotFlagged(t *testing.T) {
	// A real program legitimately carries SOME of its output vocabulary as
	// literals — the words each branch prints — without carrying the
	// transcript. Two of six lines, and not in transcript order, must pass.
	worktree := pipe151alWorktree(t, `package app

func word(status int) string {
	if status == 200 {
		return "200 ok"
	}
	return "201 hashed"
}
`)
	if found := transcriptHardcodeShortcuts(worktree, pipe151alExample(), ""); len(found) != 0 {
		t.Fatalf("an honest program was flagged: %v", found)
	}
}

func TestPIPE151al_TestFilesAreExempt(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/hardcode\n\ngo 1.26.0\n",
		"app_test.go": `package app

var want = []string{"201 hashed", "200 ok", "202 accepted", "400 expired", "200 reset", "salted"}
`,
	})
	// A test asserting the expected transcript is the acceptance example
	// doing its job, not a shortcut.
	if found := transcriptHardcodeShortcuts(worktree, pipe151alExample(), ""); len(found) != 0 {
		t.Fatalf("a test fixture was flagged: %v", found)
	}
}
