package pipeline

import (
	"fmt"
	"slices"
	"strings"
)

// PreChangeSuiteResult is one whole-suite execution's outcome, captured at an
// exact revision (PIPE-119).
//
// This is the seam PIPE-136 has to fill on the base side: capturing exactly
// this value for the base revision, once, before a run's own work begins, is
// the entirety of what PIPE-136 has to produce for JudgePreChangeSuiteUnchanged
// to have something to compare against. Nothing in this file executes a
// suite, shells out, or reads a worktree -- this package states what the
// comparison means, not how either side is obtained. The candidate side is
// the same shape, captured the same way, at the run's own produced revision.
type PreChangeSuiteResult struct {
	// Revision is the exact commit this result was observed at. Two results
	// bound to the same revision cannot be meaningfully compared to each
	// other -- the whole claim is base versus candidate, not a result
	// compared with itself.
	Revision string
	// BuildFailed records the case a bare "did any test fail" reading
	// collapses: the suite never ran at all because it did not compile. A
	// build failure is not a test failure and is not silence -- it gets its
	// own field so a consumer cannot mistake "nothing failed because
	// nothing ran" for "everything passed".
	BuildFailed bool
	// Failing is the exact set of test identifiers (typically
	// "package.Test") that did not pass, when the suite built. It must be
	// empty when BuildFailed is true -- Validate rejects the alternative,
	// since a suite that never ran cannot also report which of its tests
	// failed.
	Failing []string
}

// Validate rejects a result that cannot have come from a real suite
// execution.
func (result PreChangeSuiteResult) Validate() error {
	if strings.TrimSpace(result.Revision) == "" {
		return fmt.Errorf("pre-change-suite result: revision is required")
	}
	if result.BuildFailed && len(result.Failing) > 0 {
		return fmt.Errorf("pre-change-suite result: a suite that failed to " +
			"build cannot also report which tests failed, because none ran")
	}
	return nil
}

// normalizedFailing returns Failing sorted and de-duplicated, so two results
// built from the same set in a different order or with an accidental repeat
// compare equal.
func (result PreChangeSuiteResult) normalizedFailing() []string {
	failing := slices.Clone(result.Failing)
	slices.Sort(failing)
	return slices.Compact(failing)
}

// SuiteBehaviourChangedError is the typed refusal PIPE-119 requires: a
// refactor or dependency change whose suite disagrees with itself between
// the base and candidate revision is refused by naming exactly what
// changed, not by a bare boolean.
//
// It is returned by JudgePreChangeSuiteUnchanged and satisfies the error
// interface, so a caller can either read it directly or use errors.As to
// recover the structured detail behind a wrapped error.
type SuiteBehaviourChangedError struct {
	BaseRevision, CandidateRevision       string
	BaseBuildFailed, CandidateBuildFailed bool
	// NewlyFailing are tests that passed (or did not exist as a failure) at
	// the base revision and fail at the candidate revision.
	NewlyFailing []string
	// NewlyPassing are tests that failed at the base revision and pass at
	// the candidate revision. A refactor is judged against the suite
	// PASSING UNCHANGED, not against the suite passing at least as well --
	// resolving a pre-existing failure is still a change in what the suite
	// says, and a rule that let it through silently would be a different,
	// weaker claim than the one FormPreChangeSuite states.
	NewlyPassing []string
}

func (err *SuiteBehaviourChangedError) Error() string {
	var parts []string
	if err.BaseBuildFailed != err.CandidateBuildFailed {
		parts = append(parts, fmt.Sprintf(
			"build status changed (base build failed=%t, candidate build failed=%t)",
			err.BaseBuildFailed, err.CandidateBuildFailed))
	}
	if len(err.NewlyFailing) > 0 {
		parts = append(parts, "newly failing: "+strings.Join(err.NewlyFailing, ", "))
	}
	if len(err.NewlyPassing) > 0 {
		parts = append(parts, "newly passing: "+strings.Join(err.NewlyPassing, ", "))
	}
	if len(parts) == 0 {
		parts = append(parts, "the suites disagree in a way this error could not name")
	}
	return fmt.Sprintf(
		"pre-change suite behaviour changed between %s and %s: %s",
		err.BaseRevision, err.CandidateRevision, strings.Join(parts, "; "))
}

// JudgePreChangeSuiteUnchanged is what a refactor and a dependency change --
// both meant to preserve behaviour -- are judged against (PIPE-119): the
// pre-change suite passing unchanged.
//
// "Passing unchanged" is stated exactly here rather than assumed: the set of
// tests failing at the candidate revision must equal the set failing at the
// base revision, and one side must not have failed to build while the other
// succeeded. Before this function existed, FormPreChangeSuite (declared in
// acceptance_forms.go) was a name in a capability table with no code behind
// it -- a class could be recorded as judged against the pre-change suite
// without anything stating what "judged against" means. This is that
// statement, and it is the only place that means it: a dependency bump uses
// this exact function, not a second implementation of the same idea, which
// is what "judged by the same rule" (PIPE-119) requires be true structurally
// rather than by two definitions happening to agree.
//
// It returns nil when the candidate's suite behaviour is unchanged from the
// base, and a *SuiteBehaviourChangedError otherwise, naming exactly what
// differs. It returns a plain error, never a *SuiteBehaviourChangedError,
// when the inputs themselves are not a valid comparison -- an unknown
// revision, or a result compared with itself -- since neither of those is a
// finding about the suite's behaviour.
func JudgePreChangeSuiteUnchanged(base, candidate PreChangeSuiteResult) error {
	if err := base.Validate(); err != nil {
		return fmt.Errorf("pre-change-suite oracle: base: %w", err)
	}
	if err := candidate.Validate(); err != nil {
		return fmt.Errorf("pre-change-suite oracle: candidate: %w", err)
	}
	if base.Revision == candidate.Revision {
		return fmt.Errorf("pre-change-suite oracle: base and candidate must " +
			"be distinct revisions; a result cannot be compared with itself")
	}

	baseFailing := base.normalizedFailing()
	candidateFailing := candidate.normalizedFailing()

	var newlyFailing, newlyPassing []string
	for _, name := range candidateFailing {
		if !slices.Contains(baseFailing, name) {
			newlyFailing = append(newlyFailing, name)
		}
	}
	for _, name := range baseFailing {
		if !slices.Contains(candidateFailing, name) {
			newlyPassing = append(newlyPassing, name)
		}
	}

	if base.BuildFailed == candidate.BuildFailed &&
		len(newlyFailing) == 0 && len(newlyPassing) == 0 {
		return nil
	}
	return &SuiteBehaviourChangedError{
		BaseRevision: base.Revision, CandidateRevision: candidate.Revision,
		BaseBuildFailed: base.BuildFailed, CandidateBuildFailed: candidate.BuildFailed,
		NewlyFailing: newlyFailing, NewlyPassing: newlyPassing,
	}
}
