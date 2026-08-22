package coordinator

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// pipe039CloneAndAdvance clones baseWorktree into a fresh directory -- this
// run's own worktree, sharing the base revision's exact object history --
// then applies edit on top and commits it, simulating the run's own
// produced work. It returns the clone's path and the resulting (candidate)
// revision.
func pipe039CloneAndAdvance(t *testing.T, baseWorktree string, edit map[string]string) (clone, revision string) {
	t.Helper()
	clone = t.TempDir()
	// t.TempDir already exists; git clone refuses a non-empty target
	// directory it did not create itself, so clone into a child path.
	clone = filepath.Join(clone, "work")
	cloneCmd := exec.Command("git", "clone", baseWorktree, clone)
	if output, err := cloneCmd.CombinedOutput(); err != nil {
		t.Fatalf("git clone: %v\n%s", err, output)
	}
	for path, body := range edit {
		full := filepath.Join(clone, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pipe136Git(t, clone, "add", ".")
	pipe136Git(t, clone, "-c", "user.name=pipe039", "-c", "user.email=pipe039@test.local",
		"commit", "-m", "the run's own change")
	revision = strings.TrimSpace(pipe136Git(t, clone, "rev-parse", "HEAD"))
	return clone, revision
}

// TestPIPE039_RegressionHoldsWhenTheSuitePassesUnchangedAtTheProducedRevision
// is the happy path: a run that adds a new, passing, unrelated test on top
// of the base revision must not be failed for it -- the pre-existing suite's
// own failing set (empty, here) is exactly the same at both revisions.
func TestPIPE039_RegressionHoldsWhenTheSuitePassesUnchangedAtTheProducedRevision(t *testing.T) {
	baseWorktree, baseRevision := pipe136GitFixture(t, pipe136PassingSuite)
	base, err := CaptureBaseRevisionSuiteResult(
		t.Context(), baseWorktree, baseRevision, directVerificationStageRunner)
	if err != nil {
		t.Fatalf("capturing base: %v", err)
	}

	clone, _ := pipe039CloneAndAdvance(t, baseWorktree, map[string]string{
		"more_test.go": "package pipe136\n\nimport \"testing\"\n\n" +
			"func TestMore(t *testing.T) {\n\tif Add(1, 1) != 2 {\n\t\tt.Fatal(\"no\")\n\t}\n}\n",
	})

	outcome := checkRegression(t.Context(), clone, "", base)
	if !outcome.Held {
		t.Fatalf("an unrelated, passing addition on top of the base revision "+
			"was failed for regression: %s", outcome.Detail)
	}
}

// TestPIPE039_RegressionFailsAndNamesTheNewlyFailingTest is the
// discrimination case: the run's own change breaks a pre-existing test that
// passed at the base revision. The suite passing was never asked of this
// stage -- only that the pre-existing suite's own answer be unchanged -- and
// this is exactly the case StagePathCoverage/StageRegression's own
// produced-file scoping would otherwise leave uncovered, because Add itself
// is pre-existing code this run's own new declarations never touch.
func TestPIPE039_RegressionFailsAndNamesTheNewlyFailingTest(t *testing.T) {
	baseWorktree, baseRevision := pipe136GitFixture(t, pipe136PassingSuite)
	base, err := CaptureBaseRevisionSuiteResult(
		t.Context(), baseWorktree, baseRevision, directVerificationStageRunner)
	if err != nil {
		t.Fatalf("capturing base: %v", err)
	}

	clone, _ := pipe039CloneAndAdvance(t, baseWorktree, map[string]string{
		"add.go": "package pipe136\n\nfunc Add(a, b int) int { return a + b + 1 }\n",
	})

	outcome := checkRegression(t.Context(), clone, "", base)
	if outcome.Held {
		t.Fatal("a change that breaks a pre-existing, passing test was not " +
			"failed for regression")
	}
	if outcome.Cause != "regression" {
		t.Errorf("outcome cause = %q, want %q", outcome.Cause, "regression")
	}
	if !strings.Contains(outcome.Detail, "TestAdd") {
		t.Errorf("regression failure does not name the newly failing test: %q",
			outcome.Detail)
	}
}

// TestPIPE039_RegressionReportsHonestlyWithNoBaseCaptured covers the case
// nothing in this run captured a base-revision result at all: the stage
// must skip and say so, never fabricate a pass or a failure over a
// comparison nobody made.
func TestPIPE039_RegressionReportsHonestlyWithNoBaseCaptured(t *testing.T) {
	worktree, _ := pipe136GitFixture(t, pipe136PassingSuite)
	outcome := checkRegression(t.Context(), worktree, "", pipeline.PreChangeSuiteResult{})
	if outcome.Held {
		t.Fatal("held with no base-revision result to compare against")
	}
	if !outcome.Skipped {
		t.Errorf("expected an honest skip with no base captured, got a failure: %s",
			outcome.Detail)
	}
}

// TestPIPE039_RegressionReportsHonestlyWhenNothingHasAdvanced covers the
// zero-change case: the worktree is still exactly at the base revision, so
// there is no produced revision yet to compare. This must report honestly,
// not silently compare a result against itself.
func TestPIPE039_RegressionReportsHonestlyWhenNothingHasAdvanced(t *testing.T) {
	worktree, revision := pipe136GitFixture(t, pipe136PassingSuite)
	base, err := CaptureBaseRevisionSuiteResult(
		t.Context(), worktree, revision, directVerificationStageRunner)
	if err != nil {
		t.Fatalf("capturing base: %v", err)
	}
	outcome := checkRegression(t.Context(), worktree, "", base)
	if !outcome.Skipped {
		t.Errorf("expected an honest skip when the worktree has not advanced "+
			"past the base revision, got held=%v detail=%q", outcome.Held, outcome.Detail)
	}
}

// TestPIPE039_RegressionUsesBaseRevisionResultStillBoundTo proves the reuse
// PIPE-136's own doc comment names directly: when a caller supplies the
// scratch clone its base capture came from, checkRegression re-validates it
// through BaseRevisionResultStillBoundTo before trusting it, and refuses
// with a named reason rather than silently comparing against a base that
// has since been mutated out from under the captured result.
func TestPIPE039_RegressionUsesBaseRevisionResultStillBoundTo(t *testing.T) {
	baseWorktree, baseRevision := pipe136GitFixture(t, pipe136PassingSuite)
	base, err := CaptureBaseRevisionSuiteResult(
		t.Context(), baseWorktree, baseRevision, directVerificationStageRunner)
	if err != nil {
		t.Fatalf("capturing base: %v", err)
	}
	clone, _ := pipe039CloneAndAdvance(t, baseWorktree, map[string]string{
		"more_test.go": "package pipe136\n\nimport \"testing\"\n\n" +
			"func TestMore(t *testing.T) {\n\tif Add(1, 1) != 2 {\n\t\tt.Fatal(\"no\")\n\t}\n}\n",
	})

	// The scratch clone stays untouched: still bound, so the run holds.
	if outcome := checkRegression(t.Context(), clone, baseWorktree, base); !outcome.Held {
		t.Fatalf("an untouched base worktree was refused as no longer bound: %s",
			outcome.Detail)
	}

	// Something mutates the scratch clone after capture -- the exact
	// scenario TestPIPE136_StillBoundToRefusesAWorktreeMutatedSinceCapture
	// proves BaseRevisionResultStillBoundTo itself catches.
	if err := os.WriteFile(filepath.Join(baseWorktree, "extra.go"),
		[]byte("package pipe136\n\nfunc Extra() int { return 1 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pipe136Git(t, baseWorktree, "add", ".")
	pipe136Git(t, baseWorktree, "-c", "user.name=pipe039", "-c", "user.email=pipe039@test.local",
		"commit", "-m", "something else touched the scratch clone")

	outcome := checkRegression(t.Context(), clone, baseWorktree, base)
	if outcome.Held {
		t.Fatal("a base worktree mutated since capture was not refused")
	}
	if outcome.Skipped {
		t.Fatal("a stale base capture should be reported as a failure to " +
			"trust, not a skip")
	}
	if !strings.Contains(outcome.Detail, "no longer trustworthy") {
		t.Errorf("failure does not name the staleness reason: %q", outcome.Detail)
	}
}

// TestPIPE039_RegressionRefusesADirtyProducedRevision covers the
// uncommitted-change case separately from the "not advanced at all" case:
// the run's own worktree has moved past the base revision but still
// carries an uncommitted edit on top of it.
func TestPIPE039_RegressionRefusesADirtyProducedRevision(t *testing.T) {
	baseWorktree, baseRevision := pipe136GitFixture(t, pipe136PassingSuite)
	base, err := CaptureBaseRevisionSuiteResult(
		t.Context(), baseWorktree, baseRevision, directVerificationStageRunner)
	if err != nil {
		t.Fatalf("capturing base: %v", err)
	}
	clone, _ := pipe039CloneAndAdvance(t, baseWorktree, map[string]string{
		"more_test.go": "package pipe136\n\nimport \"testing\"\n\n" +
			"func TestMore(t *testing.T) {\n\tif Add(1, 1) != 2 {\n\t\tt.Fatal(\"no\")\n\t}\n}\n",
	})
	if err := os.WriteFile(filepath.Join(clone, "uncommitted.go"),
		[]byte("package pipe136\n\nfunc Uncommitted() int { return 1 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	outcome := checkRegression(t.Context(), clone, "", base)
	if outcome.Held || outcome.Skipped {
		t.Fatalf("a dirty produced revision was not refused: held=%v skipped=%v detail=%q",
			outcome.Held, outcome.Skipped, outcome.Detail)
	}
	if !strings.Contains(outcome.Detail, "uncommitted") {
		t.Errorf("failure does not name the uncommitted-change reason: %q", outcome.Detail)
	}
}
