package storage

import (
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

// TestPIPE143_IdentityIsStableAcrossAttemptsForTheSameUnderlyingFailure
// proves the core claim of the ticket: an obligation's identity does not
// change merely because it recurs on a later attempt, and does not change
// when the free-text detail describing it changes between attempts.
func TestPIPE143_IdentityIsStableAcrossAttemptsForTheSameUnderlyingFailure(t *testing.T) {
	repositories := openTestRepositories(t)
	taskID := seedObligationTask(t, repositories, 8200)

	first, err := repositories.RaiseGateFailureObligation(t.Context(),
		RaiseGateFailureObligation{
			TaskID: taskID, Attempt: 1, Stage: pipeline.StageControlFlow,
			Cause:          "coverage-below-floor",
			DetailRedacted: "branch coverage 41% (attempt 1 of 3)",
		})
	if err != nil {
		t.Fatalf("raising attempt 1: %v", err)
	}

	// A later attempt hitting the same underlying defect: same stage, same
	// cause, but the prose describing it has changed (a different count, an
	// explicit later-attempt marker).
	second, err := repositories.RaiseGateFailureObligation(t.Context(),
		RaiseGateFailureObligation{
			TaskID: taskID, Attempt: 2, Stage: pipeline.StageControlFlow,
			Cause:          "coverage-below-floor",
			DetailRedacted: "branch coverage 52% and climbing (attempt 2 of 3, retrying)",
		})
	if err != nil {
		t.Fatalf("raising attempt 2: %v", err)
	}

	if first.Identity != second.Identity {
		t.Fatalf("identity changed across attempts for the same failure: %q vs %q",
			first.Identity, second.Identity)
	}
	if first.Identity.IsZero() {
		t.Fatal("a raised obligation carries the zero identity")
	}
	if first.DetailRedacted == second.DetailRedacted {
		t.Fatal("test fixture error: the two attempts' detail strings must differ")
	}
}

// TestPIPE143_DifferentCausesProduceDifferentIdentitiesEvenWithIdenticalDetail
// is the ticket's named adversarial case: two failures whose detail strings
// are identical but whose causes differ must not collide, because collapsing
// them would let one obligation's discharge silently resolve the other.
func TestPIPE143_DifferentCausesProduceDifferentIdentitiesEvenWithIdenticalDetail(t *testing.T) {
	repositories := openTestRepositories(t)
	taskID := seedObligationTask(t, repositories, 8210)

	const sameDetail = "the gate did not hold"

	fromMissingCoverage, err := repositories.RaiseGateFailureObligation(t.Context(),
		RaiseGateFailureObligation{
			TaskID: taskID, Attempt: 1, Stage: pipeline.StageControlFlow,
			Cause: "coverage-below-floor", DetailRedacted: sameDetail,
		})
	if err != nil {
		t.Fatalf("raising the coverage failure: %v", err)
	}
	fromBrokenBuild, err := repositories.RaiseGateFailureObligation(t.Context(),
		RaiseGateFailureObligation{
			TaskID: taskID, Attempt: 1, Stage: pipeline.StageControlFlow,
			Cause: "build-broke", DetailRedacted: sameDetail,
		})
	if err != nil {
		t.Fatalf("raising the build failure: %v", err)
	}

	if fromMissingCoverage.Identity == fromBrokenBuild.Identity {
		t.Fatalf("two different causes with identical detail collided on %q",
			fromMissingCoverage.Identity)
	}

	// A third failure in a different stage, same cause and detail as the
	// first, must also differ: identity is scoped to the stage it belongs to.
	differentStage, err := repositories.RaiseGateFailureObligation(t.Context(),
		RaiseGateFailureObligation{
			TaskID: taskID, Attempt: 1, Stage: pipeline.StageMoleculeVerification,
			Cause: "coverage-below-floor", DetailRedacted: sameDetail,
		})
	if err != nil {
		t.Fatalf("raising the different-stage failure: %v", err)
	}
	if differentStage.Identity == fromMissingCoverage.Identity {
		t.Fatal("failures in two different stages collided on identity")
	}

	listed, err := repositories.ListGateFailureObligations(t.Context(), taskID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 3 {
		t.Fatalf("three distinct failures produced %d row(s), want 3", len(listed))
	}
}

// TestPIPE143_ARequiredObligationThatDisappearsIsDetected is §22's own rule
// and the reason this ticket exists: an obligation open on one attempt that
// is neither re-raised nor discharged by a later attempt has vanished, and
// that must be detectable rather than silently read as resolved.
func TestPIPE143_ARequiredObligationThatDisappearsIsDetected(t *testing.T) {
	repositories := openTestRepositories(t)
	taskID := seedObligationTask(t, repositories, 8220)

	// Attempt 1: two stages fail.
	stillFailing, err := repositories.RaiseGateFailureObligation(t.Context(),
		RaiseGateFailureObligation{
			TaskID: taskID, Attempt: 1, Stage: pipeline.StageControlFlow,
			Cause: "coverage-below-floor", DetailRedacted: "coverage low",
		})
	if err != nil {
		t.Fatal(err)
	}
	vanishing, err := repositories.RaiseGateFailureObligation(t.Context(),
		RaiseGateFailureObligation{
			TaskID: taskID, Attempt: 1, Stage: pipeline.StageMoleculeVerification,
			Cause: "unverified-composition", DetailRedacted: "no test executes Compose",
		})
	if err != nil {
		t.Fatal(err)
	}

	// Attempt 2: the control-flow failure legitimately recurs (same cause,
	// re-raised); the molecule-verification failure is neither re-raised nor
	// discharged -- for example the run silently skipped re-evaluating that
	// stage on this attempt. That is the defect §22 must catch.
	if _, err := repositories.RaiseGateFailureObligation(t.Context(),
		RaiseGateFailureObligation{
			TaskID: taskID, Attempt: 2, Stage: pipeline.StageControlFlow,
			Cause: "coverage-below-floor", DetailRedacted: "coverage still low",
		}); err != nil {
		t.Fatal(err)
	}

	disappeared, err := repositories.DisappearedGateFailureObligationsBetweenAttempts(
		t.Context(), taskID, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(disappeared) != 1 || disappeared[0] != vanishing.Identity {
		t.Fatalf("disappeared = %v, want exactly [%s]", disappeared, vanishing.Identity)
	}
	for _, identity := range disappeared {
		if identity == stillFailing.Identity {
			t.Fatal("a failure that legitimately recurred was reported as disappeared")
		}
	}
}

// TestPIPE143_ALegitimatelyFixedFailureIsDischargedNotReportedDisappeared
// proves the discharge path is what distinguishes "fixed" from "vanished":
// once a stage holds on a later attempt, its earlier open obligation is
// discharged by name and the disappearance check does not flag it.
func TestPIPE143_ALegitimatelyFixedFailureIsDischargedNotReportedDisappeared(t *testing.T) {
	repositories := openTestRepositories(t)
	taskID := seedObligationTask(t, repositories, 8230)

	raised, err := repositories.RaiseGateFailureObligation(t.Context(),
		RaiseGateFailureObligation{
			TaskID: taskID, Attempt: 1, Stage: pipeline.StageControlFlow,
			Cause: "coverage-below-floor", DetailRedacted: "coverage low",
		})
	if err != nil {
		t.Fatal(err)
	}

	discharged, err := repositories.DischargeGateFailureObligationsForStage(
		t.Context(), taskID, 2, pipeline.StageControlFlow, "held on attempt 2")
	if err != nil {
		t.Fatal(err)
	}
	if len(discharged) != 1 || discharged[0] != raised.Identity {
		t.Fatalf("discharged = %v, want exactly [%s]", discharged, raised.Identity)
	}

	listed, err := repositories.ListGateFailureObligations(t.Context(), taskID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].State != GateFailureDischarged {
		t.Fatalf("attempt 1's row = %+v, want discharged", listed)
	}
	if listed[0].SettledAt == nil {
		t.Error("a discharged obligation carries no settlement time")
	}

	// The row still exists (attempt 1's record of what happened is
	// immutable history), so it is not reported as one attempt's naive
	// absence check would see it, but the disappearance rule specifically
	// must not flag it: it is discharged, not open-and-vanished.
	disappeared, err := repositories.DisappearedGateFailureObligationsBetweenAttempts(
		t.Context(), taskID, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(disappeared) != 0 {
		t.Fatalf("a discharged failure was reported disappeared: %v", disappeared)
	}
}

// TestPIPE143_RaisingTheSameFailureTwiceInOneAttemptDoesNotResetADischarge
// mirrors PIPE-016's own established discipline for proof obligations: an
// idempotent raise must never undo a discharge.
func TestPIPE143_RaisingTheSameFailureTwiceInOneAttemptDoesNotResetADischarge(t *testing.T) {
	repositories := openTestRepositories(t)
	taskID := seedObligationTask(t, repositories, 8240)

	if _, err := repositories.RaiseGateFailureObligation(t.Context(),
		RaiseGateFailureObligation{
			TaskID: taskID, Attempt: 1, Stage: pipeline.StageControlFlow,
			Cause: "coverage-below-floor", DetailRedacted: "first",
		}); err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.DischargeGateFailureObligationsForStage(
		t.Context(), taskID, 2, pipeline.StageControlFlow, "resolved",
	); err != nil {
		t.Fatal(err)
	}
	// Re-raising under attempt 1 again must be a no-op against the existing
	// row (ON CONFLICT DO NOTHING), not a second row and not a reset.
	if _, err := repositories.RaiseGateFailureObligation(t.Context(),
		RaiseGateFailureObligation{
			TaskID: taskID, Attempt: 1, Stage: pipeline.StageControlFlow,
			Cause: "coverage-below-floor", DetailRedacted: "restated",
		}); err != nil {
		t.Fatal(err)
	}
	listed, err := repositories.ListGateFailureObligations(t.Context(), taskID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 {
		t.Fatalf("re-raising produced %d rows, want 1", len(listed))
	}
	if listed[0].State != GateFailureDischarged {
		t.Fatalf("re-raising reset the discharge: state = %q", listed[0].State)
	}
}

// TestPIPE143_AnUninterpretableGateFailureIsRefused keeps the table's
// invariants enforced at the Go layer, not just the schema's CHECKs.
func TestPIPE143_AnUninterpretableGateFailureIsRefused(t *testing.T) {
	repositories := openTestRepositories(t)
	taskID := seedObligationTask(t, repositories, 8250)

	base := RaiseGateFailureObligation{
		TaskID: taskID, Attempt: 1, Stage: pipeline.StageControlFlow,
		Cause: "coverage-below-floor", DetailRedacted: "coverage low",
	}
	for name, mutate := range map[string]func(*RaiseGateFailureObligation){
		"no task":       func(r *RaiseGateFailureObligation) { r.TaskID = domain.TaskID{} },
		"no attempt":    func(r *RaiseGateFailureObligation) { r.Attempt = 0 },
		"stage too low": func(r *RaiseGateFailureObligation) { r.Stage = 0 },
		"stage too high": func(r *RaiseGateFailureObligation) {
			r.Stage = pipeline.Number(65)
		},
	} {
		t.Run(name+" is refused", func(t *testing.T) {
			input := base
			mutate(&input)
			if _, err := repositories.RaiseGateFailureObligation(t.Context(), input); err == nil {
				t.Fatal("an uninterpretable gate failure obligation was stored")
			}
		})
	}
}

// TestPIPE143_AnUnclassifiedCauseIsStableRatherThanRefused proves the
// fallback path: a caller with no cause classification for a stage still
// gets a usable, stable identity rather than an error, since not every check
// yet distinguishes its own failure causes.
func TestPIPE143_AnUnclassifiedCauseIsStableRatherThanRefused(t *testing.T) {
	repositories := openTestRepositories(t)
	taskID := seedObligationTask(t, repositories, 8260)

	first, err := repositories.RaiseGateFailureObligation(t.Context(),
		RaiseGateFailureObligation{
			TaskID: taskID, Attempt: 1, Stage: pipeline.StageAdversarial,
			DetailRedacted: "no cause classified",
		})
	if err != nil {
		t.Fatalf("raising with no cause: %v", err)
	}
	second, err := repositories.RaiseGateFailureObligation(t.Context(),
		RaiseGateFailureObligation{
			TaskID: taskID, Attempt: 2, Stage: pipeline.StageAdversarial,
			DetailRedacted: "still no cause classified, different text",
		})
	if err != nil {
		t.Fatalf("raising with no cause on a later attempt: %v", err)
	}
	if first.Identity != second.Identity {
		t.Fatalf("an unclassified cause was not stable across attempts: %q vs %q",
			first.Identity, second.Identity)
	}
}
