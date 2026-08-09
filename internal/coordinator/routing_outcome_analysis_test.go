package coordinator

import (
	"encoding/json"
	"testing"

	"codeflux.dev/codeflux/internal/storage"
)

func TestLAD078_RoutingOutcomeCallsObservedLowerRungConvergenceSufficiency(t *testing.T) {
	transitions := []storage.EpisodeAttemptTransition{
		routingTransition(t, 2, "adversarial-review", "terra", "sent-back", map[string]any{
			"smart_routing_mode": "shadow", "semantic_distance_policy": "proxy-v1",
			"semantic_distance": "proxy-semantic", "failure_fingerprint": "frontier-a",
			"smart_routing_recommendation": "sol", "smart_routing_actual": "terra",
		}),
		routingTransition(t, 3, "convergence", "terra", "converged", nil),
	}
	outcomes := deriveRoutingDecisionOutcomes(transitions, []string{"luna", "terra", "sol"})
	if len(outcomes) != 1 || outcomes[0].Label != routingOutcomeLowerRungSufficient {
		t.Fatalf("routing outcomes = %#v", outcomes)
	}
}

func TestLAD078_RoutingOutcomeFindsRepeatedFrontierUnderEscalation(t *testing.T) {
	transitions := []storage.EpisodeAttemptTransition{
		routingTransition(t, 1, "mutation", "terra", "sent-back", map[string]any{
			"smart_routing_mode": "shadow", "failure_fingerprint": "frontier-a",
			"smart_routing_recommendation": "sol", "smart_routing_actual": "terra",
		}),
		routingTransition(t, 2, "mutation", "terra", "escalated", map[string]any{
			"failure_fingerprint": "frontier-a",
		}),
		routingTransition(t, 3, "convergence", "sol", "converged", nil),
	}
	outcomes := deriveRoutingDecisionOutcomes(transitions, []string{"luna", "terra", "sol"})
	if len(outcomes) != 1 || outcomes[0].Label != routingOutcomeUnderEscalation {
		t.Fatalf("routing outcomes = %#v", outcomes)
	}
}

func TestLAD078_RoutingOutcomeStopsAtAChangedFrontier(t *testing.T) {
	transitions := []storage.EpisodeAttemptTransition{
		routingTransition(t, 1, "mutation", "terra", "sent-back", map[string]any{
			"smart_routing_mode": "shadow", "failure_fingerprint": "frontier-a",
			"smart_routing_recommendation": "sol", "smart_routing_actual": "terra",
		}),
		routingTransition(t, 2, "acceptance", "terra", "sent-back", map[string]any{
			"failure_fingerprint": "frontier-b",
		}),
		routingTransition(t, 3, "convergence", "terra", "converged", nil),
	}
	outcomes := deriveRoutingDecisionOutcomes(transitions, []string{"luna", "terra", "sol"})
	if len(outcomes) != 1 || outcomes[0].Label != routingOutcomeFrontierChanged {
		t.Fatalf("routing outcomes = %#v", outcomes)
	}
}

func TestLAD078_RoutingOutcomeDoesNotInventAnUnexecutedCheapRoute(t *testing.T) {
	transitions := []storage.EpisodeAttemptTransition{
		routingTransition(t, 1, "mutation", "sol", "sent-back", map[string]any{
			"smart_routing_mode": "shadow", "failure_fingerprint": "frontier-a",
			"smart_routing_recommendation": "terra", "smart_routing_actual": "sol",
		}),
		routingTransition(t, 2, "convergence", "sol", "converged", nil),
	}
	outcomes := deriveRoutingDecisionOutcomes(transitions, []string{"luna", "terra", "sol"})
	if len(outcomes) != 1 || outcomes[0].Label != routingOutcomeCounterfactualUnknown {
		t.Fatalf("routing outcomes = %#v", outcomes)
	}
}

func routingTransition(
	t *testing.T,
	attempt uint64,
	gate, rung, outcome string,
	progress map[string]any,
) storage.EpisodeAttemptTransition {
	t.Helper()
	if progress == nil {
		progress = map[string]any{}
	}
	encoded, err := json.Marshal(progress)
	if err != nil {
		t.Fatal(err)
	}
	return storage.EpisodeAttemptTransition{
		Attempt: attempt, Gate: gate, Rung: rung,
		NextRung: rung, Outcome: storage.EpisodeAttemptOutcome(outcome),
		ProgressVectorJSON: string(encoded),
	}
}
