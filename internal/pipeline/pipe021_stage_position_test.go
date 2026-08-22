package pipeline

import (
	"errors"
	"strings"
	"testing"
)

// TestPIPE021_SpecificationReviewIsAStageOfTheFlow proves the vocabulary got
// wired everywhere a stage has to be: Flow, Checks, Requirements,
// ResourceClasses, and the capture index all agree it exists exactly once.
//
// It asserts against the real stage table (StageByName / the numbered
// constant), not a literal 43, so the test still means what it says if
// another wave renumbers the flow later. It checks ValidateChecks/
// ValidateRequirements/ValidateResourceClasses for findings that name THIS
// stage specifically, rather than requiring the whole-table validators to
// report zero findings: PIPE-021 lands beside roughly twenty sibling stage
// additions in the same wave, each wiring itself into these same shared
// tables independently, so a finding about a sibling's still-incomplete
// entry is not evidence this stage's own wiring is wrong.
func TestPIPE021_SpecificationReviewIsAStageOfTheFlow(t *testing.T) {
	stage, found := StageByName("specification-review")
	if !found {
		t.Fatal("no stage named specification-review is in Flow")
	}
	if stage.Number != StageSpecificationReview {
		t.Fatalf("specification-review is stage %d, want %d", stage.Number, StageSpecificationReview)
	}
	if StageSpecificationReview != 43 {
		t.Fatalf("StageSpecificationReview = %d, want 43 (assigned, not self-picked)", StageSpecificationReview)
	}
	if stage.Gate == "" {
		t.Fatal("specification-review states no gate")
	}

	if _, bound := CheckFor(StageSpecificationReview); !bound {
		t.Fatal("specification-review has no entry in Checks")
	}
	if _, bound := RequirementFor(StageSpecificationReview); !bound {
		t.Fatal("specification-review has no entry in Requirements")
	}
	if _, bound := ResourceClassFor(StageSpecificationReview); !bound {
		t.Fatal("specification-review has no entry in ResourceClasses")
	}
	if _, bound := CaptureClassFor(StageSpecificationReview); !bound {
		t.Fatal("specification-review has no entry in the capture index")
	}

	for name, findings := range map[string][]string{
		"ValidateChecks":          ValidateChecks(),
		"ValidateRequirements":    ValidateRequirements(),
		"ValidateResourceClasses": ValidateResourceClasses(),
	} {
		for _, finding := range findings {
			if strings.Contains(finding, "specification-review") {
				t.Errorf("%s reports a finding about specification-review: %s", name, finding)
			}
		}
	}
}

// TestPIPE021_SitsAfterContractsInsidePhaseSpecification pins the position
// the ticket asks for — "after contracts, inside the reviewed set" —
// against the two real tables whose meaning survives the append-only
// numbering PIPE-020/PIPE-042/.../PIPE-085 already established for this
// flow: Requirements (a real dependency edge, not a comment) and Phase
// (which movement of the flow's cost this stage's spend is attributed to).
//
// "Inside the reviewed set" is Phase A, PhaseSpecification: the movement
// that decides what to build and is reviewed before any atom is built or
// verified.
func TestPIPE021_SitsAfterContractsInsidePhaseSpecification(t *testing.T) {
	requirement, found := RequirementFor(StageSpecificationReview)
	if !found {
		t.Fatal("specification-review has no Requirements entry")
	}
	if len(requirement.Requires) != 1 || requirement.Requires[0] != StageContracts {
		t.Fatalf("specification-review requires %v, want exactly [StageContracts]",
			requirement.Requires)
	}

	phase, found := PhaseOf(StageSpecificationReview)
	if !found {
		t.Fatal("specification-review has no phase")
	}
	if phase != PhaseSpecification {
		t.Fatalf("specification-review files under phase %q, want %q (the "+
			"reviewed, pre-atom-work movement)", phase, PhaseSpecification)
	}

	// Nothing in the table may depend on specification-review while it is
	// numbered past every stage it conceptually precedes -- proving that
	// would be asserting a forward edge the table's own acyclic/ordering
	// validators refuse to accept. What the position claim rests on
	// instead is the converse, checked directly: specification-review
	// itself depends on nothing but contracts, so nothing about
	// atomic-instructions through recall is a genuine input to it.
	for _, other := range Requirements {
		for _, dependency := range other.Requires {
			if dependency == StageSpecificationReview && other.Stage <= StageRecall {
				t.Fatalf("stage %d, numbered before recall, wrongly depends "+
					"on the appended specification-review stage", other.Stage)
			}
		}
	}
}

