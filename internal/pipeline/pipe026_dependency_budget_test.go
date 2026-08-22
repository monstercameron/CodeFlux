package pipeline

import (
	"errors"
	"strings"
	"testing"
)

// TestPIPE026_DependencyBudgetIsAStageOfTheFlow proves the vocabulary got
// wired everywhere a stage has to be: Flow, Checks, Requirements,
// ResourceClasses, and the capture index all agree it exists exactly once —
// the same shape TestPIPE085_DifficultyRatingIsAStageOfTheFlow already
// proves for its own sibling stage.
func TestPIPE026_DependencyBudgetIsAStageOfTheFlow(t *testing.T) {
	stage, found := StageByName("dependency-budget")
	if !found {
		t.Fatal("no stage named dependency-budget is in Flow")
	}
	if stage.Number != StageDependencyBudget {
		t.Fatalf("dependency-budget is stage %d, want %d", stage.Number, StageDependencyBudget)
	}
	if stage.Number != 48 {
		t.Fatalf("dependency-budget is stage %d, want exactly 48 as assigned", stage.Number)
	}
	if stage.Gate == "" {
		t.Fatal("dependency-budget states no gate")
	}

	if _, bound := CheckFor(StageDependencyBudget); !bound {
		t.Fatal("dependency-budget has no entry in Checks")
	}
	if _, bound := RequirementFor(StageDependencyBudget); !bound {
		t.Fatal("dependency-budget has no entry in Requirements")
	}
	if _, bound := ResourceClassFor(StageDependencyBudget); !bound {
		t.Fatal("dependency-budget has no entry in ResourceClasses")
	}
	if _, bound := CaptureClassFor(StageDependencyBudget); !bound {
		t.Fatal("dependency-budget has no entry in the capture index")
	}

	// Filtered to findings that name this ticket's own stage rather than
	// asserting the whole-repository validators are clean outright: eighteen
	// sibling tickets are appending their own stages to these same tables in
	// the same wave, and a sibling's still-incomplete stage (for example one
	// present in Flow before its own Checks row lands) must not make this
	// ticket's own test red for a gap that is not this ticket's to fix.
	mentionsThisStage := func(findings []string) []string {
		var relevant []string
		for _, finding := range findings {
			if strings.Contains(finding, "dependency-budget") || strings.Contains(finding, "stage 48") {
				relevant = append(relevant, finding)
			}
		}
		return relevant
	}
	if findings := mentionsThisStage(ValidateChecks()); len(findings) > 0 {
		t.Fatalf("ValidateChecks findings for dependency-budget: %v", findings)
	}
	if findings := mentionsThisStage(ValidateRequirements()); len(findings) > 0 {
		t.Fatalf("ValidateRequirements findings for dependency-budget: %v", findings)
	}
	if findings := mentionsThisStage(ValidateResourceClasses()); len(findings) > 0 {
		t.Fatalf("ValidateResourceClasses findings for dependency-budget: %v", findings)
	}
}

// TestPIPE026_SitsInSpecificationRequiringOnlyContracts pins the position
// the ticket asks for against the two tables whose meaning survives the
// append-only numbering this flow uses: Requirements (a real dependency
// edge) and Phase (which movement of the flow's cost this stage's spend is
// attributed to) — the same two TestPIPE085_SitsAfterContractsInsidePhase
// Specification checks for its sibling stage.
func TestPIPE026_SitsInSpecificationRequiringOnlyContracts(t *testing.T) {
	requirement, found := RequirementFor(StageDependencyBudget)
	if !found {
		t.Fatal("dependency-budget has no Requirements entry")
	}
	if len(requirement.Requires) != 1 || requirement.Requires[0] != StageContracts {
		t.Fatalf("dependency-budget requires %v, want exactly [StageContracts]",
			requirement.Requires)
	}

	phase, found := PhaseOf(StageDependencyBudget)
	if !found {
		t.Fatal("dependency-budget has no phase")
	}
	if phase != PhaseSpecification {
		t.Fatalf("dependency-budget files under phase %q, want %q",
			phase, PhaseSpecification)
	}

	for _, other := range Requirements {
		for _, dependency := range other.Requires {
			if dependency == StageDependencyBudget && other.Stage <= StageRecall {
				t.Fatalf("stage %d, numbered before recall, wrongly depends "+
					"on the appended dependency-budget stage", other.Stage)
			}
		}
	}
}

// TestPIPE026_GateNamesThreeDistinctFacts pins the wording a reader of the
// ledger has to see: admitted, pinned, and justified are three separate
// claims, not one collapsed boolean, and the gate has to say so.
func TestPIPE026_GateNamesThreeDistinctFacts(t *testing.T) {
	stage, found := StageByName("dependency-budget")
	if !found {
		t.Fatal("no stage named dependency-budget is in Flow")
	}
	for _, want := range []string{"pinned", "justified", "empty budget"} {
		if !strings.Contains(stage.Gate, want) {
			t.Errorf("dependency-budget's gate does not mention %q: %q", want, stage.Gate)
		}
	}
}

