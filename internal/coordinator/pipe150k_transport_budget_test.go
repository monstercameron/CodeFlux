package coordinator

import (
	"context"
	"fmt"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/providers"
)

// --- PIPE-150k: codex transport trouble is waited out, not ruled fatal ---
//
// Rung 151 pass 31 died on two consecutive stream disconnects, pass 36 on
// two three-failure streaks, pass 37 on five in a row — all with 90%+ of
// the codex plan unused. The operator's directive (2026-08-22) ends the
// allowance arms race: on codex-exec every transport-class failure backs
// off and retries indefinitely; only cancellation and configuration rule,
// and termination belongs to the external wall clock. The API transport's
// shipped one-retry sizing is untouched.

func pipe150kTransportFailure() error {
	return fmt.Errorf("agent fixed model turn: %w", providers.ErrTransport)
}

func TestPIPE150k_CodexTransportTroubleNeverOpensTheCircuit(t *testing.T) {
	t.Setenv(ModelTransportEnvironment, "codex-exec")
	budget := newInfrastructureBudget()
	start := time.Now()
	previous := time.Duration(0)
	for dud := 1; dud <= 10; dud++ {
		decision := decideCircuit(pipe150kTransportFailure(), budget, false,
			start.Add(time.Duration(dud)*time.Minute))
		if decision.Open {
			t.Fatalf("consecutive failure %d opened the circuit: %+v — the "+
				"directive is to wait transport trouble out", dud, decision)
		}
		if decision.RetryAfter < previous {
			t.Fatalf("backoff shrank from %s to %s at failure %d",
				previous, decision.RetryAfter, dud)
		}
		previous = decision.RetryAfter
	}
	if previous != 2*time.Minute {
		t.Fatalf("ten consecutive failures should sit at the two-minute "+
			"ceiling, got %s", previous)
	}
}

func TestPIPE150k_CodexBackoffDoublesFromFiveSecondsToTwoMinutes(t *testing.T) {
	want := []time.Duration{5 * time.Second, 10 * time.Second,
		20 * time.Second, 40 * time.Second, 80 * time.Second,
		2 * time.Minute, 2 * time.Minute}
	for index, expected := range want {
		if got := codexTransportBackoff(index + 1); got != expected {
			t.Fatalf("backoff(%d) = %s, want %s", index+1, got, expected)
		}
	}
}

func TestPIPE150k_CancellationAndConfigurationStillRuleOnCodex(t *testing.T) {
	t.Setenv(ModelTransportEnvironment, "codex-exec")
	budget := newInfrastructureBudget()
	cancelled := decideCircuit(
		fmt.Errorf("turn: %w", context.Canceled), budget, false, time.Now())
	if !cancelled.Open || cancelled.Disposition != circuitRecoveryRequired {
		t.Fatalf("cancellation must still stop a codex run: %+v", cancelled)
	}
	refused := decideCircuit(
		fmt.Errorf("turn: %w", providers.ErrAuthentication),
		budget, false, time.Now())
	if !refused.Open || refused.Disposition != circuitFailConfiguration {
		t.Fatalf("bad credentials must still fail a codex run outright — "+
			"no backoff retries a wrong key into working: %+v", refused)
	}
}

func TestPIPE150k_TheAPITransportAllowanceIsUnchanged(t *testing.T) {
	t.Setenv(ModelTransportEnvironment, "")
	budget := newInfrastructureBudget()
	if budget.AttemptsRemaining != 1 {
		t.Fatalf("API allowance = %d, want the shipped 1",
			budget.AttemptsRemaining)
	}
	start := time.Now()
	if decision := decideCircuit(
		pipe150kTransportFailure(), budget, false, start,
	); decision.Open {
		t.Fatalf("the API transport's single outer retry is gone: %+v", decision)
	}
	if !budget.Deadline.Equal(start.Add(25 * time.Second)) {
		t.Fatalf("the API trouble window moved: deadline %s from %s",
			budget.Deadline, start)
	}
	if decision := decideCircuit(
		pipe150kTransportFailure(), budget, false, start.Add(time.Second),
	); !decision.Open {
		t.Fatal("the API transport's second consecutive dud must still rule")
	}
}