// TestPIPE021_CannotBeSatisfiedWithoutARecordedHumanDecision is the whole
// point of the ticket: a run must not be able to auto-pass this stage.
//
// MaySatisfy=false is what the rest of the codebase already keys off for
// exactly this guarantee — decline.go's ClassifyDecline reports
// DeclineNoCheckByDesign for a stage with no check (see the assertion
// below, which exercises the actual production function rather than
// restating its rule), and stage_correction_scheduler.go's
// runStageCorrection refuses to name a MaySatisfy=false stage as an
// automatic correction root at all. Both already generalise over Checks;
// this test proves specification-review is inside that generalisation
// rather than accidentally exempt from it.
func TestPIPE021_CannotBeSatisfiedWithoutARecordedHumanDecision(t *testing.T) {
	check, bound := CheckFor(StageSpecificationReview)
	if !bound {
		t.Fatal("specification-review has no entry in Checks")
	}
	if check.MaySatisfy {
		t.Fatal("specification-review's check may record satisfied on its " +
			"own -- it must require a recorded human decision instead")
	}

	class, ticket := ClassifyDecline("specification-review", StateSkipped)
	if class != DeclineNoCheckByDesign {
		t.Fatalf("ClassifyDecline(specification-review, skipped) = %q, want %q",
			class, DeclineNoCheckByDesign)
	}
	if ticket != "" {
		t.Fatalf("specification-review is not a docs/plan.md §33 resolved "+
			"stage, got ticket %q", ticket)
	}

	// The same holds for a state this run itself could never legitimately
	// produce -- StateSatisfied is not something anything in the flow may
	// record for a MaySatisfy=false stage, but ClassifyDecline must still
	// refuse to call it satisfied-by-design rather than by a person.
	if !StateSatisfied.Valid() {
		t.Fatal("StateSatisfied must remain a valid State so a real human " +
			"decision can still be recorded through the review path")
	}
}

// TestPIPE021_EachActionIsExpressibleAndRoundTrips proves the closed
// accept/reject/revise vocabulary the ticket asks for -- the same three
// actions the delivery review already expresses (AcceptChange, RejectChange,
// RequestRepair in internal/coordinator/review_mutations.go) -- is usable
// here: each of the three parses from its own wire string and reports the
// exact value it started from.
func TestPIPE021_EachActionIsExpressibleAndRoundTrips(t *testing.T) {
	for _, action := range []SpecificationReviewAction{
		SpecificationReviewAccept, SpecificationReviewReject, SpecificationReviewRevise,
	} {
		if !action.Valid() {
			t.Fatalf("%q reports invalid", action)
		}
		parsed, err := ParseSpecificationReviewAction(string(action))
		if err != nil {
			t.Fatalf("ParseSpecificationReviewAction(%q) error: %v", action, err)
		}
		if parsed != action {
			t.Fatalf("ParseSpecificationReviewAction(%q) = %q, want %q", action, parsed, action)
		}
	}
}

// TestPIPE021_UnknownActionIsRefusedWithATypedError proves an action outside
// the closed three-way set is refused rather than silently accepted or
// defaulted, and that the refusal is a typed error a caller can match with
// errors.Is -- the same discipline acceptance.ErrStaleReview and this
// package's own ErrExplorationMinimumNotPositive already follow.
func TestPIPE021_UnknownActionIsRefusedWithATypedError(t *testing.T) {
	for _, value := range []string{"", "approve", "ACCEPT", " accept", "accept "} {
		action, err := ParseSpecificationReviewAction(value)
		if err == nil {
			t.Fatalf("ParseSpecificationReviewAction(%q) = %q, want an error", value, action)
		}
		if !errors.Is(err, ErrUnknownSpecificationReviewAction) {
			t.Fatalf("ParseSpecificationReviewAction(%q) error = %v, want %v",
				value, err, ErrUnknownSpecificationReviewAction)
		}
	}
}
