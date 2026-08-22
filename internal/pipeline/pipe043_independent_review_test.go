package pipeline

import (
	"errors"
	"strings"
	"testing"
)

// TestPIPE043_StageIsSixtyFive proves stage 65 is exactly what this ticket
// was assigned, against the real Flow table rather than a local fixture.
func TestPIPE043_StageIsSixtyFive(t *testing.T) {
	if StageIndependentReview != 65 {
		t.Fatalf("StageIndependentReview = %d, want 65", StageIndependentReview)
	}
	stage, found := StageByNumber(65)
	if !found {
		t.Fatal("stage 65 has no entry in Flow")
	}
	if stage.Name != "independent-review" {
		t.Fatalf("stage 65's name = %q, want %q", stage.Name, "independent-review")
	}
	if stage.Gate == "" {
		t.Fatal("stage 65 declares no gate")
	}
}

// TestPIPE043_ReviewerWithAuthorDerivedLineageIsRefused is the discrimination
// proof for requirement 1: a review whose lineage is the author's own is
// REFUSED, before any round even runs.
func TestPIPE043_ReviewerWithAuthorDerivedLineageIsRefused(t *testing.T) {
	calls := 0
	reviewer := IndependentReviewer{
		Lineage: IndependentReviewLineageAuthorDerived,
		Basis:   IndependentReviewBasisSpecification,
	}
	_, err := RunIndependentReviewRounds(reviewer, func(round int) (IndependentReviewRoundResult, error) {
		calls++
		return IndependentReviewRoundResult{StillOpen: 0}, nil
	})
	if !errors.Is(err, ErrIndependentReviewLineageNotIndependent) {
		t.Fatalf("err = %v, want ErrIndependentReviewLineageNotIndependent", err)
	}
	if calls != 0 {
		t.Fatalf("round function was called %d times; an author-derived "+
			"lineage must be refused before any round runs", calls)
	}
}

// TestPIPE043_ReviewerWorkingFromImplementationIsRefused proves requirement
// 1's companion claim: a review working from the implementation rather than
// the specification is DISTINGUISHABLE from a lineage refusal -- it fails
// with a different, named error, not the same one repurposed.
func TestPIPE043_ReviewerWorkingFromImplementationIsRefused(t *testing.T) {
	calls := 0
	reviewer := IndependentReviewer{
		Lineage: IndependentReviewLineageIndependentCritic,
		Basis:   IndependentReviewBasisImplementation,
	}
	_, err := RunIndependentReviewRounds(reviewer, func(round int) (IndependentReviewRoundResult, error) {
		calls++
		return IndependentReviewRoundResult{StillOpen: 0}, nil
	})
	if !errors.Is(err, ErrIndependentReviewNotFromSpecification) {
		t.Fatalf("err = %v, want ErrIndependentReviewNotFromSpecification", err)
	}
	if errors.Is(err, ErrIndependentReviewLineageNotIndependent) {
		t.Fatal("a basis refusal must not also read as a lineage refusal; " +
			"the two are distinguishable failures naming different problems")
	}
	if calls != 0 {
		t.Fatalf("round function was called %d times; an implementation-basis "+
			"review must be refused before any round runs", calls)
	}
}

