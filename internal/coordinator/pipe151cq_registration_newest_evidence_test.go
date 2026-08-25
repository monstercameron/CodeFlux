package coordinator

import (
	"context"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// PIPE-151cq: a short-circuited resume re-judges only some stages, so the
// converging attempt often records no verification row of its own while the
// newest verdicts stand from earlier attempts. Rung 6 converged at attempt
// 213 with molecule-verification SATISFIED (recorded earlier) and
// registration refusing every unit for having no verification "in the
// current attempt" — 213 attempts, a verified candidate, zero registrations.
// Registration now consumes each verification stage's newest recorded row
// when the current attempt has none, without overriding a row the current
// attempt did record.

func TestPIPE151cqRegistrationConsumesNewestVerificationAcrossAttempts(t *testing.T) {
	execution, scope := recallFixture(t)
	execution.redactor = registrationTestRedactionPipeline(t)
	scope.revision = "newest-evidence-fixture-revision"
	worktree := recallWorktree(t, atomRegistrationFixtureSource)

	// Verification evidence lands at the current attempt...
	seedUnitVerificationProvenBy(t, execution, scope,
		"ReserveFundsForCheckout", "ReleaseFundsHoldByIdentity", "AvailableBalance")
	seededAttempt := currentAttemptBestEffort(
		context.Background(), execution.repositories, scope.taskID)

	// ...and a later attempt begins — the rung-6 resume shape — recording
	// its own rows for OTHER stages only, never re-running verification.
	if _, err := execution.repositories.RecordPipelineStageResult(
		context.Background(), storage.RecordPipelineStage{
			TaskID:         scope.taskID,
			Attempt:        seededAttempt + 1,
			Stage:          pipeline.StageProgram,
			State:          pipeline.StateSatisfied,
			DetailRedacted: "seeded by test: the resume attempt re-judged only this stage",
			Evidence:       map[string]any{},
			StartedAt:      time.Now(),
		}); err != nil {
		t.Fatal(err)
	}

	outcome, _ := execution.recallKnownAtoms(context.Background(), scope, worktree)
	if !outcome.Held {
		t.Fatalf("recall did not hold: %s", outcome.Detail)
	}
	registered, ok := outcome.Evidence["atoms_registered"].(int)
	if !ok || registered != 1 {
		t.Fatalf("verification recorded at attempt %d must admit registration "+
			"at attempt %d; got atoms_registered=%v (evidence: %v)",
			seededAttempt, seededAttempt+1,
			outcome.Evidence["atoms_registered"], outcome.Evidence)
	}
}
