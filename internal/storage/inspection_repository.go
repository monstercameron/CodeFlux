package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// InspectionEntity names one domain entity a developer may inspect (M22-118).
//
// The set is closed and each entry maps to a fixed, parameterised query. There
// is no free-text SQL door: an inspection tool that accepted arbitrary SQL
// would be a way to mutate the durable store by accident, and the plan
// forbids manual database mutation as a way of making a flow work.
type InspectionEntity string

const (
	InspectTask                     InspectionEntity = "task"
	InspectRun                      InspectionEntity = "run"
	InspectEvent                    InspectionEntity = "event"
	InspectApproval                 InspectionEntity = "approval"
	InspectCheckpoint               InspectionEntity = "checkpoint"
	InspectPlan                     InspectionEntity = "plan"
	InspectMemory                   InspectionEntity = "memory-artifact"
	InspectGraph                    InspectionEntity = "graph-revision"
	InspectAtomImplementation       InspectionEntity = "atom-implementation"
	InspectAtomSemanticContract     InspectionEntity = "atom-semantic-contract"
	InspectPipelineStageDecision    InspectionEntity = "pipeline-stage-decision"
	InspectAttemptTransition        InspectionEntity = "attempt-transition"
	InspectAgentToolResult          InspectionEntity = "agent-tool-result"
	InspectPlanningGraph            InspectionEntity = "planning-graph"
	InspectPlanningPhaseTurn        InspectionEntity = "planning-phase-turn"
	InspectPlanningPhaseReview      InspectionEntity = "planning-phase-review"
	InspectPlanningHostileReview    InspectionEntity = "planning-hostile-review"
	InspectPlanningReviewResolution InspectionEntity = "planning-review-resolution"
	InspectPlanningGateAnnotation   InspectionEntity = "planning-gate-annotation"
	InspectVerificationCoverage     InspectionEntity = "verification-coverage"
	InspectProjectLessonKey         InspectionEntity = "project-lesson-key-observation"
)

// AllInspectionEntities returns every inspectable entity.
func AllInspectionEntities() []InspectionEntity {
	return []InspectionEntity{
		InspectTask, InspectRun, InspectEvent, InspectApproval,
		InspectCheckpoint, InspectPlan, InspectMemory, InspectGraph,
		InspectAtomImplementation, InspectAtomSemanticContract,
		InspectPipelineStageDecision, InspectAttemptTransition,
		InspectAgentToolResult,
		InspectPlanningGraph, InspectPlanningPhaseTurn,
		InspectPlanningPhaseReview, InspectPlanningHostileReview,
		InspectPlanningReviewResolution, InspectPlanningGateAnnotation,
		InspectVerificationCoverage, InspectProjectLessonKey,
	}
}

// Valid reports whether an entity is one of the declared set.
func (entity InspectionEntity) Valid() bool {
	for _, candidate := range AllInspectionEntities() {
		if candidate == entity {
			return true
		}
	}
	return false
}

// InspectionQuery is one read-only request (M22-118).
type InspectionQuery struct {
	Entity InspectionEntity
	// ID scopes to one entity. Empty lists within the other filters.
	ID string
	// TaskID scopes event, approval, checkpoint, and plan queries.
	TaskID string
	// RunID scopes adaptive-planning records to their exact owning run. It is
	// deliberately not inferred from task or timestamps because one task may
	// retain multiple runs.
	RunID string
	// FromSequence and ToSequence bound an event query.
	FromSequence uint64
	ToSequence   uint64
	// AtRevision selects one revision of a versioned entity. Zero means the
	// current one.
	AtRevision uint64
	// IncludeLineage follows derived-from relationships for a memory artifact.
	IncludeLineage bool
	// IncludeInvalidated includes entities that have been invalidated. They
	// are excluded by default, because an invalidated item presented beside
	// live ones is how a stale fact gets believed.
	IncludeInvalidated bool
	// Limit bounds the result. It is required: an unbounded inspection of a
	// long-running project's events will not fit on a screen or in memory.
	Limit int
}