// TestPIPE026_ThreeFactsRoundTripIndependently proves the three facts —
// admitted, pinned, justified — are carried through NewDependencyBudget
// without being collapsed into each other: an entry that is admitted,
// pinned, and justified comes back with all three values exactly as given,
// including a pin that is admitted-but-unpinned-looking data preserved
// verbatim (this entry happens to be pinned, but the fields are read back
// independently rather than derived from one another).
func TestPIPE026_ThreeFactsRoundTripIndependently(t *testing.T) {
	entries := []DependencyBudgetEntry{
		{
			Name:     "golang.org/x/sync",
			Admitted: true,
			Pin: DependencyPin{
				Version:   "v0.9.0",
				Mechanism: "go.sum",
			},
			Justification: "the repository-wide singleflight coalescing this " +
				"package provides would require reimplementing a correct " +
				"generic wait/broadcast primitive from sync.Cond by hand",
		},
		{
			Name:     "example.com/refused-experiment",
			Admitted: false,
			// Deliberately no pin and no justification: a refused
			// dependency needs neither, and NewDependencyBudget must not
			// require them of an entry it never admitted.
		},
	}

	budget, err := NewDependencyBudget(entries)
	if err != nil {
		t.Fatalf("NewDependencyBudget: unexpected error: %v", err)
	}

	got := budget.Entries()
	if len(got) != 2 {
		t.Fatalf("Entries() returned %d entries, want 2", len(got))
	}

	first := got[0]
	if !first.Admitted {
		t.Error("first entry's Admitted fact was lost in the round trip")
	}
	if first.Pin.Version != "v0.9.0" || first.Pin.Mechanism != "go.sum" {
		t.Errorf("first entry's Pin fact was not carried through unchanged: %+v", first.Pin)
	}
	if !first.Pin.Pinned() {
		t.Error("first entry's pin should report Pinned() true")
	}
	if first.Justification == "" {
		t.Error("first entry's Justification fact was lost in the round trip")
	}

	second := got[1]
	if second.Admitted {
		t.Error("second entry's Admitted fact was flipped in the round trip")
	}
	if second.Pin.Pinned() {
		t.Error("second entry, never admitted, should not read back as pinned")
	}
	if second.Justification != "" {
		t.Error("second entry, never admitted, should not read back justified")
	}

	if budget.Empty() {
		t.Error("a budget admitting golang.org/x/sync should not report Empty()")
	}
}

// TestPIPE026_AdmittedAndPinnedYetUnjustifiedIsExactlyTheCaseThisCatches is
// the design note's own example, made concrete: a dependency can be
// admitted and pinned and still carry no justification, and that
// combination — not merely "nothing filled in at all" — is what
// UnjustifiedDependencyError has to catch.
func TestPIPE026_AdmittedAndPinnedYetUnjustifiedIsExactlyTheCaseThisCatches(t *testing.T) {
	entries := []DependencyBudgetEntry{
		{
			Name:     "github.com/some/library",
			Admitted: true,
			Pin: DependencyPin{
				Version:   "v1.2.3",
				Mechanism: "go.sum",
			},
			Justification: "", // admitted and pinned, but nobody said why
		},
	}

	_, err := NewDependencyBudget(entries)
	if err == nil {
		t.Fatal("NewDependencyBudget accepted an admitted, pinned, unjustified dependency")
	}
	var unjustified *UnjustifiedDependencyError
	if !errors.As(err, &unjustified) {
		t.Fatalf("got %T, want *UnjustifiedDependencyError: %v", err, err)
	}
	if unjustified.Name != "github.com/some/library" {
		t.Errorf("error names %q, want %q", unjustified.Name, "github.com/some/library")
	}

	// And a typed *UnpinnedDependencyError must NOT also match — the two
	// refusals are distinct types with distinct remedies, not two names
	// for the same defect.
	var unpinned *UnpinnedDependencyError
	if errors.As(err, &unpinned) {
		t.Fatal("a pinned-but-unjustified dependency was refused as unpinned")
	}
}

