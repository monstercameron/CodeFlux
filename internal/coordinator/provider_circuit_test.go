package coordinator

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/providers"
)

// TestRetryExhaustionStopsAtOnceWhateverIsOnDisk is the ruling rung 6 needed.
//
// The checkpoint changes what recovery means, not whether the breaker opens.
// Tying the two together meant the case with no verified work — the one where
// stopping matters most, because there is nothing to fall back on — was the
// case that kept asking an unavailable provider.
func TestRetryExhaustionStopsAtOnceWhateverIsOnDisk(t *testing.T) {
	now := time.Now()

	withWork := decideCircuit(providers.ErrRetryBudgetExhausted,
		newInfrastructureBudget(), true, now)
	if !withWork.Open || withWork.Disposition != circuitRestoreAndFinish {
		t.Errorf("with a checkpoint: open=%t disposition=%s, wanted an "+
			"immediate restore-and-finish", withWork.Open, withWork.Disposition)
	}

	without := decideCircuit(providers.ErrRetryBudgetExhausted,
		newInfrastructureBudget(), false, now)
	if !without.Open || without.Disposition != circuitRecoveryRequired {
		t.Errorf("with no checkpoint: open=%t disposition=%s, wanted an "+
			"immediate recovery-required", without.Open, without.Disposition)
	}
}

// TestOneTransportFailureIsRetriedAndTwoAreNot covers the bounded allowance.
func TestOneTransportFailureIsRetriedAndTwoAreNot(t *testing.T) {
	now := time.Now()
	budget := newInfrastructureBudget()

	first := decideCircuit(providers.ErrTransport, budget, true, now)
	if first.Open || first.Disposition != circuitContinue {
		t.Errorf("the first transport failure opened the circuit: %s",
			first.Disposition)
	}
	if budget.AttemptsRemaining != 0 {
		t.Errorf("the allowance is %d after one retry, wanted 0",
			budget.AttemptsRemaining)
	}

	second := decideCircuit(providers.ErrTransport, budget, true, now)
	if !second.Open || second.Disposition != circuitRestoreAndFinish {
		t.Errorf("the second transport failure did not stop the run: %s",
			second.Disposition)
	}
}

// TestTheAllowanceIsNeverRefunded is what guarantees termination.
//
// The work's budget is refunded for an attempt lost to the machinery, which is
// right — the run learned nothing. A refund with no separate ceiling is an
// unbounded licence to keep asking, and rung 6 spent 165 seconds on one
// exhausted provider and was about to spend another ninety.
func TestTheAllowanceIsNeverRefunded(t *testing.T) {
	now := time.Now()
	budget := newInfrastructureBudget()
	for round := 0; round < 8; round++ {
		decideCircuit(providers.ErrTransport, budget, true, now)
	}
	if budget.AttemptsRemaining > 0 {
		t.Errorf("the allowance grew back to %d across eight failures",
			budget.AttemptsRemaining)
	}
	final := decideCircuit(providers.ErrTransport, budget, true, now)
	if !final.Open {
		t.Error("a spent allowance did not stop the run")
	}
}

// TestAuthenticationIsNotRetried covers a failure retrying cannot fix.
func TestAuthenticationIsNotRetried(t *testing.T) {
	now := time.Now()
	budget := newInfrastructureBudget()
	decision := decideCircuit(providers.ErrAuthentication, budget, true, now)
	if !decision.Open || decision.Disposition != circuitFailConfiguration {
		t.Errorf("an authentication failure was treated as transient: %s",
			decision.Disposition)
	}
	if budget.AttemptsRemaining != 1 {
		t.Error("an unretryable failure spent the transport allowance")
	}
}

// TestCancellationOutranksProviderRecovery keeps the reason honest: a run told
// to stop did not stop because the provider was unavailable.
func TestCancellationOutranksProviderRecovery(t *testing.T) {
	now := time.Now()
	decision := decideCircuit(
		errors.Join(context.Canceled, providers.ErrRetryBudgetExhausted),
		newInfrastructureBudget(), true, now)
	if decision.Disposition != circuitRecoveryRequired {
		t.Errorf("a cancelled run was dispositioned %s", decision.Disposition)
	}
	if decision.Reason != "the run was cancelled" {
		t.Errorf("the reason reads %q", decision.Reason)
	}
}