// MaximumInspectionLimit bounds any single inspection.
const MaximumInspectionLimit = 500

// Validate rejects an unusable query.
func (query InspectionQuery) Validate() error {
	if !query.Entity.Valid() {
		return fmt.Errorf("unknown inspection entity %q", query.Entity)
	}
	if query.Limit <= 0 {
		return errors.New("an inspection requires an explicit limit")
	}
	if query.Limit > MaximumInspectionLimit {
		return fmt.Errorf("inspection limit %d exceeds the maximum of %d",
			query.Limit, MaximumInspectionLimit)
	}
	if query.ToSequence != 0 && query.FromSequence > query.ToSequence {
		return errors.New("inspection sequence range ends before it starts")
	}
	if query.Entity != InspectEvent && (query.FromSequence != 0 || query.ToSequence != 0) {
		return fmt.Errorf("a sequence range is only meaningful for events, not %q", query.Entity)
	}
	if query.IncludeLineage && query.Entity != InspectMemory {
		return fmt.Errorf("lineage is only meaningful for memory artifacts, not %q", query.Entity)
	}
	return nil
}

// InspectionRow is one returned record.
//
// Values are strings because an inspection is for reading, not for computing:
// returning typed values would invite a caller to build logic on them, and the
// point of this surface is that nothing depends on it.
type InspectionRow struct {
	Fields map[string]string
}

// InspectionResult is a bounded read-only answer.
type InspectionResult struct {
	Entity InspectionEntity
	Rows   []InspectionRow
	// Truncated reports the limit was reached. Without it a caller cannot tell
	// a complete answer from a clipped one.
	Truncated bool
}

// Inspect runs one read-only inspection (M22-118).
//
// Every query is a fixed statement with bound parameters, executed on a
// read-only path. The method never writes, and there is no code path here that
// could.
func (repositories *Repositories) Inspect(
	ctx context.Context,
	query InspectionQuery,
) (InspectionResult, error) {
	if err := query.Validate(); err != nil {
		return InspectionResult{}, err
	}
	statement, arguments, columns, err := inspectionStatement(query)
	if err != nil {
		return InspectionResult{}, err
	}
	// One extra row is requested so truncation is detectable rather than
	// guessed from a full page.
	arguments = append(arguments, query.Limit+1)

	rows, err := repositories.database.sql.QueryContext(ctx, statement, arguments...)
	if err != nil {
		return InspectionResult{}, classify("run inspection", err)
	}
	defer func() { _ = rows.Close() }()

	result := InspectionResult{Entity: query.Entity}
	for rows.Next() {
		if len(result.Rows) == query.Limit {
			result.Truncated = true
			break
		}
		values := make([]any, len(columns))
		holders := make([]sql.NullString, len(columns))
		for index := range columns {
			values[index] = &holders[index]
		}
		if err := rows.Scan(values...); err != nil {
			return InspectionResult{}, classify("scan inspection row", err)
		}
		fields := make(map[string]string, len(columns))
		for index, column := range columns {
			if holders[index].Valid {
				fields[column] = holders[index].String
				continue
			}
			// A null is reported as an explicit unknown rather than an empty
			// string, so a reader never mistakes "not recorded" for "empty".
			fields[column] = "(null)"
		}
		result.Rows = append(result.Rows, InspectionRow{Fields: fields})
	}
	if err := rows.Err(); err != nil {
		return InspectionResult{}, classify("iterate inspection rows", err)
	}
	return result, nil
}

