package coordinator

import (
	"encoding/json"
	"fmt"
	"strings"

	"codeflux.dev/codeflux/internal/storage"
)

// routingOutcomeLabel is an observational classification, not a causal claim
// about a model-and-effort route that did not execute.
type routingOutcomeLabel string

const (
	routingOutcomeAgreementSuccess      routingOutcomeLabel = "agreement-success"
	routingOutcomeAgreementUnresolved   routingOutcomeLabel = "agreement-unresolved"
	routingOutcomeLowerRungSufficient   routingOutcomeLabel = "lower-rung-sufficient-observed"
	routingOutcomeUnderEscalation       routingOutcomeLabel = "under-escalation-observed"
	routingOutcomeFrontierChanged       routingOutcomeLabel = "frontier-changed-unknown"
	routingOutcomeCounterfactualUnknown routingOutcomeLabel = "counterfactual-unknown"
	routingOutcomeUnresolved            routingOutcomeLabel = "unresolved"
)

// routingDecisionOutcome joins one shadow decision to the bounded transition
// horizon that follows it. The fields describe only routes that actually ran;
// ExpectedValue and "cost saved" deliberately do not exist on this type.
type routingDecisionOutcome struct {
	Attempt            uint64
	Gate               string
	Policy             string
	SemanticDistance   string
	FailureFingerprint string
	Recommended        string
	Actual             string
	HorizonAttempt     uint64
	MaxRungObserved    string
	Label              routingOutcomeLabel
	Basis              string
}

// deriveRoutingDecisionOutcomes classifies shadow recommendations from the
// immutable attempt-transition stream. A changed frontier ends attribution:
// later convergence then says nothing specific about the earlier decision.
func deriveRoutingDecisionOutcomes(
	transitions []storage.EpisodeAttemptTransition,
	ladder []string,
) []routingDecisionOutcome {
	ranks := make(map[string]int, len(ladder))
	for index, rung := range ladder {
		ranks[rung] = index
	}
	var outcomes []routingDecisionOutcome
	for index, transition := range transitions {
		var progress map[string]any
		if json.Unmarshal([]byte(transition.ProgressVectorJSON), &progress) != nil ||
			stringFact(progress, "smart_routing_mode") != "shadow" {
			continue
		}
		outcome := routingDecisionOutcome{
			Attempt: transition.Attempt, Gate: transition.Gate,
			Policy:             stringFact(progress, "semantic_distance_policy"),
			SemanticDistance:   stringFact(progress, "semantic_distance"),
			FailureFingerprint: stringFact(progress, "failure_fingerprint"),
			Recommended:        stringFact(progress, "smart_routing_recommendation"),
			Actual:             stringFact(progress, "smart_routing_actual"),
			MaxRungObserved:    transition.Rung,
		}
		if outcome.Actual == "" {
			outcome.Actual = transition.NextRung
		}
		actualRank, actualKnown := ranks[outcome.Actual]
		recommendedRank, recommendedKnown := ranks[outcome.Recommended]
		maxRank := rungRank(ranks, transition.Rung)
		if nextRank := rungRank(ranks, transition.NextRung); nextRank > maxRank {
			maxRank = nextRank
			outcome.MaxRungObserved = transition.NextRung
		}
		converged, repeated, changed := false, false, false
		for later := index + 1; later < len(transitions); later++ {
			candidate := transitions[later]
			if candidate.Attempt < transition.Attempt {
				continue
			}
			if rank := rungRank(ranks, candidate.Rung); rank > maxRank {
				maxRank, outcome.MaxRungObserved = rank, candidate.Rung
			}
			if rank := rungRank(ranks, candidate.NextRung); rank > maxRank {
				maxRank, outcome.MaxRungObserved = rank, candidate.NextRung
			}
			outcome.HorizonAttempt = candidate.Attempt
			if candidate.Outcome == storage.EpisodeAttemptOutcomeConverged {
				converged = true
				break
			}
			var laterProgress map[string]any
			_ = json.Unmarshal([]byte(candidate.ProgressVectorJSON), &laterProgress)
			fingerprint := stringFact(laterProgress, "failure_fingerprint")
			if outcome.FailureFingerprint != "" && fingerprint == outcome.FailureFingerprint {
				repeated = true
				continue
			}
			changed = true
			break
		}
		if outcome.Recommended == outcome.Actual {
			if converged && !changed {
				outcome.Label = routingOutcomeAgreementSuccess
				outcome.Basis = "the recommended route executed and the bounded frontier converged"
			} else {
				outcome.Label = routingOutcomeAgreementUnresolved
				outcome.Basis = "recommendation and execution agreed, but this horizon does not establish convergence"
			}
		} else if !actualKnown || !recommendedKnown || recommendedRank < actualRank {
			outcome.Label = routingOutcomeCounterfactualUnknown
			outcome.Basis = "the cheaper recommendation did not execute, so its outcome is unobserved"
		} else if changed {
			outcome.Label = routingOutcomeFrontierChanged
			outcome.Basis = "the unresolved frontier changed before convergence, ending attribution"
		} else if repeated && maxRank >= recommendedRank && converged {
			outcome.Label = routingOutcomeUnderEscalation
			outcome.Basis = "the same frontier repeated below the recommendation and converged only after reaching it"
		} else if converged && maxRank < recommendedRank {
			outcome.Label = routingOutcomeLowerRungSufficient
			outcome.Basis = "the actual lower route cleared the unchanged frontier before the recommendation was used"
		} else {
			outcome.Label = routingOutcomeUnresolved
			outcome.Basis = "the bounded horizon does not establish which route was sufficient"
		}
		outcomes = append(outcomes, outcome)
	}
	return outcomes
}

func stringFact(facts map[string]any, key string) string {
	value, _ := facts[key].(string)
	return strings.TrimSpace(value)
}

func rungRank(ranks map[string]int, rung string) int {
	if rank, ok := ranks[rung]; ok {
		return rank
	}
	return -1
}

func describeRoutingDecisionOutcome(outcome routingDecisionOutcome) string {
	horizon := "open"
	if outcome.HorizonAttempt > 0 {
		horizon = fmt.Sprintf("attempt %d", outcome.HorizonAttempt)
	}
	return fmt.Sprintf(
		"attempt %d gate=%s policy=%s distance=%s shadow=%s actual=%s outcome=%s horizon=%s max=%s basis=%s",
		outcome.Attempt, outcome.Gate, outcome.Policy, outcome.SemanticDistance,
		outcome.Recommended, outcome.Actual, outcome.Label, horizon,
		outcome.MaxRungObserved, outcome.Basis,
	)
}
