package pipeline

import (
	"errors"
	"slices"
	"testing"
)

// TestPIPE119_RefactorWhosePreChangeSuiteStillPassesUnchangedIsAccepted is
// the plain happy path the acceptance-forms rationale claims: a refactor
// that leaves an entirely green suite entirely green is accepted, with no
// error at all.
func TestPIPE119_RefactorWhosePreChangeSuiteStillPassesUnchangedIsAccepted(t *testing.T) {
	base := PreChangeSuiteResult{Revision: "base-sha"}
	candidate := PreChangeSuiteResult{Revision: "candidate-sha"}
	if err := JudgePreChangeSuiteUnchanged(base, candidate); err != nil {
		t.Fatalf("a suite that passed before and passes after was refused: %v", err)
	}
}

// TestPIPE119_ARefactorThatChangesSuiteBehaviourIsRefusedWithATypedError is
// the case the oracle exists for: a refactor that introduces a failure the
// base revision did not have.
func TestPIPE119_ARefactorThatChangesSuiteBehaviourIsRefusedWithATypedError(t *testing.T) {
	base := PreChangeSuiteResult{Revision: "base-sha"}
	candidate := PreChangeSuiteResult{
		Revision: "candidate-sha", Failing: []string{"pkg.TestWidget"},
	}
	err := JudgePreChangeSuiteUnchanged(base, candidate)
	if err == nil {
		t.Fatal("a refactor that broke a previously-passing test was accepted")
	}
	var changed *SuiteBehaviourChangedError
	if !errors.As(err, &changed) {
		t.Fatalf("error is not a *SuiteBehaviourChangedError: %T: %v", err, err)
	}
	if !slices.Contains(changed.NewlyFailing, "pkg.TestWidget") {
		t.Errorf("the typed error does not name what changed: %+v", changed)
	}
	if len(changed.NewlyPassing) != 0 {
		t.Errorf("nothing newly passed in this fixture: %+v", changed)
	}
}

// TestPIPE119_ADependencyBumpIsJudgedByTheSameRule proves the "same rule"
// half of the ticket structurally: a dependency-bump scenario calls the
// identical function a refactor calls, not a second implementation that
// happens to agree with it.
func TestPIPE119_ADependencyBumpIsJudgedByTheSameRule(t *testing.T) {
	t.Run("preserves behaviour: accepted", func(t *testing.T) {
		base := PreChangeSuiteResult{
			Revision: "before-bump", Failing: []string{"vendor_test.TestLegacyQuirk"},
		}
		candidate := PreChangeSuiteResult{
			Revision: "after-bump", Failing: []string{"vendor_test.TestLegacyQuirk"},
		}
		if err := JudgePreChangeSuiteUnchanged(base, candidate); err != nil {
			t.Fatalf("a dependency bump that reproduced the exact pre-existing "+
				"failure set was refused: %v", err)
		}
	})

	t.Run("changes behaviour: refused with a typed error", func(t *testing.T) {
		base := PreChangeSuiteResult{Revision: "before-bump"}
		candidate := PreChangeSuiteResult{
			Revision: "after-bump", Failing: []string{"jsonlib_test.TestRoundTrip"},
		}
		err := JudgePreChangeSuiteUnchanged(base, candidate)
		var changed *SuiteBehaviourChangedError
		if !errors.As(err, &changed) {
			t.Fatalf("a dependency bump that broke a test was not refused with "+
				"a typed error: %v", err)
		}
		if !slices.Contains(changed.NewlyFailing, "jsonlib_test.TestRoundTrip") {
			t.Errorf("the typed error does not name the newly-failing test: %+v", changed)
		}
	})
}

// TestPIPE119_AResolvedPreExistingFailureIsAlsoRefused is the adversarial
// case: the rule is "passing unchanged," not "passing at least as well." A
// refactor that happens to fix an unrelated pre-existing failure has still
// changed what the suite says, and silently accepting that would be a
// weaker, different claim than the one FormPreChangeSuite's doc comment
// states.
func TestPIPE119_AResolvedPreExistingFailureIsAlsoRefused(t *testing.T) {
	base := PreChangeSuiteResult{Revision: "base-sha", Failing: []string{"pkg.TestFlaky"}}
	candidate := PreChangeSuiteResult{Revision: "candidate-sha"}
	err := JudgePreChangeSuiteUnchanged(base, candidate)
	var changed *SuiteBehaviourChangedError
	if !errors.As(err, &changed) {
		t.Fatalf("a suite whose failing set shrank was accepted rather than "+
			"refused: %v", err)
	}
	if !slices.Contains(changed.NewlyPassing, "pkg.TestFlaky") {
		t.Errorf("the typed error does not name what newly passed: %+v", changed)
	}
}

