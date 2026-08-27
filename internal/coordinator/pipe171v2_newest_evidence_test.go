package coordinator

import (
	"context"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// PIPE-171-V2 adversarial pass over the PIPE-151cq newest-evidence fallback.
//
// The fallback decides whether this run may register anything at all, from
// rows that may have been written many attempts ago. Two questions decide it
// and neither had a pin: which of several recorded verdicts for one stage
// wins, and what happens when the evidence JSON that names the proven units
// is not the shape the reader expects.

func pipe171v2RecordStage(
	t *testing.T,
	execution *AgentExecution,
	scope agentScope,
	attempt uint64,
	stage pipeline.Number,
	state pipeline.State,
	evidence map[string]any,
) {
	t.Helper()
	if evidence == nil {
		evidence = map[string]any{}
	}
	if _, err := execution.repositories.RecordPipelineStageResult(
		context.Background(), storage.RecordPipelineStage{
			TaskID:         scope.taskID,
			Attempt:        attempt,
			Stage:          stage,
			State:          state,
			DetailRedacted: "seeded by test",
			Evidence:       evidence,
			StartedAt:      time.Now(),
		}); err != nil {
		t.Fatal(err)
	}
}

func pipe171v2ProvenBy(names ...string) map[string]any {
	proven := map[string]any{}
	for _, name := range names {
		proven[name] = []string{"seeded-by-test"}
	}
	return map[string]any{"proven_by": proven}
}

// pipe171v2RegistrationRun seeds the repository/thread/task chain the ledger
// requires, applies seed, then runs recall and reports how many atoms
// registered.
func pipe171v2RegistrationRun(
	t *testing.T,
	seed func(t *testing.T, execution *AgentExecution, scope agentScope, baseAttempt uint64),
) (registered int, detail string) {
	t.Helper()
	execution, scope := recallFixture(t)
	execution.redactor = registrationTestRedactionPipeline(t)
	scope.revision = "pipe171v2-newest-evidence-revision"
	worktree := recallWorktree(t, atomRegistrationFixtureSource)

	// seedUnitVerificationProvenBy also creates the repository/thread/task
	// chain, so the fixtures below start from a known-good satisfied state at
	// the base attempt and then rewrite history on top of it.
	seedUnitVerificationProvenBy(t, execution, scope,
		"ReserveFundsForCheckout", "ReleaseFundsHoldByIdentity", "AvailableBalance")
	base := currentAttemptBestEffort(
		context.Background(), execution.repositories, scope.taskID)
	seed(t, execution, scope, base)

	outcome, _ := execution.recallKnownAtoms(context.Background(), scope, worktree)
	if !outcome.Held {
		t.Fatalf("recall did not hold: %s", outcome.Detail)
	}
	count, _ := outcome.Evidence["atoms_registered"].(int)
	return count, outcome.Detail
}

// TestPIPE171V2NewerFailureBeatsAnOlderSatisfiedVerification is the ordering
// edge. Atom verification was satisfied at the base attempt and failed at the
// next one; the current attempt re-judged neither. The fallback must consume
// the FAILED row, because a later verdict on the same stage is the run's
// current answer — carrying the older pass forward would register atoms this
// run's own tests just stopped proving.
func TestPIPE171V2NewerFailureBeatsAnOlderSatisfiedVerification(t *testing.T) {
	registered, detail := pipe171v2RegistrationRun(t,
		func(t *testing.T, execution *AgentExecution, scope agentScope, base uint64) {
			pipe171v2RecordStage(t, execution, scope, base+1,
				pipeline.StageAtomVerification, pipeline.StateFailed, nil)
			// A third attempt that re-judges only an unrelated stage, which
			// is the short-circuited-resume shape PIPE-151cq exists for.
			pipe171v2RecordStage(t, execution, scope, base+2,
				pipeline.StageProgram, pipeline.StateSatisfied, nil)
		})
	if registered != 0 {
		t.Fatalf("a newer FAILED atom-verification did not refuse registration: "+
			"atoms_registered=%d (%s)", registered, detail)
	}
}

// TestPIPE171V2NewerSatisfactionBeatsAnOlderFailure is the same edge in the
// direction that must not regress: a run that failed verification, fixed it,
// and then resumed without re-judging must still be able to register.
func TestPIPE171V2NewerSatisfactionBeatsAnOlderFailure(t *testing.T) {
	registered, detail := pipe171v2RegistrationRun(t,
		func(t *testing.T, execution *AgentExecution, scope agentScope, base uint64) {
			// The base attempt's satisfied rows are already in place; add a
			// failure and then a later repair, so the newest verdict passes.
			pipe171v2RecordStage(t, execution, scope, base+1,
				pipeline.StageAtomVerification, pipeline.StateFailed, nil)
			pipe171v2RecordStage(t, execution, scope, base+2,
				pipeline.StageAtomVerification, pipeline.StateSatisfied,
				pipe171v2ProvenBy("ReserveFundsForCheckout",
					"ReleaseFundsHoldByIdentity", "AvailableBalance"))
			pipe171v2RecordStage(t, execution, scope, base+3,
				pipeline.StageProgram, pipeline.StateSatisfied, nil)
		})
	if registered == 0 {
		t.Fatalf("a repaired verification at the newest attempt did not admit "+
			"registration: %s", detail)
	}
}

// TestPIPE171V2ProvenByOfTheWrongTypeIsFailClosed covers evidence JSON whose
// proven_by is not the object the reader declares. Unmarshalling into a
// struct with a map field fails outright for an array, and the error is
// discarded — so the proven set is empty and NOTHING registers, even though
// the stage row says satisfied. Fail-closed is the right direction; the
// silence is what makes it hard to diagnose, because the ledger detail then
// blames each atom for having "no successful direct verification" while the
// verification stage plainly says satisfied.
func TestPIPE171V2ProvenByOfTheWrongTypeIsFailClosed(t *testing.T) {
	for _, testCase := range []struct {
		name     string
		provenBy any
	}{
		{name: "array", provenBy: []string{"ReserveFundsForCheckout"}},
		{name: "string", provenBy: "ReserveFundsForCheckout"},
		{name: "number", provenBy: 7},
		{name: "bool", provenBy: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			registered, detail := pipe171v2RegistrationRun(t,
				func(t *testing.T, execution *AgentExecution, scope agentScope, base uint64) {
					pipe171v2RecordStage(t, execution, scope, base+1,
						pipeline.StageAtomVerification, pipeline.StateSatisfied,
						map[string]any{"proven_by": testCase.provenBy})
					pipe171v2RecordStage(t, execution, scope, base+2,
						pipeline.StageProgram, pipeline.StateSatisfied, nil)
				})
			if registered != 0 {
				t.Fatalf("a malformed proven_by admitted %d registration(s): %s",
					registered, detail)
			}
		})
	}
}

