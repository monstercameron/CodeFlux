package pipeline

import (
	"strings"
	"testing"
)

// TestPIPE085_DifficultyRatingIsAStageOfTheFlow proves the vocabulary got
// wired everywhere a stage has to be: Flow, Checks, Requirements,
// ResourceClasses, and the capture index all agree it exists exactly once,
// which is what ValidateChecks/ValidateRequirements/ValidateResourceClasses
// (already exercised against the real tables elsewhere) would otherwise
// silently pass by never being asked about this stage at all.
func TestPIPE085_DifficultyRatingIsAStageOfTheFlow(t *testing.T) {
	stage, found := StageByName("difficulty-rating")
	if !found {
		t.Fatal("no stage named difficulty-rating is in Flow")
	}
	if stage.Number != StageDifficultyRating {
		t.Fatalf("difficulty-rating is stage %d, want %d", stage.Number, StageDifficultyRating)
	}
	if stage.Gate == "" {
		t.Fatal("difficulty-rating states no gate")
	}

	if _, bound := CheckFor(StageDifficultyRating); !bound {
		t.Fatal("difficulty-rating has no entry in Checks")
	}
	if _, bound := RequirementFor(StageDifficultyRating); !bound {
		t.Fatal("difficulty-rating has no entry in Requirements")
	}
	if _, bound := ResourceClassFor(StageDifficultyRating); !bound {
		t.Fatal("difficulty-rating has no entry in ResourceClasses")
	}
	if _, bound := CaptureClassFor(StageDifficultyRating); !bound {
		t.Fatal("difficulty-rating has no entry in the capture index")
	}

	if findings := ValidateChecks(); len(findings) > 0 {
		t.Fatalf("ValidateChecks findings: %v", findings)
	}
	if findings := ValidateRequirements(); len(findings) > 0 {
		t.Fatalf("ValidateRequirements findings: %v", findings)
	}
	if findings := ValidateResourceClasses(); len(findings) > 0 {
		t.Fatalf("ValidateResourceClasses findings: %v", findings)
	}
}

// TestPIPE085_SitsAfterContractsInsidePhaseSpecification pins the position
// the ticket asks for — "after contracts and inside the reviewed set" —
// against the two real tables whose meaning survives the append-only
// numbering PIPE-020/PIPE-042/PIPE-048/PIPE-049 already established for
// this flow: Requirements (a real dependency edge, not a comment) and Phase
// (which movement of the flow's cost this stage's spend is attributed to).
//
// "Inside the reviewed set" is Phase A, PhaseSpecification: the movement
// that decides what to build and is reviewed before any atom is built or
// verified. A stage numbered 42 cannot be made a forward dependency of an
// earlier stage under this table's own rule (no requirement may point at a
// stage numbered the same or later — see
// validateRequirementsDoNotPointForward), so "after contracts" is proved the
// only way an appended stage's real position can be: a dependency ON
// StageContracts, and nothing depending on THIS stage, exactly the shape
// StageAcceptanceOracle's own Requirements entry documents for the same
// reason.
func TestPIPE085_SitsAfterContractsInsidePhaseSpecification(t *testing.T) {
	requirement, found := RequirementFor(StageDifficultyRating)
	if !found {
		t.Fatal("difficulty-rating has no Requirements entry")
	}
	if len(requirement.Requires) != 1 || requirement.Requires[0] != StageContracts {
		t.Fatalf("difficulty-rating requires %v, want exactly [StageContracts]",
			requirement.Requires)
	}

	phase, found := PhaseOf(StageDifficultyRating)
	if !found {
		t.Fatal("difficulty-rating has no phase")
	}
	if phase != PhaseSpecification {
		t.Fatalf("difficulty-rating files under phase %q, want %q (the "+
			"reviewed, pre-atom-work movement)", phase, PhaseSpecification)
	}

	// Nothing in the table may depend on difficulty-rating while it is
	// numbered past every stage it conceptually precedes — proving that
	// would be asserting a forward edge the table's own acyclic/ordering
	// validators refuse to accept. What the position claim rests on
	// instead is the converse, checked directly: difficulty-rating itself
	// depends on nothing but contracts, so nothing about atomic-instructions
	// through recall is a genuine input to it.
	for _, other := range Requirements {
		for _, dependency := range other.Requires {
			if dependency == StageDifficultyRating && other.Stage <= StageRecall {
				t.Fatalf("stage %d, numbered before recall, wrongly depends "+
					"on the appended difficulty-rating stage", other.Stage)
			}
		}
	}
}

// TestPIPE085_GateNamesTheClosedSetAndRefusesFeltSense pins the wording the
// ledger's evidence-bundle stage (35) reads verbatim: the gate has to say
// what stage 8 actually checks, not merely that something was checked.
func TestPIPE085_GateNamesTheClosedSetAndRefusesFeltSense(t *testing.T) {
	stage, found := StageByName("difficulty-rating")
	if !found {
		t.Fatal("no stage named difficulty-rating is in Flow")
	}
	for _, want := range []string{"tier", "contract"} {
		if !strings.Contains(stage.Gate, want) {
			t.Errorf("difficulty-rating's gate does not mention %q: %q", want, stage.Gate)
		}
	}
}

// TestPIPE085_DoesNotBreakTheGaplessTotalOrder is a narrower re-statement of
// TestTheFlowIsOrderedGaplessAndUniquelyNamed's own property, scoped to the
// tail of the flow, so a failure here points straight at an ordering or
// gap defect rather than requiring a reader to diff the whole flow.
//
// The expected last entry is derived from Flow itself — the stage carrying
// the highest Number — rather than pinned to "difficulty-rating" by name.
// difficulty-rating (42) was the highest-numbered stage when PIPE-085 wrote
// this test; every later PIPE ticket that appends a stage past it (up to
// independent-review at 65, at last count) legitimately moves that title,
// and hardcoding the name is exactly the kind of snapshot that goes stale
// on every such append without the total order actually breaking.
func TestPIPE085_DoesNotBreakTheGaplessTotalOrder(t *testing.T) {
	last := Flow[len(Flow)-1]

	highest := Flow[0]
	for _, stage := range Flow {
		if stage.Number > highest.Number {
			highest = stage
		}
	}
	if last.Name != highest.Name {
		t.Fatalf("the flow's last entry is %q, want %q (the highest-numbered "+
			"stage in Flow — the total order is not sorted by Number)",
			last.Name, highest.Name)
	}
	if last.Number != Number(len(Flow)) {
		t.Fatalf("%s sits at position %d but is numbered %d",
			last.Name, len(Flow), last.Number)
	}
}
