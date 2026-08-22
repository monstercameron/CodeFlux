package coordinator

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// pipe136GitFixture writes files, commits them in a fresh git repository,
// and returns the worktree path and the resulting revision -- a real git
// history, not a fake, so Capture's own git plumbing is exercised end to
// end.
func pipe136GitFixture(t *testing.T, files map[string]string) (worktree, revision string) {
	t.Helper()
	root := t.TempDir()
	for path, body := range files {
		full := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pipe136Git(t, root, "init")
	pipe136Git(t, root, "add", ".")
	pipe136Git(t, root, "-c", "user.name=pipe136", "-c", "user.email=pipe136@test.local",
		"commit", "-m", "base revision")
	revision = strings.TrimSpace(pipe136Git(t, root, "rev-parse", "HEAD"))
	return root, revision
}

func pipe136Git(t *testing.T, dir string, arguments ...string) string {
	t.Helper()
	command := exec.CommandContext(t.Context(), "git", arguments...)
	command.Dir = dir
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", arguments, err, output)
	}
	return string(output)
}

const pipe136GoMod = "module codeflux.test/pipe136\n\ngo 1.26.0\n"

// pipe136PassingSuite is a small module whose suite passes.
var pipe136PassingSuite = map[string]string{
	"go.mod": pipe136GoMod,
	"add.go": "package pipe136\n\nfunc Add(a, b int) int { return a + b }\n",
	"add_test.go": "package pipe136\n\nimport \"testing\"\n\n" +
		"func TestAdd(t *testing.T) {\n\tif Add(2, 3) != 5 {\n\t\tt.Fatal(\"wrong sum\")\n\t}\n}\n",
}

// pipe136FailingSuite is a small module whose suite builds fine but one
// named test fails -- the base revision was already broken, which is a
// legitimate result and not a capture error.
var pipe136FailingSuite = map[string]string{
	"go.mod": pipe136GoMod,
	"add.go": "package pipe136\n\nfunc Add(a, b int) int { return a + b }\n",
	"add_test.go": "package pipe136\n\nimport \"testing\"\n\n" +
		"func TestAdd(t *testing.T) {\n\tif Add(2, 3) != 6 {\n\t\tt.Fatal(\"wrong sum\")\n\t}\n}\n" +
		"func TestAddIsCommutative(t *testing.T) {\n\tif Add(2, 3) != Add(3, 2) {\n\t\tt.Fatal(\"not commutative\")\n\t}\n}\n",
}

// pipe136BuildBrokenSuite is a small module that does not even compile.
var pipe136BuildBrokenSuite = map[string]string{
	"go.mod": pipe136GoMod,
	"add.go": "package pipe136\n\nfunc Add(a, b int) int { return a + b + }\n",
}