// TestPIPE026_UnpinnedAdmittedDependencyIsRefusedByName proves the other
// half of the ticket's Verify clause: an admitted dependency with no
// enforced pin is refused with its own typed error, distinct from
// UnjustifiedDependencyError, naming exactly which dependency failed.
func TestPIPE026_UnpinnedAdmittedDependencyIsRefusedByName(t *testing.T) {
	cases := []struct {
		name string
		pin  DependencyPin
	}{
		{"no pin fields set at all", DependencyPin{}},
		{"version with no enforcement mechanism", DependencyPin{Version: "v2.0.0"}},
		{"mechanism named with no version", DependencyPin{Mechanism: "go.sum"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			entries := []DependencyBudgetEntry{{
				Name:          "github.com/unpinned/dependency",
				Admitted:      true,
				Pin:           tc.pin,
				Justification: "would otherwise require reimplementing a well-tested parser",
			}}

			_, err := NewDependencyBudget(entries)
			if err == nil {
				t.Fatal("NewDependencyBudget accepted an admitted dependency with no enforced pin")
			}
			var unpinned *UnpinnedDependencyError
			if !errors.As(err, &unpinned) {
				t.Fatalf("got %T, want *UnpinnedDependencyError: %v", err, err)
			}
			if unpinned.Name != "github.com/unpinned/dependency" {
				t.Errorf("error names %q, want %q", unpinned.Name, "github.com/unpinned/dependency")
			}

			var unjustified *UnjustifiedDependencyError
			if errors.As(err, &unjustified) {
				t.Fatal("an unpinned dependency was refused as unjustified instead")
			}
		})
	}
}

// TestPIPE026_RefusedDependencyNeedsNeitherPinNorJustification proves an
// entry recorded with Admitted: false — a dependency that was considered and
// refused — passes construction untouched by either check: nothing requires
// a version or a reason for code that was never allowed to be used.
func TestPIPE026_RefusedDependencyNeedsNeitherPinNorJustification(t *testing.T) {
	entries := []DependencyBudgetEntry{{
		Name:     "example.com/rejected",
		Admitted: false,
	}}

	budget, err := NewDependencyBudget(entries)
	if err != nil {
		t.Fatalf("NewDependencyBudget: unexpected error for a refused entry: %v", err)
	}
	if len(budget.Entries()) != 1 {
		t.Fatalf("expected the refused entry to still be recorded, got %d entries",
			len(budget.Entries()))
	}
}

// TestPIPE026_StandardLibraryOnlyProgramReportsAnHonestEmptyBudget proves
// the ticket's third boundary case directly: nil, and separately an empty
// non-nil slice, both construct without error and report Empty() true — a
// standard-library-only program's budget is a valid, honest fact, not a
// missing one indistinguishable from a run that never computed a budget at
// all.
func TestPIPE026_StandardLibraryOnlyProgramReportsAnHonestEmptyBudget(t *testing.T) {
	t.Run("nil entries", func(t *testing.T) {
		budget, err := NewDependencyBudget(nil)
		if err != nil {
			t.Fatalf("NewDependencyBudget(nil): unexpected error: %v", err)
		}
		if !budget.Empty() {
			t.Error("a nil-entries budget should report Empty() true")
		}
		if len(budget.Entries()) != 0 {
			t.Errorf("a nil-entries budget should have zero Entries(), got %d",
				len(budget.Entries()))
		}
	})

	t.Run("empty non-nil entries", func(t *testing.T) {
		budget, err := NewDependencyBudget([]DependencyBudgetEntry{})
		if err != nil {
			t.Fatalf("NewDependencyBudget([]): unexpected error: %v", err)
		}
		if !budget.Empty() {
			t.Error("an empty-slice budget should report Empty() true")
		}
	})

	t.Run("only refused entries", func(t *testing.T) {
		budget, err := NewDependencyBudget([]DependencyBudgetEntry{
			{Name: "example.com/considered-and-refused", Admitted: false},
		})
		if err != nil {
			t.Fatalf("NewDependencyBudget: unexpected error: %v", err)
		}
		if !budget.Empty() {
			t.Error("a budget with no admitted dependency should report Empty() true, " +
				"even though it carries a refused entry")
		}
	})
}

// TestPIPE026_DoesNotBreakTheGaplessTotalOrder is a narrower re-statement of
// TestTheFlowIsOrderedGaplessAndUniquelyNamed's own property, scoped to
// this ticket's stage, so a failure here points straight at this change
// rather than requiring a reader to diff the whole flow. Unlike PIPE-085's
// own version of this test, dependency-budget is not asserted to be the
// flow's last entry: eighteen sibling tickets append stages 43-47 and
// 49-65 in the same wave, so only this stage's own number and its presence
// in Flow are this ticket's to guarantee.
func TestPIPE026_DoesNotBreakTheGaplessTotalOrder(t *testing.T) {
	stage, found := StageByName("dependency-budget")
	if !found {
		t.Fatal("no stage named dependency-budget is in Flow")
	}
	if stage.Number != 48 {
		t.Fatalf("dependency-budget is numbered %d, want 48", stage.Number)
	}
	count := 0
	for _, s := range Flow {
		if s.Name == "dependency-budget" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("dependency-budget appears %d times in Flow, want exactly 1", count)
	}
}
