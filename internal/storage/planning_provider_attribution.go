package storage

import (
	"context"
	"sort"
	"strings"
)

// PlanningProviderAttemptAttribution classifies physical provider attempts by
// the planning outcome they funded. It prevents a successful transport call
// whose structured answer was rejected from being counted as productive work.
type PlanningProviderAttemptAttribution struct {
	Category string
	Count    int
}

func (repositories *Repositories) ListPlanningProviderAttemptAttribution(ctx context.Context, runID string) ([]PlanningProviderAttemptAttribution, error) {
	rows, err := repositories.database.sql.QueryContext(ctx, `
		SELECT attempt.state, coalesce(attempt.error_class,''),
		       coalesce(turn.state,''), coalesce(turn.decode_result,''),
		       coalesce(turn.semantic_result,''), coalesce(turn.repair_review_id,'')
		FROM provider_request_attempts AS attempt
		JOIN provider_logical_requests AS request ON request.id=attempt.logical_request_id
		LEFT JOIN planning_response_provenance AS provenance
		       ON provenance.provider_request_id=request.id
		LEFT JOIN planning_phase_turns AS turn ON turn.id=provenance.phase_turn_id
		WHERE request.run_id=?
		ORDER BY request.created_at_unix_micros, attempt.attempt_number`, strings.TrimSpace(runID))
	if err != nil {
		return nil, classify("list planning provider attempt attribution", err)
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var attemptState, errorClass, turnState, decodeResult, semanticResult, repairReviewID string
		if err := rows.Scan(&attemptState, &errorClass, &turnState, &decodeResult, &semanticResult, &repairReviewID); err != nil {
			return nil, classify("scan planning provider attempt attribution", err)
		}
		category := "transport-" + errorClass
		switch {
		case attemptState == string(ProviderRequestAttemptSucceeded) && repairReviewID != "":
			category = "hostile-repair"
		case attemptState == string(ProviderRequestAttemptSucceeded) && decodeResult == "rejected":
			category = "schema-rejection"
		case attemptState == string(ProviderRequestAttemptSucceeded) && (semanticResult == "rejected" || turnState == "rejected"):
			category = "model-invalid"
		case attemptState == string(ProviderRequestAttemptSucceeded) && turnState != "":
			category = "successful-planning"
		case attemptState == string(ProviderRequestAttemptSucceeded):
			category = "hostile-review-or-control"
		case errorClass == "timeout":
			category = "timeout"
		case attemptState == string(ProviderRequestAttemptCancelled):
			category = "cancelled"
		case attemptState == string(ProviderRequestAttemptOutcomeUnknown):
			category = "outcome-unknown"
		case errorClass == "":
			category = "transport-unknown"
		}
		counts[category]++
	}
	if err := rows.Err(); err != nil {
		return nil, classify("iterate planning provider attempt attribution", err)
	}
	result := make([]PlanningProviderAttemptAttribution, 0, len(counts))
	for category, count := range counts {
		result = append(result, PlanningProviderAttemptAttribution{Category: category, Count: count})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Category < result[j].Category })
	return result, nil
}