// TestTheTimeAllowanceEndsTheRetrying covers the wall-clock half: the clock
// starts at the first failure and ends the retrying once it is spent.
func TestTheTimeAllowanceEndsTheRetrying(t *testing.T) {
	now := time.Now()
	budget := newInfrastructureBudget()
	budget.AttemptsRemaining = 99
	first := decideCircuit(providers.ErrTransport, budget, true, now)
	if first.Open {
		t.Error("the first failure was not granted its retry")
	}
	decision := decideCircuit(
		providers.ErrTransport, budget, true, now.Add(time.Hour))
	if !decision.Open {
		t.Error("an expired time allowance kept retrying")
	}
}

// TestTroubleLateInARunStillGetsItsAllowance pins the deadline's anchor. The
// budget is created once at the top of the coding loop; when the deadline was
// set at creation, a run whose first provider failure came minutes in had
// already spent its whole allowance — rung 144 window 15 ended on
// "the time allowed for provider trouble is spent" at attempt 1.
func TestTroubleLateInARunStillGetsItsAllowance(t *testing.T) {
	budget := newInfrastructureBudget()
	lateFirstFailure := time.Now().Add(45 * time.Minute)
	decision := decideCircuit(
		providers.ErrTransport, budget, true, lateFirstFailure)
	if decision.Open || decision.Disposition != circuitContinue {
		t.Errorf("the run's first provider failure was not retried: open=%t %s",
			decision.Open, decision.Disposition)
	}
	if budget.Deadline.Before(lateFirstFailure) {
		t.Error("the trouble deadline predates the first trouble")
	}
}

// TestWhatIsSaidMatchesWhatIsDone is the narration rule: decide, then speak.
func TestWhatIsSaidMatchesWhatIsDone(t *testing.T) {
	finish := circuitDecision{Open: true, Disposition: circuitRestoreAndFinish,
		Reason: "the provider exhausted its own retries"}
	if said := finish.narrate(5); !strings.Contains(said, "Refinement stops here") ||
		strings.Contains(said, "Trying") {
		t.Errorf("a run that is stopping said: %s", said)
	}
	keep := circuitDecision{Open: true, Disposition: circuitRecoveryRequired,
		Reason: "the provider exhausted its own retries"}
	if said := keep.narrate(5); !strings.Contains(said, "draft is preserved") {
		t.Errorf("a run preserving a draft said: %s", said)
	}
	again := circuitDecision{Disposition: circuitContinue,
		Reason: "a transport failure, which may be transient"}
	if said := again.narrate(2); !strings.Contains(said, "Trying once more") {
		t.Errorf("a run that will retry said: %s", said)
	}
}

// TestASuccessfulTurnRenewsTheAllowance pins the refill: the no-refill rule
// guarantees termination against a dead provider, and a dead provider never
// produces a successful turn. Without the refill, one transport flap early in
// a window and one late killed the window between them although the provider
// answered every request in between — rung 145 window 2 died that way at
// attempt 3.
func TestASuccessfulTurnRenewsTheAllowance(t *testing.T) {
	now := time.Now()
	budget := newInfrastructureBudget()
	first := decideCircuit(providers.ErrTransport, budget, true, now)
	if first.Open {
		t.Fatal("the first flap opened the circuit")
	}
	// What agent_execution does after a successful provider turn.
	budget.AttemptsRemaining = 1
	budget.Deadline = time.Time{}
	budget.Consecutive = 0
	second := decideCircuit(
		providers.ErrTransport, budget, true, now.Add(30*time.Minute))
	if second.Open || second.Disposition != circuitContinue {
		t.Errorf("a flap after a successful turn was not retried: open=%t %s",
			second.Open, second.Disposition)
	}
}