func inspectionStatement(query InspectionQuery) (string, []any, []string, error) {
	switch query.Entity {
	case InspectTask:
		columns := []string{"id", "thread_id", "state", "risk_level", "revision", "created_at_unix_micros"}
		statement := `SELECT id, thread_id, state, risk_level, revision, created_at_unix_micros
			FROM tasks WHERE (? = '' OR id = ?) ORDER BY created_at_unix_micros DESC LIMIT ?`
		return statement, []any{query.ID, query.ID}, columns, nil

	case InspectRun:
		columns := []string{"id", "task_id", "state", "created_at_unix_micros"}
		statement := `SELECT id, task_id, state, created_at_unix_micros
			FROM runs WHERE (? = '' OR id = ?) AND (? = '' OR task_id = ?)
			ORDER BY created_at_unix_micros DESC LIMIT ?`
		return statement, []any{query.ID, query.ID, query.TaskID, query.TaskID}, columns, nil

	case InspectEvent:
		columns := []string{"id", "task_id", "sequence", "event_type", "created_at_unix_micros"}
		statement := `SELECT id, task_id, sequence, event_type, created_at_unix_micros
			FROM task_events
			WHERE (? = '' OR task_id = ?)
			  AND (? = 0 OR sequence >= ?)
			  AND (? = 0 OR sequence <= ?)
			ORDER BY task_id, sequence LIMIT ?`
		return statement, []any{
			query.TaskID, query.TaskID,
			query.FromSequence, query.FromSequence,
			query.ToSequence, query.ToSequence,
		}, columns, nil

	case InspectApproval:
		columns := []string{"id", "task_id", "state", "scope", "revision", "requested_at_unix_micros"}
		statement := `SELECT id, task_id, state, scope, revision, requested_at_unix_micros
			FROM approvals WHERE (? = '' OR id = ?) AND (? = '' OR task_id = ?)
			ORDER BY requested_at_unix_micros DESC LIMIT ?`
		return statement, []any{query.ID, query.ID, query.TaskID, query.TaskID}, columns, nil

	case InspectCheckpoint:
		columns := []string{"id", "task_id", "created_at_unix_micros"}
		statement := `SELECT id, task_id, created_at_unix_micros
			FROM checkpoints WHERE (? = '' OR id = ?) AND (? = '' OR task_id = ?)
			ORDER BY created_at_unix_micros DESC LIMIT ?`
		return statement, []any{query.ID, query.ID, query.TaskID, query.TaskID}, columns, nil

	case InspectPlan:
		columns := []string{"task_id", "revision", "created_at_unix_micros"}
		statement := `SELECT task_id, revision, created_at_unix_micros
			FROM agent_plan_revisions
			WHERE (? = '' OR task_id = ?) AND (? = 0 OR revision = ?)
			ORDER BY task_id, revision DESC LIMIT ?`
		return statement, []any{
			query.TaskID, query.TaskID, query.AtRevision, query.AtRevision,
		}, columns, nil

	case InspectMemory:
		columns := []string{"id", "artifact_id", "revision_number", "maturity"}
		if query.IncludeLineage {
			// Lineage follows derived_from, the SEMANTIC dependency edge, not
			// influenced_by: an invalidated ancestor quarantines everything
			// derived from it, so those descendants are what a reader
			// inspecting one artifact actually needs to see. The edge is keyed
			// by artifact, so ID is read as an artifact identity here.
			statement := `WITH RECURSIVE lineage(artifact_id) AS (
					SELECT id FROM memory_artifacts WHERE id = ?
					UNION
					SELECT edge.artifact_id
					FROM memory_artifact_derived_from AS edge
					JOIN lineage ON lineage.artifact_id = edge.ancestor_artifact_id
				)
				SELECT revisions.id, revisions.artifact_id,
				       revisions.revision_number, revisions.maturity
				FROM memory_artifact_revisions AS revisions
				JOIN lineage ON lineage.artifact_id = revisions.artifact_id
				WHERE (? = 1 OR revisions.maturity != 'invalidated')
				ORDER BY revisions.artifact_id, revisions.revision_number LIMIT ?`
			return statement, []any{query.ID, boolToInt(query.IncludeInvalidated)}, columns, nil
		}
		statement := `SELECT id, artifact_id, revision_number, maturity
			FROM memory_artifact_revisions
			WHERE (? = '' OR id = ?)
			  AND (? = 0 OR revision_number = ?)
			  AND (? = 1 OR maturity != 'invalidated')
			ORDER BY artifact_id, revision_number DESC LIMIT ?`
		return statement, []any{
			query.ID, query.ID, query.AtRevision, query.AtRevision,
			boolToInt(query.IncludeInvalidated),
		}, columns, nil

	case InspectGraph:
		columns := []string{"id", "graph_id", "revision", "created_at_unix_micros"}
		statement := `SELECT id, graph_id, revision, created_at_unix_micros
			FROM graph_revisions
			WHERE (? = '' OR id = ?) AND (? = 0 OR revision = ?)
			ORDER BY graph_id, revision DESC LIMIT ?`
		return statement, []any{
			query.ID, query.ID, query.AtRevision, query.AtRevision,
		}, columns, nil

	case InspectAtomImplementation:
		columns := []string{
			"id", "project_id", "documentation_revision_id", "atom_id",
			"atom_version_number", "source_artifact_id", "declaration_name",
			"language", "implementation_hash", "created_at_unix_micros",
		}
		statement := `SELECT id, project_id, documentation_revision_id, atom_id,
			atom_version_number, source_artifact_id, declaration_name, language,
			implementation_hash, created_at_unix_micros
			FROM atom_implementations
			WHERE (? = '' OR id = ? OR documentation_revision_id = ?)
			ORDER BY created_at_unix_micros DESC, id LIMIT ?`
		return statement, []any{query.ID, query.ID, query.ID}, columns, nil

	case InspectAtomSemanticContract:
		columns := []string{
			"documentation_revision_id", "project_id", "source_artifact_id",
			"implementation_hash", "schema_version", "facts_hash",
			"derived_properties_hash", "derivation_algorithm_version",
			"created_at_unix_micros",
		}
		statement := `SELECT documentation_revision_id, project_id,
			source_artifact_id, implementation_hash, schema_version, facts_hash,
			derived_properties_hash, derivation_algorithm_version,
			created_at_unix_micros
			FROM atom_semantic_contracts
			WHERE (? = '' OR documentation_revision_id = ?)
			ORDER BY created_at_unix_micros DESC, documentation_revision_id LIMIT ?`
		return statement, []any{query.ID, query.ID}, columns, nil

	case InspectPipelineStageDecision:
		columns := []string{
			"id", "task_id", "attempt", "stage_number", "stage_name", "state",
			"rationale_code", "decision_rationale_redacted", "decision_actor",
			"candidate_model", "verification_method", "evidence_source",
			"assurance_strength", "independence", "claims_json",
			"evidence_json", "started_at_unix_micros", "finished_at_unix_micros",
			"elapsed_measured", "duration_micros", "reproducibility_json",
			"telemetry_schema_version",
		}
		statement := `SELECT id, task_id, attempt, stage_number, stage_name, state,
			rationale_code, decision_rationale_redacted, decision_actor,
			candidate_model, verification_method, evidence_source,
			assurance_strength, independence, claims_json,
			evidence_json, started_at_unix_micros, finished_at_unix_micros,
			elapsed_measured,
			CASE WHEN elapsed_measured = 1
				THEN finished_at_unix_micros - started_at_unix_micros
				ELSE NULL END,
			reproducibility_json, telemetry_schema_version
			FROM pipeline_stage_records
			WHERE (? = '' OR id = ?) AND (? = '' OR task_id = ?)
			ORDER BY finished_at_unix_micros DESC, stage_number LIMIT ?`
		return statement, []any{query.ID, query.ID, query.TaskID, query.TaskID}, columns, nil

	case InspectAttemptTransition:
		columns := []string{
			"id", "episode_id", "attempt", "ordinal", "gate", "normalized_failure", "rung", "outcome",
			"routing_rationale_redacted", "routing_actor", "next_rung", "progress_vector_json",
			"telemetry_schema_version", "recorded_at_unix_micros",
		}
		statement := `SELECT transition.id, transition.episode_id, transition.attempt,
			transition.ordinal, transition.gate, transition.normalized_failure,
			transition.rung, transition.outcome,
			transition.routing_rationale_redacted, transition.routing_actor, transition.next_rung,
			transition.progress_vector_json, transition.telemetry_schema_version,
			transition.recorded_at_unix_micros
			FROM episode_attempt_transitions AS transition
			JOIN episodes ON episodes.id = transition.episode_id
			WHERE (? = '' OR transition.id = ?) AND (? = '' OR episodes.task_id = ?)
			  AND (? = '' OR EXISTS (SELECT 1 FROM runs WHERE runs.id = ? AND runs.task_id = episodes.task_id))
			ORDER BY transition.recorded_at_unix_micros DESC, transition.attempt DESC, transition.ordinal DESC LIMIT ?`
		return statement, []any{query.ID, query.ID, query.TaskID, query.TaskID, query.RunID, query.RunID}, columns, nil

	case InspectAgentToolResult:
		columns := []string{
			"id", "task_id", "run_id", "plan_revision", "plan_step_id",
			"model_request_id", "tool_name", "tool_schema_version",
			"arguments_redacted_json", "state", "result_redacted_json",
			"created_at_unix_micros",
		}
		statement := `SELECT result.id, request.task_id, request.run_id,
			request.plan_revision, request.plan_step_id, request.model_request_id,
			request.tool_name, request.tool_schema_version,
			request.arguments_redacted_json, result.state,
			result.result_redacted_json, result.created_at_unix_micros
			FROM agent_tool_results AS result
			JOIN agent_tool_requests AS request ON request.id = result.tool_request_id
			WHERE (? = '' OR result.id = ?) AND (? = '' OR request.task_id = ?)
			  AND (? = '' OR request.run_id = ?)
			ORDER BY result.created_at_unix_micros, result.id LIMIT ?`
		return statement, []any{query.ID, query.ID, query.TaskID, query.TaskID, query.RunID, query.RunID}, columns, nil

	case InspectPlanningGraph:
		columns := []string{
			"id", "task_id", "run_id", "schema_version", "repository_revision",
			"requirement_revision", "max_phase_nodes", "current_revision", "state",
			"created_at_unix_micros", "updated_at_unix_micros",
		}
		statement := `SELECT id, task_id, run_id, schema_version, repository_revision,
			requirement_revision, max_phase_nodes, current_revision, state,
			created_at_unix_micros, updated_at_unix_micros
			FROM planning_graphs
			WHERE (? = '' OR id = ?) AND (? = '' OR task_id = ?)
			  AND (? = '' OR run_id = ?)
			ORDER BY created_at_unix_micros, id LIMIT ?`
		return statement, []any{query.ID, query.ID, query.TaskID, query.TaskID, query.RunID, query.RunID}, columns, nil

	case InspectPlanningPhaseTurn:
		columns := []string{
			"id", "graph_id", "task_id", "predecessor_revision", "accepted_revision",
			"phase", "subject", "state", "dispatch_key", "repair_review_id",
			"model_identifier", "producer_provider", "producer_lineage", "producer_rank",
			"model_effort", "route_basis_redacted", "provider_prompt_sha256",
			"replay_prompt_sha256", "schema_sha256", "reply_sha256", "event_sha256",
			"usage_redacted_json", "decode_result", "semantic_result",
			"rejection_redacted", "turn_source", "derivation_rule_id", "derivation_rule_version", "created_at_unix_micros", "updated_at_unix_micros",
		}
		statement := `SELECT turn.id, turn.graph_id, graph.task_id,
			turn.predecessor_revision, turn.accepted_revision, turn.phase, turn.subject,
			turn.state, turn.dispatch_key, turn.repair_review_id, turn.model_identifier,
			turn.producer_provider, turn.producer_lineage, turn.producer_rank,
			turn.model_effort, turn.route_basis_redacted, turn.provider_prompt_sha256,
			turn.replay_prompt_sha256, turn.schema_sha256, turn.reply_sha256,
			turn.event_sha256, turn.usage_redacted_json, turn.decode_result,
			turn.semantic_result, turn.rejection_redacted, turn.turn_source,
			turn.derivation_rule_id, turn.derivation_rule_version,
			turn.created_at_unix_micros, turn.updated_at_unix_micros
			FROM planning_phase_turns AS turn
			JOIN planning_graphs AS graph ON graph.id = turn.graph_id
			WHERE (? = '' OR turn.id = ?) AND (? = '' OR graph.task_id = ?)
			  AND (? = '' OR graph.run_id = ?)
			ORDER BY turn.predecessor_revision, turn.created_at_unix_micros, turn.id LIMIT ?`
		return statement, []any{query.ID, query.ID, query.TaskID, query.TaskID, query.RunID, query.RunID}, columns, nil

	case InspectPlanningGateAnnotation:
		// PIPE-147b. Without this the durable record of what the host changed
		// to admit a candidate exists in the database and appears in no
		// report, which is the same silence as not recording it.
		columns := []string{
			"id", "graph_id", "task_id", "revision", "turn_id", "ordinal",
			"phase", "gate", "class", "target_id", "field", "before_value",
			"after_value", "note_redacted", "created_at_unix_micros",
		}
		statement := `SELECT annotation.id, annotation.graph_id, graph.task_id,
			annotation.revision, annotation.turn_id, annotation.ordinal,
			annotation.phase, annotation.gate, annotation.class,
			annotation.target_id, annotation.field, annotation.before_value,
			annotation.after_value, annotation.note_redacted,
			annotation.created_at_unix_micros
			FROM planning_gate_annotations AS annotation
			JOIN planning_graphs AS graph ON graph.id = annotation.graph_id
			WHERE (? = '' OR annotation.id = ?) AND (? = '' OR graph.task_id = ?)
			  AND (? = '' OR graph.run_id = ?)
			ORDER BY annotation.revision, annotation.ordinal, annotation.id LIMIT ?`
		return statement, []any{query.ID, query.ID, query.TaskID, query.TaskID, query.RunID, query.RunID}, columns, nil

	case InspectPlanningPhaseReview:
		columns := []string{
			"id", "graph_id", "task_id", "frontier_revision", "phase_turn_id",
			"reviewer_identifier", "reviewer_provider", "reviewer_lineage", "reviewer_rank",
			"status", "report_sha256", "report_redacted", "created_at_unix_micros",
		}
		statement := `SELECT review.id, review.graph_id, graph.task_id,
			review.frontier_revision, review.phase_turn_id, review.reviewer_identifier,
			review.reviewer_provider, review.reviewer_lineage, review.reviewer_rank,
			review.status, review.report_sha256, review.report_redacted,
			review.created_at_unix_micros
			FROM planning_phase_reviews AS review
			JOIN planning_graphs AS graph ON graph.id = review.graph_id
			WHERE (? = '' OR review.id = ?) AND (? = '' OR graph.task_id = ?)
			  AND (? = '' OR graph.run_id = ?)
			ORDER BY review.created_at_unix_micros, review.id LIMIT ?`
		return statement, []any{query.ID, query.ID, query.TaskID, query.TaskID, query.RunID, query.RunID}, columns, nil

	case InspectPlanningHostileReview:
		columns := []string{
			"id", "graph_id", "task_id", "frontier_revision", "phase_turn_id",
			"phase_review_id", "finding_id", "severity", "artifact_span_redacted",
			"invariant_redacted", "counterexample_redacted", "regression_redacted",
			"disposition", "blocks_successors", "created_at_unix_micros",
		}
		statement := `SELECT hostile.id, hostile.graph_id, graph.task_id,
			hostile.frontier_revision, hostile.phase_turn_id, hostile.phase_review_id,
			hostile.finding_id, hostile.severity, hostile.artifact_span_redacted,
			hostile.invariant_redacted, hostile.counterexample_redacted,
			hostile.regression_redacted, hostile.disposition, hostile.blocks_successors,
			hostile.created_at_unix_micros
			FROM planning_hostile_reviews AS hostile
			JOIN planning_graphs AS graph ON graph.id = hostile.graph_id
			WHERE (? = '' OR hostile.id = ?) AND (? = '' OR graph.task_id = ?)
			  AND (? = '' OR graph.run_id = ?)
			ORDER BY hostile.created_at_unix_micros, hostile.id LIMIT ?`
		return statement, []any{query.ID, query.ID, query.TaskID, query.TaskID, query.RunID, query.RunID}, columns, nil

	case InspectPlanningReviewResolution:
		columns := []string{
			"review_id", "graph_id", "task_id", "resolver_turn_id",
			"resolved_frontier_revision", "evidence_redacted", "created_at_unix_micros",
		}
		statement := `SELECT resolution.review_id, hostile.graph_id, graph.task_id,
			resolution.resolver_turn_id, resolution.resolved_frontier_revision,
			resolution.evidence_redacted, resolution.created_at_unix_micros
			FROM planning_hostile_review_resolutions AS resolution
			JOIN planning_hostile_reviews AS hostile ON hostile.id = resolution.review_id
			JOIN planning_graphs AS graph ON graph.id = hostile.graph_id
			WHERE (? = '' OR resolution.review_id = ?) AND (? = '' OR graph.task_id = ?)
			  AND (? = '' OR graph.run_id = ?)
			ORDER BY resolution.created_at_unix_micros, resolution.review_id LIMIT ?`
		return statement, []any{query.ID, query.ID, query.TaskID, query.TaskID, query.RunID, query.RunID}, columns, nil

	case InspectVerificationCoverage:
		columns := []string{
			"task_id", "attempt", "stage_number", "stage_name", "claim_id", "state",
			"verification_method", "evidence_source", "assurance_strength",
			"independence", "candidate_model", "rationale_code",
			"decision_rationale_redacted", "started_at_unix_micros",
			"finished_at_unix_micros", "elapsed_measured", "duration_micros",
			"evidence_json", "reproducibility_json",
		}
		statement := `SELECT task_id, attempt, stage_number, stage_name, claim_id,
			state, verification_method, evidence_source, assurance_strength,
			independence, candidate_model, rationale_code,
			decision_rationale_redacted, started_at_unix_micros,
			finished_at_unix_micros, elapsed_measured, duration_micros,
			evidence_json, reproducibility_json
			FROM pipeline_verification_coverage
			WHERE (? = '' OR task_id = ?) ORDER BY task_id, attempt DESC, stage_number LIMIT ?`
		return statement, []any{query.TaskID, query.TaskID}, columns, nil

	case InspectProjectLessonKey:
		columns := []string{
			"id", "project_id", "lesson_key", "memory_revision_id",
			"classifier_version", "statement_hash", "task_id", "action",
			"ordinal", "supersedes_observation_id", "created_at_unix_micros",
		}
		statement := `SELECT id, project_id, lesson_key, memory_revision_id,
			classifier_version, statement_hash, task_id, action, ordinal,
			supersedes_observation_id, created_at_unix_micros
			FROM project_lesson_key_observations
			WHERE (? = '' OR id = ?) AND (? = '' OR task_id = ?)
			ORDER BY created_at_unix_micros DESC LIMIT ?`
		return statement, []any{query.ID, query.ID, query.TaskID, query.TaskID}, columns, nil
	}
	return "", nil, nil, fmt.Errorf("entity %q has no inspection statement", query.Entity)
}

// InspectionEntitySummary lists the entities and the filters each accepts, so
// a developer-facing command can print help without duplicating this list.
func InspectionEntitySummary() string {
	entities := AllInspectionEntities()
	names := make([]string, 0, len(entities))
	for _, entity := range entities {
		names = append(names, string(entity))
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

func boolToInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