// TestPIPE119_ABuildFailureAsymmetryIsRefusedAndNamed covers the case a bare
// pass/fail boolean would misreport: the suite did not fail a test, it never
// ran at all, on one side only.
func TestPIPE119_ABuildFailureAsymmetryIsRefusedAndNamed(t *testing.T) {
	t.Run("base built, candidate did not", func(t *testing.T) {
		base := PreChangeSuiteResult{Revision: "base-sha"}
		candidate := PreChangeSuiteResult{Revision: "candidate-sha", BuildFailed: true}
		var changed *SuiteBehaviourChangedError
		if !errors.As(JudgePreChangeSuiteUnchanged(base, candidate), &changed) {
			t.Fatal("a candidate that stopped building was accepted")
		}
		if !changed.CandidateBuildFailed || changed.BaseBuildFailed {
			t.Errorf("the typed error does not name which side stopped building: %+v", changed)
		}
	})

	t.Run("both sides fail to build the same way: accepted", func(t *testing.T) {
		base := PreChangeSuiteResult{Revision: "base-sha", BuildFailed: true}
		candidate := PreChangeSuiteResult{Revision: "candidate-sha", BuildFailed: true}
		if err := JudgePreChangeSuiteUnchanged(base, candidate); err != nil {
			t.Fatalf("a pre-existing build failure reproduced unchanged was refused: %v", err)
		}
	})
}

// TestPIPE119_ComparingARevisionWithItselfIsRejected is a boundary case: the
// oracle's whole claim is base-versus-candidate, so a base and candidate
// bound to the same revision string is not a comparison this function can
// make, and it must say so rather than silently returning nil.
func TestPIPE119_ComparingARevisionWithItselfIsRejected(t *testing.T) {
	same := PreChangeSuiteResult{Revision: "only-one-sha"}
	err := JudgePreChangeSuiteUnchanged(same, same)
	if err == nil {
		t.Fatal("comparing a revision with itself was accepted")
	}
	var changed *SuiteBehaviourChangedError
	if errors.As(err, &changed) {
		t.Error("a same-revision comparison is a malformed input, not a " +
			"finding about behaviour, and must not read as one")
	}
}

// TestPIPE119_AResultThatNamesFailuresWhileClaimingBuildFailedIsInvalid pins
// the internal consistency Validate enforces: a suite that never ran cannot
// also report which of its tests failed, since none of them ran either.
func TestPIPE119_AResultThatNamesFailuresWhileClaimingBuildFailedIsInvalid(t *testing.T) {
	malformed := PreChangeSuiteResult{
		Revision: "sha", BuildFailed: true, Failing: []string{"pkg.TestX"},
	}
	if err := malformed.Validate(); err == nil {
		t.Fatal("a build-failed result carrying named failing tests validated")
	}
	if err := JudgePreChangeSuiteUnchanged(malformed, PreChangeSuiteResult{Revision: "other"}); err == nil {
		t.Fatal("the oracle accepted a malformed base result")
	}
}

// TestPIPE119_DuplicateAndUnorderedFailingTestsCompareEqual proves the
// comparison is over the set of failing tests, not over the exact slice a
// caller happened to build: order and accidental repeats must not read as a
// change.
func TestPIPE119_DuplicateAndUnorderedFailingTestsCompareEqual(t *testing.T) {
	base := PreChangeSuiteResult{
		Revision: "base-sha",
		Failing:  []string{"pkg.TestB", "pkg.TestA", "pkg.TestA"},
	}
	candidate := PreChangeSuiteResult{
		Revision: "candidate-sha",
		Failing:  []string{"pkg.TestA", "pkg.TestB"},
	}
	if err := JudgePreChangeSuiteUnchanged(base, candidate); err != nil {
		t.Fatalf("a reordered, de-duplicated identical failing set was refused: %v", err)
	}
}
