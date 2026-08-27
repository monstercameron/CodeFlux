package coordinator

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAUDIT019_ModelChangesAreNarratedAndApprovalGated records what the ladder
// actually does today, for AUDIT-019 (M12-051, M12-052, M12-G04).
//
// M12-G04 states that provider switching never occurs without explicit user
// authority. providers.ValidateProviderSwitch exists to enforce that and has
// no production caller, so the gate is currently true for a different reason
// than the one it claims: the escalation ladder is the only production path
// that changes the model, and it is governed by narration and an
// approval-required rung list rather than by a bound authority record.
//
// That distinction matters. Narration tells a person what happened; a bound
// authority record is what lets a later reader confirm the exact identities a
// person approved. This test pins the current arrangement so a change to it is
// visible, and does not pretend the stronger property holds.
func TestAUDIT019_ModelChangesAreNarratedAndApprovalGated(t *testing.T) {
	source := readCoordinatorSource(t, "agent_execution.go")

	// The escalation site must keep both controls. The governed variable is
	// nextModel now, which folds decision.Routed, decision.Escalated, and
	// the project's per-gate rung pins into ONE value -- so the approval
	// gate covers family routing and pinned stages too, not only classic
	// escalation, which is strictly more of the property this test pins.
	if !strings.Contains(source, "execution.settings.NeedsApproval(nextModel)") {
		t.Error("escalation no longer consults the approval-required rung list, " +
			"so a run could climb to a rung the person gated")
	}
	if !strings.Contains(source, "execution.escalate(nextModel)") {
		t.Fatal("the escalation site has moved; re-check what governs a model change")
	}
	// The change is stated to the person rather than made quietly.
	if !strings.Contains(source, "execution.say(ctx, scope, events.KindMessageFinal, decision.Why)") {
		t.Error("a model change is no longer narrated, so it would be silent")
	}
}

// TestAUDIT019_ProviderRecoveryDecisionServiceCallsBothPreviouslyUnwiredSymbols
// closes the half of AUDIT-019's finding that was about production callers.
//
// The prior state of this test (before AUDIT-019's ProviderRecoveryDecisionService
// existed) pinned that ValidateProviderSwitch and NewProviderRecoveryService
// had zero production callers anywhere in internal/ or cmd/. That is no
// longer true: provider_recovery_decision.go's ProviderRecoveryDecisionService
// constructs a *ProviderRecoveryService (OfferRecovery) and calls
// providers.ValidateProviderSwitch (SwitchProvider) as the gate before ever
// persisting a switch decision. This test asserts that call site exists by
// name, so a future refactor that quietly drops either call is caught here
// rather than silently reopening the finding.
func TestAUDIT019_ProviderRecoveryDecisionServiceCallsBothPreviouslyUnwiredSymbols(t *testing.T) {
	source := readCoordinatorSource(t, "provider_recovery_decision.go")
	if !strings.Contains(source, "NewProviderRecoveryService(store)") {
		t.Error("ProviderRecoveryDecisionService no longer constructs a " +
			"ProviderRecoveryService; OfferRecovery would have nothing to delegate to")
	}
	if !strings.Contains(source, "providers.ValidateProviderSwitch(") {
		t.Error("ProviderRecoveryDecisionService no longer calls " +
			"ValidateProviderSwitch; a switch could be recorded without an authority gate")
	}
}

// TestAUDIT019_LiveExhaustionPathDoesNotYetCallRecoveryDecisions states the
// gap that remains, plainly, rather than leaving it to be rediscovered.
//
// ProviderRecoveryDecisionService (provider_recovery_decision.go) makes
// retry, resume, and explicit-switch expressible and durably authority-bound,
// but agent_execution.go's live attempt loop -- the code that actually
// observes providers.ErrRetryBudgetExhausted during a run -- does not call
// it. That file is reserved for a single wiring packet outside this one's
// scope (see TODOS.md's fan-out rules); today it narrates the retry
// exhaustion and moves on to the next attempt, exactly as
// TestAUDIT019_ModelChangesAreNarratedAndApprovalGated above pins for the
// escalation ladder. When this assertion starts failing, it means the live
// loop has been wired to call OfferRecovery, and this comment (and AUDIT-019)
// can be closed.
func TestAUDIT019_LiveExhaustionPathDoesNotYetCallRecoveryDecisions(t *testing.T) {
	source := readCoordinatorSource(t, "agent_execution.go")
	if strings.Contains(source, "ProviderRecoveryDecisionService") ||
		strings.Contains(source, ".OfferRecovery(") {
		t.Error("agent_execution.go now references the recovery decision " +
			"service. AUDIT-019's live-wiring gap is closed: update this test " +
			"and the ticket rather than deleting the assertion.")
	}
	if !strings.Contains(source, "errors.Is(runErr, providers.ErrRetryBudgetExhausted)") {
		t.Fatal("the retry-exhaustion absorption site has moved; " +
			"re-check what the live loop actually does on exhaustion")
	}
}

func readCoordinatorSource(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(
		repositoryRootForCoordinatorTest(t), "internal", "coordinator", name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(content)
}

func repositoryRootForCoordinatorTest(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("repository root %q has no go.mod: %v", root, err)
	}
	return root
}
