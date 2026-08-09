package storage

import (
	"encoding/json"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

func TestLAD077_PipelineDecisionTelemetryRoundTripsIntoCoverageMatrix(t *testing.T) {
	repositories, task := createTaskFixture(t, 9770)
	decision := PipelineDecisionTelemetry{
		RationaleCode:     "mutation-threshold-held",
		RationaleRedacted: "19 of 20 viable mutants were killed",
		Actor:             "mechanical", CandidateModel: "gpt-5.6-terra:low",
		VerificationMethod: "mutation", EvidenceSource: "automated-validation-run",
		AssuranceStrength: "strong", Independence: "mechanically-derived",
		Claims:                 []string{"atom:matcher:failure-links", "atom:matcher:output-propagation"},
		Reproducibility:        map[string]any{"seed": 17, "policy": "mutation-v1"},
		TelemetrySchemaVersion: 1,
	}
	if _, err := repositories.RecordPipelineStageResult(t.Context(), RecordPipelineStage{
		TaskID: task.ID, Attempt: 1, Stage: pipeline.StageAtomMutation,
		State: pipeline.StateSatisfied, DetailRedacted: "mutation held",
		Evidence: map[string]any{"generated": 20, "viable": 20, "killed": 19, "survived": 1},
		Decision: decision,
	}); err != nil {
		t.Fatal(err)
	}
	records, err := repositories.ListPipelineStages(t.Context(), task.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].Decision.CandidateModel != decision.CandidateModel ||
		records[0].Decision.AssuranceStrength != "strong" || len(records[0].Decision.Claims) != 2 {
		t.Fatalf("decision telemetry did not round trip: %+v", records)
	}
	result, err := repositories.Inspect(t.Context(), InspectionQuery{
		Entity: InspectVerificationCoverage, TaskID: task.ID.String(), Limit: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Rows) != 2 {
		t.Fatalf("coverage matrix rows = %d, want 2", len(result.Rows))
	}
	if result.Rows[0].Fields["verification_method"] != "mutation" ||
		result.Rows[0].Fields["assurance_strength"] != "strong" {
		t.Fatalf("coverage matrix lost method/strength: %+v", result.Rows[0].Fields)
	}
}

func TestLAD077_AttemptTransitionRetainsRoutingRationaleAndProgressVector(t *testing.T) {
	repositories, task := createTaskFixture(t, 9780)
	episode := mustOpenEpisode(t, repositories, 9783,
		testProjectID(t, 9780), testRepositoryID(t, 9781), task)
	failure := "one semantic obligation remains unresolved"
	recorded, err := repositories.RecordEpisodeAttemptTransition(t.Context(), RecordEpisodeAttemptTransition{
		ID: "lad077-transition", EpisodeID: episode.ID, Attempt: 2,
		Gate: "atom-mutation", NormalizedFailure: &failure,
		Rung: "gpt-5.6-terra:low", Outcome: EpisodeAttemptOutcomeEscalated,
		IdempotencyKey:           "lad077-transition-key",
		RoutingRationaleRedacted: "the structured frontier stopped shrinking",
		RoutingActor:             "mechanical",
		NextRung:                 "gpt-5.6-sol:low",
		ProgressVector: map[string]any{
			"unresolved_obligations": 1, "mutation_failures": 1,
			"repeat_count": 2, "semantic_distance": "unknown",
		}, TelemetrySchemaVersion: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if recorded.NextRung != "gpt-5.6-sol:low" || recorded.RoutingActor != "mechanical" {
		t.Fatalf("routing metadata = %+v", recorded)
	}
	var vector map[string]any
	if err := json.Unmarshal([]byte(recorded.ProgressVectorJSON), &vector); err != nil {
		t.Fatal(err)
	}
	if vector["semantic_distance"] != "unknown" || vector["repeat_count"] != float64(2) {
		t.Fatalf("progress vector = %#v", vector)
	}
}
