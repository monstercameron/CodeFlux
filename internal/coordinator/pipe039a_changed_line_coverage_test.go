package coordinator

import (
	"strings"
	"testing"
)

// pipe039aHeavilyTestedLibrary is a base fixture with one pre-existing
// function exercised by several passing tests, so the PACKAGE'S OVERALL
// coverage is high before this run touches anything -- the exact condition
// the design note for PIPE-039a asks be proven against: a high aggregate
// must not hide one changed, uncovered line.
var pipe039aHeavilyTestedLibrary = map[string]string{
	"lib.go": "package lib\n\n" +
		"func Heavy(value int) int {\n" +
		"\tif value < 0 {\n\t\treturn -value\n\t}\n" +
		"\treturn value\n" +
		"}\n",
	"lib_test.go": "package lib\n\nimport \"testing\"\n\n" +
		"func TestHeavyPositive(t *testing.T) {\n" +
		"\tif Heavy(3) != 3 {\n\t\tt.Fatal(\"no\")\n\t}\n}\n\n" +
		"func TestHeavyNegative(t *testing.T) {\n" +
		"\tif Heavy(-3) != 3 {\n\t\tt.Fatal(\"no\")\n\t}\n}\n",
}

// TestPIPE039a_ChangedLineCoverageHoldsWhenTheChangedLineIsExercised is the
// happy path, mirroring TestPIPE115's own "scoped" case: a run's new
// function, fully covered by its own new test, must hold even though the
// pre-existing Heavy function's tests are the ones actually driving the
// package's aggregate percentage.
func TestPIPE039a_ChangedLineCoverageHoldsWhenTheChangedLineIsExercised(t *testing.T) {
	worktree, base := newAttributionFixture(t, pipe039aHeavilyTestedLibrary)
	writeAttributionFile(t, worktree, "lib.go",
		pipe039aHeavilyTestedLibrary["lib.go"]+
			"\nfunc New(value int) int { return value + 1 }\n", true)
	writeAttributionFile(t, worktree, "lib_test.go",
		pipe039aHeavilyTestedLibrary["lib_test.go"]+
			"\nfunc TestNew(t *testing.T) {\n\tif New(1) != 2 {\n\t\tt.Fatal(\"no\")\n\t}\n}\n", true)

	attribution := deriveChangeAttribution(t.Context(), worktree, base)
	if !attribution.Established {
		t.Fatal("attribution was not established")
	}

	outcome := checkChangedLineCoverage(t.Context(), worktree, attribution)
	if !outcome.Held {
		t.Errorf("a fully-tested changed function was failed for coverage: %s",
			outcome.Detail)
	}
}

// TestPIPE039a_ChangedLineCoverageFailsAChangedLineNoTestRuns is the
// discrimination fixture the design note asks for directly: New is added
// alongside Heavy's already-high, pre-existing coverage, and nothing tests
// New at all. The suite still passes -- Go permits an unreferenced
// top-level function, and nothing calls New in a way that could fail -- so
// this is exactly "a change nothing exercises" passing trivially at
// StageRegression while this, the different claim, must still fail it.
func TestPIPE039a_ChangedLineCoverageFailsAChangedLineNoTestRuns(t *testing.T) {
	worktree, base := newAttributionFixture(t, pipe039aHeavilyTestedLibrary)
	writeAttributionFile(t, worktree, "lib.go",
		pipe039aHeavilyTestedLibrary["lib.go"]+
			"\nfunc New(value int) int { return value + 1 }\n", true)
	// lib_test.go is deliberately left untouched: no test anywhere in the
	// repository ever calls New.

	attribution := deriveChangeAttribution(t.Context(), worktree, base)
	if !attribution.Established {
		t.Fatal("attribution was not established")
	}
	if !attribution.Touches("lib.go", changedLineRange{Start: 1, End: 100}) {
		t.Fatal("fixture setup error: lib.go does not carry an attributed change")
	}

	// Confirm the suite itself still passes, so a reader cannot mistake
	// this for StageRegression's own claim: Heavy's pre-existing tests are
	// unaffected by an added, unreferenced function.
	regressionBase, err := CaptureBaseRevisionSuiteResult(
		t.Context(), worktree, base, directVerificationStageRunner)
	if err == nil {
		t.Logf("base capture at %s: build_failed=%v failing=%v",
			regressionBase.Revision, regressionBase.BuildFailed, regressionBase.Failing)
	}

	outcome := checkChangedLineCoverage(t.Context(), worktree, attribution)
	if outcome.Held {
		t.Fatal("a changed line with no covering test held, even though the " +
			"surrounding package's own pre-existing coverage is high")
	}
	if !strings.Contains(outcome.Detail, "lib.go") {
		t.Errorf("failure does not name the uncovered changed line: %q", outcome.Detail)
	}
}

// TestPIPE039a_ChangedLineCoverageReportsHonestlyWhenNothingChanged covers
// the zero-change case: attribution is established but empty, so there is
// nothing to measure coverage of. This must not silently hold or silently
// fail -- it reports the honest, distinct "nothing changed" outcome
// checkFunctionCoverage itself already establishes.
func TestPIPE039a_ChangedLineCoverageReportsHonestlyWhenNothingChanged(t *testing.T) {
	worktree, base := newAttributionFixture(t, pipe039aHeavilyTestedLibrary)
	attribution := deriveChangeAttribution(t.Context(), worktree, base)
	if !attribution.Established {
		t.Fatal("attribution was not established")
	}
	if attribution.ChangedLineCount() != 0 {
		t.Fatalf("fixture setup error: expected no changed lines, got %d",
			attribution.ChangedLineCount())
	}

	outcome := checkChangedLineCoverage(t.Context(), worktree, attribution)
	if !outcome.Skipped {
		t.Errorf("a run that changed nothing was not reported as an honest "+
			"skip: held=%v detail=%q", outcome.Held, outcome.Detail)
	}
}

// TestPIPE039a_ChangedLineCoverageDelegatesRatherThanRebuilds proves the
// reuse requirement directly: checkChangedLineCoverage's own verdict must
// agree, field for field but its own added evidence key, with
// checkFunctionCoverage's -- because it calls it, rather than a second
// implementation of the same measurement that could silently drift from it.
func TestPIPE039a_ChangedLineCoverageDelegatesRatherThanRebuilds(t *testing.T) {
	worktree, base := newAttributionFixture(t, pipe039aHeavilyTestedLibrary)
	writeAttributionFile(t, worktree, "lib.go",
		pipe039aHeavilyTestedLibrary["lib.go"]+
			"\nfunc New(value int) int { return value + 1 }\n", true)

	attribution := deriveChangeAttribution(t.Context(), worktree, base)
	if !attribution.Established {
		t.Fatal("attribution was not established")
	}

	direct := checkFunctionCoverage(t.Context(), worktree, attribution)
	delegated := checkChangedLineCoverage(t.Context(), worktree, attribution)

	if delegated.Held != direct.Held || delegated.Detail != direct.Detail {
		t.Fatalf("checkChangedLineCoverage disagrees with checkFunctionCoverage: "+
			"delegated held=%v detail=%q; direct held=%v detail=%q",
			delegated.Held, delegated.Detail, direct.Held, direct.Detail)
	}
	if delegated.Evidence["delegated_to"] == nil {
		t.Error("delegated outcome does not record what it delegated to")
	}
}