// TestPIPE171V2ProvenByWithNullValuesStillNamesTheProvenUnits pins the
// opposite reading: the map's KEYS are the evidence, so an entry whose value
// is null still names a proven unit. A verification stage that records the
// names without per-name detail must not silently refuse every registration.
func TestPIPE171V2ProvenByWithNullValuesStillNamesTheProvenUnits(t *testing.T) {
	registered, detail := pipe171v2RegistrationRun(t,
		func(t *testing.T, execution *AgentExecution, scope agentScope, base uint64) {
			pipe171v2RecordStage(t, execution, scope, base+1,
				pipeline.StageAtomVerification, pipeline.StateSatisfied,
				map[string]any{"proven_by": map[string]any{
					"ReserveFundsForCheckout":    nil,
					"ReleaseFundsHoldByIdentity": nil,
					"AvailableBalance":           nil,
				}})
			pipe171v2RecordStage(t, execution, scope, base+2,
				pipeline.StageProgram, pipeline.StateSatisfied, nil)
		})
	if registered == 0 {
		t.Fatalf("proven_by entries with null values were not counted as proven: %s", detail)
	}
}

// TestPIPE171V2CurrentAttemptRowIsNeverOverriddenByAnOlderOne keeps the
// fallback's stated boundary: it fills a gap, it never replaces a verdict the
// current attempt actually reached.
func TestPIPE171V2CurrentAttemptRowIsNeverOverriddenByAnOlderOne(t *testing.T) {
	registered, detail := pipe171v2RegistrationRun(t,
		func(t *testing.T, execution *AgentExecution, scope agentScope, base uint64) {
			// The current attempt re-judges atom verification and fails it,
			// while the older satisfied row with a full proven_by remains.
			pipe171v2RecordStage(t, execution, scope, base+1,
				pipeline.StageAtomVerification, pipeline.StateFailed, nil)
		})
	if registered != 0 {
		t.Fatalf("the current attempt's own failure was overridden by older "+
			"evidence: atoms_registered=%d (%s)", registered, detail)
	}
}

// TestPIPE171V2RegistrationSkipDetailAdversarialShapes covers the shapes
// PIPE-151cn's own pin does not: a blank reason, a zero count, no candidates
// at all, and a reason carrying the separator the join uses.
func TestPIPE171V2RegistrationSkipDetailAdversarialShapes(t *testing.T) {
	t.Run("a blank reason renders as an empty clause", func(t *testing.T) {
		detail := registrationSkipDetail("atom", 2, map[string]int{
			"":               1,
			"a real refusal": 1,
		})
		if !strings.Contains(detail, "a real refusal") {
			t.Fatalf("the real refusal was lost: %q", detail)
		}
		// Pinned, not endorsed: an empty reason sorts first and joins to a
		// leading separator, so the line reads "registered: ; a real
		// refusal". Nothing filters a blank reason on the way in.
		if !strings.Contains(detail, "registered: ; a real refusal") {
			t.Fatalf("blank-reason rendering changed; this pin is stale: %q", detail)
		}
	})

	t.Run("a zero count is rendered without a multiplier", func(t *testing.T) {
		detail := registrationSkipDetail("atom", 1, map[string]int{"never counted": 0})
		if strings.Contains(detail, "(x") {
			t.Fatalf("a zero count grew a multiplier: %q", detail)
		}
		if !strings.Contains(detail, "never counted") {
			t.Fatalf("the reason was lost: %q", detail)
		}
	})

	t.Run("reasons with no candidates still render", func(t *testing.T) {
		detail := registrationSkipDetail("molecule", 0, map[string]int{"refused": 1})
		if !strings.Contains(detail, "0 of 0 produced molecule(s) registered: refused") {
			t.Fatalf("unexpected zero-candidate rendering: %q", detail)
		}
	})

	t.Run("the order is deterministic across identical inputs", func(t *testing.T) {
		reasons := map[string]int{"beta": 2, "alpha": 1, "gamma": 3}
		first := registrationSkipDetail("atom", 6, reasons)
		for range 20 {
			if again := registrationSkipDetail("atom", 6, reasons); again != first {
				t.Fatalf("detail is not deterministic:\n%q\n%q", first, again)
			}
		}
		if !strings.Contains(first, "alpha; beta (x2); gamma (x3)") {
			t.Fatalf("reasons are no longer sorted with counts: %q", first)
		}
	})
}
