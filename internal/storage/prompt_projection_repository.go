package storage

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
)

const MaximumPromptProjectionEvidenceBytes = 32 << 10

// RecordPromptProjection is bounded evidence of the semantic model input
// assembled immediately before one provider turn.
type RecordPromptProjection struct {
	ID                     string
	TaskID                 domain.TaskID
	RunID                  domain.RunID
	Round                  uint32
	ProviderAdapter        string
	ProviderAdapterVersion string
	ModelIdentifier        string
	ModelRevision          string
	TaskGoalBytes          int
	RepositoryContextBytes int
	PlanBytes              int
	FactualEventsBytes     int
	ToolSchemasBytes       int
	PreviousResultsBytes   int
	TotalProjectionBytes   int
	ProjectionSHA256       string
	ProjectionRedactedJSON string
}

func (repositories *Repositories) RecordPromptProjection(
	ctx context.Context,
	input RecordPromptProjection,
) error {
	if repositories == nil || repositories.database == nil {
		return errors.New("record prompt projection: repository is unavailable")
	}
	for _, value := range []string{input.ID, input.ProviderAdapter,
		input.ProviderAdapterVersion, input.ModelIdentifier, input.ModelRevision} {
		if strings.TrimSpace(value) != value || value == "" || len(value) > 255 {
			return errors.New("record prompt projection: identity field is invalid")
		}
	}
	if input.TaskID.IsZero() || input.RunID.IsZero() || input.Round == 0 ||
		len(input.ProjectionSHA256) != 64 ||
		strings.Trim(input.ProjectionSHA256, "0123456789abcdef") != "" ||
		!json.Valid([]byte(input.ProjectionRedactedJSON)) ||
		len(input.ProjectionRedactedJSON) > MaximumPromptProjectionEvidenceBytes {
		return errors.New("record prompt projection: evidence is invalid")
	}
	counts := []int{input.TaskGoalBytes, input.RepositoryContextBytes,
		input.PlanBytes, input.FactualEventsBytes, input.ToolSchemasBytes,
		input.PreviousResultsBytes, input.TotalProjectionBytes}
	for _, count := range counts {
		if count < 0 {
			return errors.New("record prompt projection: byte count is invalid")
		}
	}
	_, micros := repositories.timestamp()
	_, err := repositories.database.sql.ExecContext(ctx,
		`INSERT INTO agent_prompt_projections (
			id, task_id, run_id, round, provider_adapter,
			provider_adapter_version, model_identifier, model_revision,
			task_goal_bytes, repository_context_bytes, plan_bytes,
			factual_events_bytes, tool_schemas_bytes, previous_results_bytes,
			total_projection_bytes, projection_sha256,
			projection_redacted_json, created_at_unix_micros
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		input.ID, input.TaskID, input.RunID, input.Round, input.ProviderAdapter,
		input.ProviderAdapterVersion, input.ModelIdentifier, input.ModelRevision,
		input.TaskGoalBytes, input.RepositoryContextBytes, input.PlanBytes,
		input.FactualEventsBytes, input.ToolSchemasBytes, input.PreviousResultsBytes,
		input.TotalProjectionBytes, input.ProjectionSHA256,
		input.ProjectionRedactedJSON, micros)
	if err != nil {
		return repositoryWriteError("record prompt projection", err)
	}
	return nil
}
