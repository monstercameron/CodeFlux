package runmonitor

import (
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/web/frontend/pipelineledger"
)

// The spine must keep every phase present in flow order even when nothing
// in it is recorded, and must file the appended registration stages under
// their work phase (via PhaseOf), not the numeric tail.
func TestSpineKeepsAllPhasesInOrderAndCountsUnrecorded(t *testing.T) {
	m := Reduce(NewMonitor(), Update{
		Kind: UpdateLedger,
		Ledger: LedgerUpdate{Rows: []pipelineledger.StageRow{
			ledgerRow(pipeline.StageInstructions, "instructions", pipeline.StateSatisfied),
			ledgerRow(pipeline.StageContracts, "contracts", pipeline.StateFailed),
			// An appended registration stage: numerically late, work-wise atoms.
			ledgerRow(pipeline.StageAtomRegistration, "atom-registration", pipeline.StateSatisfied),
		}},
	})
	groups, unphased := Spine(m)
	if len(groups) != len(pipeline.Phases) {
		t.Fatalf("groups = %d, want %d", len(groups), len(pipeline.Phases))
	}
	if len(unphased) != 0 {
		t.Fatalf("unphased = %d, want 0", len(unphased))
	}
	for i, group := range groups {
		if group.Phase != pipeline.Phases[i] {
			t.Fatalf("group %d phase = %s, want %s", i, group.Phase, pipeline.Phases[i])
		}
	}
	var atoms *SpineGroup
	for i := range groups {
		if groups[i].Phase == pipeline.PhaseAtoms {
			atoms = &groups[i]
		}
	}
	if atoms == nil {
		t.Fatal("atoms group missing")
	}
	if got, want := len(atoms.Stages), DeclaredByPhase()[pipeline.PhaseAtoms]; got != want {
		t.Fatalf("atoms stages = %d, want all %d declared stages", got, want)
	}
	foundRegistration := false
	foundUnreached := false
	for _, stage := range atoms.Stages {
		if stage.Name == "atom-registration" {
			foundRegistration = true
			if stage.State != pipeline.StateSatisfied {
				t.Fatalf("atom-registration state = %q, want satisfied", stage.State)
			}
		}
		if stage.Name == "atom-fuzz" && stage.State == "" {
			foundUnreached = true
		}
	}
	if !foundRegistration {
		t.Fatal("appended atom-registration stage was not filed under PhaseAtoms")
	}
	if !foundUnreached {
		t.Fatal("unrecorded atom-fuzz declaration is not visible as not reached")
	}
}

// An empty monitor still contains every declared stage with an empty outcome:
// absent ledger rows are visible as not reached rather than missing.
func TestSpineUnrecordedUsesFlowDeclaration(t *testing.T) {
	m := NewMonitor()
	groups, _ := Spine(m)
	total, unrecorded := 0, 0
	for _, group := range groups {
		if group.Unrecorded < 0 {
			t.Fatalf("phase %s unrecorded = %d", group.Phase, group.Unrecorded)
		}
		if group.Unrecorded != len(group.Stages) {
			t.Fatalf("phase %s unrecorded = %d, want all %d", group.Phase, group.Unrecorded, len(group.Stages))
		}
		for _, stage := range group.Stages {
			if stage.State != "" {
				t.Fatalf("empty monitor stage %s state = %q", stage.Name, stage.State)
			}
		}
		total += len(group.Stages)
		unrecorded += group.Unrecorded
	}
	if total != len(pipeline.Flow) || unrecorded != len(pipeline.Flow) {
		t.Fatalf("totals stages=%d unrecorded=%d, want flow size %d", total, unrecorded, len(pipeline.Flow))
	}
}

func TestSpineMarksFirstUnrecordedStageCurrent(t *testing.T) {
	t.Run("empty flow starts at instructions", func(t *testing.T) {
		groups, _ := Spine(NewMonitor())
		assertCurrentStage(t, groups, "instructions")
	})

	t.Run("recorded prefix advances the frontier", func(t *testing.T) {
		m := Reduce(NewMonitor(), Update{
			Kind: UpdateLedger,
			Ledger: LedgerUpdate{Rows: []pipelineledger.StageRow{
				ledgerRow(pipeline.StageInstructions, "instructions", pipeline.StateSatisfied),
				ledgerRow(pipeline.StageClarification, "clarification", pipeline.StateSatisfied),
			}},
		})
		groups, _ := Spine(m)
		assertCurrentStage(t, groups, "atomic-instructions")
	})

	t.Run("completed flow has no current stage", func(t *testing.T) {
		rows := make([]pipelineledger.StageRow, 0, len(pipeline.Flow))
		for _, stage := range pipeline.Flow {
			rows = append(rows, ledgerRow(stage.Number, stage.Name, pipeline.StateSatisfied))
		}
		m := Reduce(NewMonitor(), Update{Kind: UpdateLedger, Ledger: LedgerUpdate{Rows: rows}})
		groups, _ := Spine(m)
		assertCurrentStage(t, groups, "")
	})
}

