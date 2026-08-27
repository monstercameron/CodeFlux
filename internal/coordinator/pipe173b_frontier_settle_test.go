package coordinator

// PIPE-173b: the review pause's frontier read must tolerate the settling
// window between the acceptance write and this read, and a final refusal must
// name what was observed rather than synthesizing a bare conflict.

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/storage"
)

func settledFrontier() storage.RecoverablePlanningTurn {
	var recovery storage.RecoverablePlanningTurn
	recovery.State = storage.PlanningRecoveryAcceptedUnreviewed
	recovery.Turn.State = "accepted"
	recovery.Turn.AcceptedRevision = 4
	recovery.Graph.Revision = 4
	return recovery
}

// TestPIPE173bFrontierSettlingLate proves the exact A/B-measured failure is
// gone: a frontier that settles on the third read authorizes the pause
// instead of failing it.
func TestPIPE173bFrontierSettlingLate(t *testing.T) {
	calls := 0
	recovery, err := awaitAcceptedPlanningFrontier(
		t.Context(), time.Millisecond,
		func() (storage.RecoverablePlanningTurn, error) {
			calls++
			if calls < 3 {
				// The unsettled shape the single-shot read used to fail on:
				// the turn row exists but its acceptance has not landed yet.
				var pending storage.RecoverablePlanningTurn
				pending.Turn.State = "proposed"
				return pending, nil
			}
			return settledFrontier(), nil
		})
	if err != nil {
		t.Fatalf("a frontier settling on read 3 was refused: %v", err)
	}
	if calls != 3 {
		t.Fatalf("settled on call %d, want 3", calls)
	}
	if recovery.Turn.AcceptedRevision != 4 {
		t.Fatalf("returned recovery is not the settled one: %+v", recovery)
	}
}

// TestPIPE173bFrontierNeverSettles proves the bound holds and the refusal
// names the observed state instead of a bare synthesized conflict.
func TestPIPE173bFrontierNeverSettles(t *testing.T) {
	calls := 0
	_, err := awaitAcceptedPlanningFrontier(
		t.Context(), time.Microsecond,
		func() (storage.RecoverablePlanningTurn, error) {
			calls++
			var pending storage.RecoverablePlanningTurn
			pending.State = storage.PlanningRecoveryState("planning")
			pending.Turn.State = "proposed"
			pending.Turn.AcceptedRevision = 2
			pending.Graph.Revision = 3
			return pending, nil
		})
	if err == nil {
		t.Fatal("a never-settling frontier was authorized")
	}
	if !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("refusal lost its conflict classification: %v", err)
	}
	if calls != 10 {
		t.Fatalf("made %d reads, want exactly 10", calls)
	}
	for _, named := range []string{`"planning"`, `"proposed"`, "revision 2", "revision 3"} {
		if !strings.Contains(err.Error(), named) {
			t.Fatalf("refusal does not name %s: %v", named, err)
		}
	}
}

// TestPIPE173bFrontierReadError proves a real read failure is wrapped and
// carried out, not converted into the frontier-required conflict.
func TestPIPE173bFrontierReadError(t *testing.T) {
	broken := errors.New("database gone")
	_, err := awaitAcceptedPlanningFrontier(
		t.Context(), time.Microsecond,
		func() (storage.RecoverablePlanningTurn, error) {
			return storage.RecoverablePlanningTurn{}, broken
		})
	if !errors.Is(err, broken) {
		t.Fatalf("the read failure did not survive: %v", err)
	}
}

// TestPIPE173bFrontierHonorsCancellation proves the wait cannot outlive the
// caller: a cancelled context ends the loop with the cancellation, bounded
// well under the full ten-read budget.
func TestPIPE173bFrontierHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := awaitAcceptedPlanningFrontier(
		ctx, time.Hour,
		func() (storage.RecoverablePlanningTurn, error) {
			var pending storage.RecoverablePlanningTurn
			pending.Turn.State = "proposed"
			return pending, nil
		})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation did not end the wait: %v", err)
	}
}