// TestPIPE136_CapturesBaseRevisionSuiteResultBeforeMutation is the happy
// path: capture against a clean worktree at the exact revision it reports,
// and the result is a snapshot -- unaffected by whatever happens to the
// worktree afterward, not a live re-query. The returned value is exactly
// pipeline.PreChangeSuiteResult, the type PIPE-119's
// JudgePreChangeSuiteUnchanged already knows how to compare.
func TestPIPE136_CapturesBaseRevisionSuiteResultBeforeMutation(t *testing.T) {
	worktree, revision := pipe136GitFixture(t, pipe136PassingSuite)
	result, err := CaptureBaseRevisionSuiteResult(
		t.Context(), worktree, revision, directVerificationStageRunner)
	if err != nil {
		t.Fatalf("capture refused a clean worktree at its own revision: %v", err)
	}
	if result.BuildFailed {
		t.Fatalf("a compiling base revision was recorded as build-failed: %+v", result)
	}
	if len(result.Failing) != 0 {
		t.Fatalf("a passing base suite recorded failing tests: %+v", result)
	}
	if result.Revision != revision {
		t.Errorf("result bound to %q, want %q", result.Revision, revision)
	}
	if err := result.Validate(); err != nil {
		t.Errorf("the captured result does not validate: %v", err)
	}

	// Prove it satisfies the actual consumer: an identical result compared
	// with itself at a different candidate revision must be judged
	// unchanged.
	candidate := result
	candidate.Revision = revision + "-candidate"
	if err := pipeline.JudgePreChangeSuiteUnchanged(result, candidate); err != nil {
		t.Errorf("an unchanged suite was refused by the actual PIPE-119 oracle: %v", err)
	}

	// Mutate the worktree after capture: the ALREADY-CAPTURED value must not
	// change, because it is a snapshot bound to a point in time, not a
	// pointer that re-evaluates the worktree's current state.
	if err := os.WriteFile(filepath.Join(worktree, "break.go"),
		[]byte("package pipe136\n\nfunc BrokenSyntax( {\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if result.BuildFailed || result.Revision != revision {
		t.Errorf("a captured result changed after the worktree was mutated: %+v", result)
	}
}

// TestPIPE136_CapturedResultNamesAFailingBaseTestHonestly proves a base
// revision that was already broken is recorded as such -- the exact failing
// test named in Failing, BuildFailed false, err=nil -- rather than treated
// as a capture error. PIPE-119's oracle needs to know the suite was already
// failing just as much as it needs to know it was clean, and needs to know
// WHICH test, not merely that something failed.
func TestPIPE136_CapturedResultNamesAFailingBaseTestHonestly(t *testing.T) {
	worktree, revision := pipe136GitFixture(t, pipe136FailingSuite)
	result, err := CaptureBaseRevisionSuiteResult(
		t.Context(), worktree, revision, directVerificationStageRunner)
	if err != nil {
		t.Fatalf("a failing-but-otherwise-clean base suite was treated as a "+
			"capture error: %v", err)
	}
	if result.BuildFailed {
		t.Fatal("a compiling base revision was recorded as build-failed")
	}
	want := "codeflux.test/pipe136.TestAdd"
	found := false
	for _, name := range result.Failing {
		if name == want {
			found = true
		}
		if name == "codeflux.test/pipe136.TestAddIsCommutative" {
			t.Errorf("a passing test was recorded as failing: %v", result.Failing)
		}
	}
	if !found {
		t.Fatalf("Failing does not name the one test that actually failed: %v",
			result.Failing)
	}
	if err := result.Validate(); err != nil {
		t.Errorf("the captured result does not validate: %v", err)
	}
}

// TestPIPE136_CapturedResultRecordsABuildFailureSeparatelyFromTestFailures
// proves the build/test split: a base revision that does not compile is
// BuildFailed=true with an EMPTY Failing list, matching
// PreChangeSuiteResult.Validate's own rule that a suite which never ran
// cannot also report which tests failed.
func TestPIPE136_CapturedResultRecordsABuildFailureSeparatelyFromTestFailures(t *testing.T) {
	worktree, revision := pipe136GitFixture(t, pipe136BuildBrokenSuite)
	result, err := CaptureBaseRevisionSuiteResult(
		t.Context(), worktree, revision, directVerificationStageRunner)
	if err != nil {
		t.Fatalf("a build-broken-but-otherwise-clean base revision was "+
			"treated as a capture error: %v", err)
	}
	if !result.BuildFailed {
		t.Fatal("a base revision that does not compile was not recorded as build-failed")
	}
	if len(result.Failing) != 0 {
		t.Errorf("a build failure also reported named test failures: %v", result.Failing)
	}
	if err := result.Validate(); err != nil {
		t.Errorf("the captured result does not validate: %v", err)
	}
}

// TestPIPE136_CaptureRefusesEmptyExpectedRevision refuses a capture nothing
// can bind to a revision.
func TestPIPE136_CaptureRefusesEmptyExpectedRevision(t *testing.T) {
	worktree, _ := pipe136GitFixture(t, pipe136PassingSuite)
	_, err := CaptureBaseRevisionSuiteResult(
		t.Context(), worktree, "  ", directVerificationStageRunner)
	if !errors.Is(err, ErrBaseRevisionWorktreeMutated) {
		t.Fatalf("an empty expected revision was not refused with the typed "+
			"error: %v", err)
	}
}

// TestPIPE136_CaptureRefusesWorktreeAdvancedPastExpectedRevision is the
// direct proof that capture must happen BEFORE a run mutation: asking to
// bind a capture to a revision the worktree has already moved past --
// exactly what "the run already committed something" looks like -- is
// refused with the typed error rather than silently binding the NEW
// revision's suite result to the OLD revision's name.
func TestPIPE136_CaptureRefusesWorktreeAdvancedPastExpectedRevision(t *testing.T) {
	worktree, baseRevision := pipe136GitFixture(t, pipe136PassingSuite)
	// Simulate the run having already advanced the worktree by committing
	// again before capture is ever called.
	if err := os.WriteFile(filepath.Join(worktree, "extra.go"),
		[]byte("package pipe136\n\nfunc Extra() int { return 1 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pipe136Git(t, worktree, "add", ".")
	pipe136Git(t, worktree, "-c", "user.name=pipe136", "-c", "user.email=pipe136@test.local",
		"commit", "-m", "run already mutated this")

	_, err := CaptureBaseRevisionSuiteResult(
		t.Context(), worktree, baseRevision, directVerificationStageRunner)
	if !errors.Is(err, ErrBaseRevisionWorktreeMutated) {
		t.Fatalf("a worktree already advanced past the expected base revision "+
			"was not refused with the typed error: %v", err)
	}
	if !strings.Contains(err.Error(), baseRevision) {
		t.Errorf("the refusal does not name the expected revision: %v", err)
	}
}

// TestPIPE136_CaptureRefusesDirtyWorktree refuses a capture whose worktree
// carries an uncommitted change on top of the expected revision -- that
// change is not part of the base revision either, and a "base" result
// measured with it present would be contaminated.
func TestPIPE136_CaptureRefusesDirtyWorktree(t *testing.T) {
	worktree, revision := pipe136GitFixture(t, pipe136PassingSuite)
	if err := os.WriteFile(filepath.Join(worktree, "add.go"),
		[]byte("package pipe136\n\nfunc Add(a, b int) int { return a + b + 0 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := CaptureBaseRevisionSuiteResult(
		t.Context(), worktree, revision, directVerificationStageRunner)
	if !errors.Is(err, ErrBaseRevisionWorktreeMutated) {
		t.Fatalf("a dirty worktree was not refused with the typed error: %v", err)
	}
}

// TestPIPE136_StillBoundToAcceptsAnUnmutatedWorktree is the positive case:
// nothing has changed since capture, so the oracle still applies.
func TestPIPE136_StillBoundToAcceptsAnUnmutatedWorktree(t *testing.T) {
	worktree, revision := pipe136GitFixture(t, pipe136PassingSuite)
	result, err := CaptureBaseRevisionSuiteResult(
		t.Context(), worktree, revision, directVerificationStageRunner)
	if err != nil {
		t.Fatalf("capture: %v", err)
	}
	if err := BaseRevisionResultStillBoundTo(t.Context(), worktree, result); err != nil {
		t.Errorf("an unmutated worktree was refused as no longer bound: %v", err)
	}
}

// TestPIPE136_StillBoundToRefusesAWorktreeMutatedSinceCapture is the seam
// PIPE-039's regression stage relies on: a comparison against a worktree
// that has changed since a base-revision result was captured is refused
// with the typed error, rather than silently comparing against the wrong
// thing.
func TestPIPE136_StillBoundToRefusesAWorktreeMutatedSinceCapture(t *testing.T) {
	worktree, revision := pipe136GitFixture(t, pipe136PassingSuite)
	result, err := CaptureBaseRevisionSuiteResult(
		t.Context(), worktree, revision, directVerificationStageRunner)
	if err != nil {
		t.Fatalf("capture: %v", err)
	}

	// A new commit landed since capture -- the run doing its work.
	if err := os.WriteFile(filepath.Join(worktree, "extra.go"),
		[]byte("package pipe136\n\nfunc Extra() int { return 1 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pipe136Git(t, worktree, "add", ".")
	pipe136Git(t, worktree, "-c", "user.name=pipe136", "-c", "user.email=pipe136@test.local",
		"commit", "-m", "the run's own change")

	err = BaseRevisionResultStillBoundTo(t.Context(), worktree, result)
	if !errors.Is(err, ErrBaseRevisionWorktreeMutated) {
		t.Fatalf("a worktree mutated since capture was not refused with the "+
			"typed error: %v", err)
	}
}

// TestPIPE136_StillBoundToRefusesUncommittedChangeSinceCapture covers the
// dirty-without-a-new-commit case separately from an advanced HEAD.
func TestPIPE136_StillBoundToRefusesUncommittedChangeSinceCapture(t *testing.T) {
	worktree, revision := pipe136GitFixture(t, pipe136PassingSuite)
	result, err := CaptureBaseRevisionSuiteResult(
		t.Context(), worktree, revision, directVerificationStageRunner)
	if err != nil {
		t.Fatalf("capture: %v", err)
	}
	if err := os.WriteFile(filepath.Join(worktree, "add.go"),
		[]byte("package pipe136\n\nfunc Add(a, b int) int { return a + b + 0 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err = BaseRevisionResultStillBoundTo(t.Context(), worktree, result)
	if !errors.Is(err, ErrBaseRevisionWorktreeMutated) {
		t.Fatalf("an uncommitted change since capture was not refused with "+
			"the typed error: %v", err)
	}
}

// TestPIPE136_StillBoundToRefusesAnEmptyResult covers the zero-value case: a
// result nobody captured names no revision to be bound to.
func TestPIPE136_StillBoundToRefusesAnEmptyResult(t *testing.T) {
	worktree, _ := pipe136GitFixture(t, pipe136PassingSuite)
	var zero pipeline.PreChangeSuiteResult
	err := BaseRevisionResultStillBoundTo(t.Context(), worktree, zero)
	if !errors.Is(err, ErrBaseRevisionWorktreeMutated) {
		t.Fatalf("an unbound result was not refused with the typed error: %v", err)
	}
}