func assertCurrentStage(t *testing.T, groups []SpineGroup, want string) {
	t.Helper()
	var current []string
	for _, group := range groups {
		for _, stage := range group.Stages {
			if stage.Current {
				current = append(current, stage.Name)
			}
		}
	}
	if want == "" && len(current) == 0 {
		return
	}
	if len(current) != 1 || current[0] != want {
		t.Fatalf("current stages = %v, want exactly [%s]", current, want)
	}
}

func TestStageChipLabelsNameEveryOutcome(t *testing.T) {
	cases := []struct {
		state pipeline.State
		want  string
	}{
		{"", "01 instructions · not reached"},
		{pipeline.StateSatisfied, "01 instructions · satisfied"},
		{pipeline.StateFailed, "01 instructions · failed"},
		{pipeline.StateBlocked, "01 instructions · blocked"},
		{pipeline.StateSkipped, "01 instructions · skipped"},
		{pipeline.StateNotImplemented, "01 instructions · not implemented"},
	}
	for _, tc := range cases {
		got := stageChipLabel(StageView{Number: pipeline.StageInstructions, Name: "instructions", State: tc.state})
		if got != tc.want {
			t.Errorf("stageChipLabel(%q) = %q, want %q", tc.state, got, tc.want)
		}
	}
}

func TestRollupsCountEveryOutcome(t *testing.T) {
	m := Reduce(NewMonitor(), Update{
		Kind: UpdateLedger,
		Ledger: LedgerUpdate{Rows: []pipelineledger.StageRow{
			ledgerRow(pipeline.StageInstructions, "instructions", pipeline.StateSatisfied),
			ledgerRow(pipeline.StageContracts, "contracts", pipeline.StateFailed),
			ledgerRow(pipeline.StageAtomVerification, "atom-verification", pipeline.StateBlocked),
			ledgerRow(pipeline.StageDifficultyRating, "difficulty-rating", pipeline.StateNotImplemented),
		}},
	})
	rollups := m.Rollups()
	if len(rollups) != len(pipeline.Phases) {
		t.Fatalf("rollups = %d groups, want %d", len(rollups), len(pipeline.Phases))
	}
	var satisfied, failed int
	for _, rollup := range rollups {
		switch rollup.Phase {
		case pipeline.PhaseSpecification:
			satisfied = rollup.Satisfied
			failed = rollup.Failed
		case pipeline.PhaseAtoms:
			if rollup.Blocked != 1 {
				t.Fatalf("atoms blocked = %d, want 1", rollup.Blocked)
			}
		}
	}
	if satisfied != 1 || failed != 1 {
		t.Fatalf("specification satisfied=%d failed=%d, want 1 and 1", satisfied, failed)
	}
}

// The header counts must agree with the per-phase rollups by construction:
// both read only recorded row states, but this test pins that agreement so a
// future edit to either path cannot let the headline contradict the detail.
func TestCountsAgreeWithRollups(t *testing.T) {
	m := Reduce(NewMonitor(), Update{
		Kind: UpdateLedger,
		Ledger: LedgerUpdate{Rows: []pipelineledger.StageRow{
			ledgerRow(pipeline.StageInstructions, "instructions", pipeline.StateSatisfied),
			ledgerRow(pipeline.StageClarification, "clarification", pipeline.StateSkipped),
			ledgerRow(pipeline.StageContracts, "contracts", pipeline.StateFailed),
			ledgerRow(pipeline.StageAtomCaseSynthesis, "atom-case-synthesis", pipeline.StateBlocked),
		}},
	})
	satisfied, failed, blocked, declined, _ := m.Counts()
	rollupTotal := 0
	for _, rollup := range m.Rollups() {
		rollupTotal += rollup.Satisfied + rollup.Failed + rollup.Blocked + rollup.Declined
	}
	countsTotal := satisfied + failed + blocked + declined
	if countsTotal == 0 || countsTotal != rollupTotal {
		t.Fatalf("counts total %d disagrees with rollups total %d", countsTotal, rollupTotal)
	}
}