// TestPIPE043_IndependentReviewFromSpecificationIsAccepted is the positive
// discrimination case: a reviewer with independent lineage, working from the
// specification, whose rounds resolve every finding, is accepted and stops
// with IndependentReviewStopAllResolved.
func TestPIPE043_IndependentReviewFromSpecificationIsAccepted(t *testing.T) {
	reviewer := IndependentReviewer{
		Lineage: IndependentReviewLineageIndependentCritic,
		Basis:   IndependentReviewBasisSpecification,
	}
	stillOpen := []int{3, 1, 0}
	result, err := RunIndependentReviewRounds(reviewer, func(round int) (IndependentReviewRoundResult, error) {
		if round < 1 || round > len(stillOpen) {
			t.Fatalf("round %d out of range", round)
		}
		return IndependentReviewRoundResult{StillOpen: stillOpen[round-1]}, nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Stop != IndependentReviewStopAllResolved {
		t.Fatalf("stop reason = %q, want %q", result.Stop, IndependentReviewStopAllResolved)
	}
	if len(result.Rounds) != 3 {
		t.Fatalf("ran %d rounds, want 3", len(result.Rounds))
	}
}

// TestPIPE043_RoundResolvingNothingTerminates is requirement 2's
// discrimination proof: a round that resolves nothing (the open count does
// not shrink) terminates immediately with a stated reason, rather than
// looping forever or being silently swallowed.
func TestPIPE043_RoundResolvingNothingTerminates(t *testing.T) {
	tests := []struct {
		name      string
		stillOpen []int
	}{
		{"flat: the count does not move", []int{5, 5}},
		{"regressing: the count grows", []int{5, 7}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			reviewer := IndependentReviewer{
				Lineage: IndependentReviewLineageIndependentCritic,
				Basis:   IndependentReviewBasisSpecification,
			}
			calls := 0
			result, err := RunIndependentReviewRounds(reviewer, func(round int) (IndependentReviewRoundResult, error) {
				calls++
				if round > len(test.stillOpen) {
					t.Fatalf("round loop ran a %d-th round after no-progress "+
						"should have stopped it at round %d", round, len(test.stillOpen))
				}
				return IndependentReviewRoundResult{StillOpen: test.stillOpen[round-1]}, nil
			})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if result.Stop != IndependentReviewStopNoProgress {
				t.Fatalf("stop reason = %q, want %q", result.Stop, IndependentReviewStopNoProgress)
			}
			if calls != len(test.stillOpen) {
				t.Fatalf("round function called %d times, want exactly %d "+
					"(the loop must stop the moment a round makes no progress, "+
					"not run an extra round after)", calls, len(test.stillOpen))
			}
		})
	}
}

// TestPIPE043_NoFixedRoundCap is requirement 2's other half: the round loop
// is bounded by progress, not by a fixed count. Thirty rounds, each shrinking
// the open count by exactly one, must all run -- proving there is no hidden
// limit of, say, three or five rounds baked into the loop.
func TestPIPE043_NoFixedRoundCap(t *testing.T) {
	const totalRounds = 30
	reviewer := IndependentReviewer{
		Lineage: IndependentReviewLineageIndependentCritic,
		Basis:   IndependentReviewBasisSpecification,
	}
	result, err := RunIndependentReviewRounds(reviewer, func(round int) (IndependentReviewRoundResult, error) {
		return IndependentReviewRoundResult{StillOpen: totalRounds - round}, nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Stop != IndependentReviewStopAllResolved {
		t.Fatalf("stop reason = %q, want %q", result.Stop, IndependentReviewStopAllResolved)
	}
	if len(result.Rounds) != totalRounds {
		t.Fatalf("ran %d rounds, want all %d -- a round loop that stopped "+
			"earlier while still making progress every round has a hidden "+
			"cap PIPE-043 forbids", len(result.Rounds), totalRounds)
	}
}

// TestPIPE043_RoundErrorPropagates proves a round function's own error is
// not swallowed, and that the rounds already run are still reported.
func TestPIPE043_RoundErrorPropagates(t *testing.T) {
	reviewer := IndependentReviewer{
		Lineage: IndependentReviewLineageIndependentCritic,
		Basis:   IndependentReviewBasisSpecification,
	}
	sentinel := errors.New("review round two exploded")
	result, err := RunIndependentReviewRounds(reviewer, func(round int) (IndependentReviewRoundResult, error) {
		if round == 1 {
			return IndependentReviewRoundResult{StillOpen: 4}, nil
		}
		return IndependentReviewRoundResult{}, sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("err = %v, want it to wrap %v", err, sentinel)
	}
	if len(result.Rounds) != 1 {
		t.Fatalf("Rounds has %d entries, want 1 (only the round that succeeded)",
			len(result.Rounds))
	}
}

// TestPIPE043_WiringIsDeclaredForStageSixtyFive scopes its assertions to
// findings naming independent-review / stage 65 rather than asserting whole-
// repo validity, per the fan-out packet's own guidance: siblings' concurrent,
// half-landed stages make the unfiltered validators transiently red.
func TestPIPE043_WiringIsDeclaredForStageSixtyFive(t *testing.T) {
	assertNoFindingAboutStage65 := func(t *testing.T, label string, findings []string) {
		t.Helper()
		for _, finding := range findings {
			if strings.Contains(finding, "independent-review") ||
				strings.Contains(finding, "stage 65") {
				t.Errorf("%s reported a finding about stage 65: %s", label, finding)
			}
		}
	}
	assertNoFindingAboutStage65(t, "ValidateChecks", ValidateChecks())
	assertNoFindingAboutStage65(t, "ValidateRequirements", ValidateRequirements())
	assertNoFindingAboutStage65(t, "ValidateResourceClasses", ValidateResourceClasses())
	assertNoFindingAboutStage65(t, "ValidateDescriptors", ValidateDescriptors())

	check, found := CheckFor(StageIndependentReview)
	if !found {
		t.Fatal("stage 65 has no Checks entry")
	}
	if check.Performer == "" {
		t.Fatal("stage 65's Checks entry names no performer")
	}
	if !check.MaySatisfy {
		t.Fatal("stage 65's MaySatisfy is false; a stage §22 requires " +
			"unconditionally must be allowed to record satisfied")
	}

	requirement, found := RequirementFor(StageIndependentReview)
	if !found {
		t.Fatal("stage 65 has no Requirements entry")
	}
	if len(requirement.Requires) == 0 {
		t.Fatal("stage 65 declares no requirements; it needs at least the " +
			"specification and the diff to review")
	}

	class, found := ResourceClassFor(StageIndependentReview)
	if !found {
		t.Fatal("stage 65 has no ResourceClasses entry")
	}
	if !class.Valid() {
		t.Fatalf("stage 65's resource class %q is not one of the four declared classes", class)
	}

	phase, found := PhaseOf(StageIndependentReview)
	if !found {
		t.Fatal("stage 65 is not attributed to any phase")
	}
	if phase != PhaseVerification {
		t.Fatalf("stage 65's phase = %q, want %q", phase, PhaseVerification)
	}

	captureClass, found := CaptureClassFor(StageIndependentReview)
	if !found {
		t.Fatal("stage 65 has no CaptureIndex entry")
	}
	if captureClass != CaptureNegative {
		t.Fatalf("stage 65's capture class = %q, want %q", captureClass, CaptureNegative)
	}

	descriptor, found := DescriptorFor(StageIndependentReview)
	if !found {
		t.Fatal("stage 65 has no Descriptors entry")
	}
	if descriptor.CachePolicy != CacheVolatileFinalOnly {
		t.Fatalf("stage 65's cache policy = %q, want %q (the round loop's "+
			"progress depends on durable review-pass history across "+
			"attempts, not merely the produced tree's bytes)",
			descriptor.CachePolicy, CacheVolatileFinalOnly)
	}
}
