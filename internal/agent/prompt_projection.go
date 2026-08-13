package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

const maximumPromptProjectionEvidenceBytes = 32 << 10

func promptProjectionOf(input ModelInput) (PromptProjectionRecord, error) {
	component := func(value any) ([]byte, error) { return json.Marshal(value) }
	goal, err := component(input.TaskGoal)
	if err != nil {
		return PromptProjectionRecord{}, err
	}
	repository, err := component(input.RepositoryContext)
	if err != nil {
		return PromptProjectionRecord{}, err
	}
	plan, err := component(input.Plan)
	if err != nil {
		return PromptProjectionRecord{}, err
	}
	facts, err := component(input.FactualEvents)
	if err != nil {
		return PromptProjectionRecord{}, err
	}
	tools, err := component(input.ApprovedTools)
	if err != nil {
		return PromptProjectionRecord{}, err
	}
	previous, err := component(input.PreviousResults)
	if err != nil {
		return PromptProjectionRecord{}, err
	}
	complete, err := json.Marshal(struct {
		TaskGoal          string
		RepositoryContext []RepositoryContextItem
		Plan              PlanProjection
		FactualEvents     []FactualEvent
		ApprovedTools     any
		PreviousResults   []ToolFeedback
	}{input.TaskGoal, input.RepositoryContext, input.Plan, input.FactualEvents,
		input.ApprovedTools, input.PreviousResults})
	if err != nil {
		return PromptProjectionRecord{}, err
	}
	digest := sha256.Sum256(complete)

	type contextSummary struct {
		Path, ContentSHA256 string
		Bytes               int
	}
	contexts := make([]contextSummary, 0, len(input.RepositoryContext))
	for _, item := range input.RepositoryContext {
		contexts = append(contexts, contextSummary{item.Path, item.ContentSHA256,
			len(item.ContentRedacted)})
	}
	type toolSummary struct {
		Name        string
		SchemaBytes int
	}
	toolNames := make([]toolSummary, 0, len(input.ApprovedTools))
	for _, tool := range input.ApprovedTools {
		toolNames = append(toolNames, toolSummary{tool.Name, len(tool.InputSchema)})
	}
	evidence, err := json.Marshal(struct {
		CapturePhase    string           `json:"capture_phase"`
		Context         []contextSummary `json:"repository_context"`
		PlanRevision    uint64           `json:"plan_revision"`
		PlanSteps       int              `json:"plan_steps"`
		FactualEvents   int              `json:"factual_events"`
		Tools           []toolSummary    `json:"tools"`
		PreviousResults int              `json:"previous_results"`
	}{"prepared-before-provider-dispatch", contexts, input.Plan.Revision, len(input.Plan.Steps), len(input.FactualEvents),
		toolNames, len(input.PreviousResults)})
	if err != nil {
		return PromptProjectionRecord{}, err
	}
	if len(evidence) > maximumPromptProjectionEvidenceBytes {
		evidence = []byte(`{"truncated":true}`)
	}
	return PromptProjectionRecord{
		TaskID: input.TaskID, RunID: input.RunID, Round: input.Round, Model: input.Model,
		TaskGoalBytes: len(goal), RepositoryContextBytes: len(repository),
		PlanBytes: len(plan), FactualEventsBytes: len(facts), ToolSchemasBytes: len(tools),
		PreviousResultsBytes: len(previous), TotalProjectionBytes: len(complete),
		ProjectionSHA256:       hex.EncodeToString(digest[:]),
		ProjectionRedactedJSON: string(evidence),
	}, nil
}
