package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/planning"
)

const maximumPlanningSnapshotBytes = 1 << 20

type CreatePlanningGraph struct {
	TaskID              domain.TaskID
	RunID               domain.RunID
	GraphID             string
	RepositoryRevision  string
	RequirementRevision uint64
}

type RecordPlanningPhaseDispatch struct {
	ID                     string
	GraphID                string
	PredecessorRevision    uint64
	Phase                  planning.PhaseKind
	Subject                string
	DispatchKey            string
	RepairReviewID         string
	RepairEpochID          domain.RepairEpochID
	RepairGroupID          domain.RepairGroupID
	RepairAttemptID        domain.RepairAttemptID
	ModelIdentifier        string
	ProducerProvider       string
	ProducerLineage        string
	ProducerRank           uint8
	ModelEffort            string
	RouteBasisRedacted     string
	ProviderPromptSHA256   string
	ProviderPromptRedacted string
	ReplayPromptSHA256     string
	ReplayPromptRedacted   string
	SchemaSHA256           string
	SchemaRedactedJSON     string
	TurnSource             string
	DerivationRuleID       string
	DerivationRuleVersion  string
}

type RecordPlanningPhaseResponse struct {
	ID                 string
	ReplySHA256        string
	ReplyRedacted      string
	EventSHA256        string
	EventRedacted      string
	UsageRedactedJSON  string
	DecodeAccepted     bool
	SemanticAccepted   bool
	ResponseProvenance *RecordPlanningResponseProvenance
}

type PlanningPhaseTurn struct {
	ID                     string
	GraphID                string
	PredecessorRevision    uint64
	Phase                  planning.PhaseKind
	Subject                string
	State                  string
	DispatchKey            string
	RepairReviewID         string
	ModelIdentifier        string
	ProducerProvider       string
	ProducerLineage        string
	ProducerRank           uint8
	ModelEffort            string
	ProviderPromptSHA256   string
	ProviderPromptRedacted string
	ReplayPromptSHA256     string
	ReplayPromptRedacted   string
	SchemaSHA256           string
	SchemaRedactedJSON     string
	ReplySHA256            string
	ReplyRedacted          string
	EventSHA256            string
	EventRedacted          string
	UsageRedactedJSON      string
	DecodeResult           string
	SemanticResult         string
	RejectionRedacted      string
	RouteBasisRedacted     string
	AcceptedRevision       uint64
	TurnSource             string
	DerivationRuleID       string
	DerivationRuleVersion  string
}

type RejectPlanningPhase struct {
	ID             string
	ReasonRedacted string
}

type RecordPlanningHostileReview struct {
	ID                     string
	GraphID                string
	FrontierRevision       uint64
	PhaseTurnID            string
	PhaseReviewID          string
	FindingID              string
	Severity               string
	ArtifactSpanRedacted   string
	InvariantRedacted      string
	CounterexampleRedacted string
	RegressionRedacted     string
	Disposition            string
	BlocksSuccessors       bool
}

type RecordPlanningPhaseReview struct {
	ID                            string
	GraphID                       string
	FrontierRevision              uint64
	PhaseTurnID                   string
	ReviewerIdentifier            string
	ReviewerProvider              string
	ReviewerLineage               string
	ReviewerRank                  uint8
	Status                        string
	ReportSHA256                  string
	ReportRedacted                string
	CandidateProjectionSHA256     string
	ReviewerContextManifestSHA256 string
	ReviewerPromptSHA256          string
	ReviewerSchemaSHA256          string
	ProducerPromptSHA256          string
	ContextIsolationPolicyID      string
	ReviewerModelRevision         string
}

type RecordSealedPlanningPhaseReview struct {
	Review   RecordPlanningPhaseReview
	Findings []RecordPlanningHostileReview
	// DemoteUnresolvedBlockersEvidence, when non-empty on a cleared review,
	// records a resolution for every still-unresolved confirmed blocking
	// finding at the same frontier revision (PIPE-151bt): essential-mode
	// review demotion. The blocked review and its findings stay in history;
	// the resolutions carry this evidence text so the demotion is visible,
	// never silent.
	DemoteUnresolvedBlockersEvidence string
	// DemotedFindings persists the findings an essential-mode demotion
	// carried (PIPE-151by): each is written as a typed hostile-review row
	// bound to the demotion review, PLUS an immediate resolution row whose
	// evidence names the demotion — so the finding survives as durable
	// typed history with identity, severity, frontier revision and its
	// required strict-mode revalidation, while the resume predicate stays
	// satisfiable. "Carried as advisories" was prose before this; the run
	// report simultaneously said hostile findings retained: 0.
	DemotedFindings []RecordPlanningHostileReview
}

type CompiledPlanningImplementation struct {
	Graph       planning.Graph
	Plan        planning.CompiledPlan
	GraphSHA256 string
}

// LoadCompiledPlanningImplementation is the sole coding-stage handoff. It
// authenticates the exact reviewed graph and its compiled projection together;
// consumers never receive an opaque plan detached from semantic authority.
func (repositories *Repositories) LoadCompiledPlanningImplementation(ctx context.Context, graphID string,
	taskID domain.TaskID, runID domain.RunID, repositoryRevision string) (CompiledPlanningImplementation, error) {
	var graphBody, graphSHA, planBody string
	var revision uint64
	err := repositories.database.sql.QueryRowContext(ctx, `SELECT frontier.graph_redacted_json,
		frontier.graph_sha256, coalesce(frontier.compiled_plan_redacted_json, compilation.compiled_plan_redacted_json), graph.current_revision
		FROM planning_graphs AS graph
		JOIN planning_frontier_revisions AS frontier ON frontier.graph_id=graph.id AND frontier.revision=graph.current_revision
		LEFT JOIN planning_frontier_compilations AS compilation ON compilation.graph_id=frontier.graph_id AND compilation.frontier_revision=frontier.revision
		WHERE graph.id=? AND graph.task_id=? AND graph.run_id=? AND graph.repository_revision=? AND graph.state='compiled'
		AND coalesce(frontier.compiled_plan_sha256, compilation.compiled_plan_sha256) IS NOT NULL
		AND EXISTS (SELECT 1 FROM planning_phase_reviews AS review JOIN planning_phase_review_seals AS seal ON seal.review_id=review.id
			WHERE review.graph_id=graph.id AND review.frontier_revision=graph.current_revision AND review.status='cleared')`,
		graphID, taskID, runID, repositoryRevision).Scan(&graphBody, &graphSHA, &planBody, &revision)
	if err != nil {
		return CompiledPlanningImplementation{}, fmt.Errorf("load compiled planning implementation: %w", ErrConflict)
	}
	if planningBodySHA(graphBody) != graphSHA {
		return CompiledPlanningImplementation{}, errors.New("load compiled planning implementation: graph hash mismatch")
	}
	var graph planning.Graph
	if json.Unmarshal([]byte(graphBody), &graph) != nil || graph.Revision != revision || graph.Validate() != nil {
		return CompiledPlanningImplementation{}, errors.New("load compiled planning implementation: graph is corrupt")
	}
	var plan planning.CompiledPlan
	if json.Unmarshal([]byte(planBody), &plan) != nil {
		return CompiledPlanningImplementation{}, errors.New("load compiled planning implementation: plan is corrupt")
	}
	plan.CanonicalJSON = []byte(planBody)
	if plan.GraphID != graph.ID || plan.GraphRevision != graph.Revision || plan.RepositoryRevision != graph.RepositoryRevision || planning.ValidateCompiledPlanEncoding(plan) != nil {
		return CompiledPlanningImplementation{}, errors.New("load compiled planning implementation: plan binding is corrupt")
	}
	return CompiledPlanningImplementation{Graph: graph, Plan: plan, GraphSHA256: graphSHA}, nil
}

// RecordSealedPlanningPhaseReview commits the independent verdict, its entire
// finding set, and the immutable completion seal as one transaction.
func (repositories *Repositories) RecordSealedPlanningPhaseReview(ctx context.Context, input RecordSealedPlanningPhaseReview) error {
	if err := validatePlanningPhaseReview(input.Review); err != nil || len(input.Findings) > 128 {
		return errors.New("record sealed planning review: too many findings")
	}
	canonical := append([]RecordPlanningHostileReview(nil), input.Findings...)
	slices.SortFunc(canonical, func(a, b RecordPlanningHostileReview) int { return strings.Compare(a.ID, b.ID) })
	for _, finding := range canonical {
		if err := validatePlanningHostileReview(finding); err != nil || finding.PhaseReviewID != input.Review.ID || finding.GraphID != input.Review.GraphID || finding.FrontierRevision != input.Review.FrontierRevision || finding.PhaseTurnID != input.Review.PhaseTurnID {
			return errors.New("record sealed planning review: finding linkage is invalid")
		}
	}
	confirmedBlockers := slices.ContainsFunc(canonical, func(finding RecordPlanningHostileReview) bool {
		return finding.Disposition == "confirmed" && finding.BlocksSuccessors
	})
	if input.Review.Status == "blocked" && !confirmedBlockers {
		return errors.New("record sealed planning review: blocked review has no confirmed blocking finding")
	}
	if input.Review.Status == "cleared" && len(canonical) != 0 {
		return errors.New("record sealed planning review: cleared review cannot retain findings")
	}
	for _, finding := range input.DemotedFindings {
		if err := validatePlanningHostileReview(finding); err != nil || finding.PhaseReviewID != input.Review.ID || finding.GraphID != input.Review.GraphID || finding.FrontierRevision != input.Review.FrontierRevision || finding.PhaseTurnID != input.Review.PhaseTurnID {
			return errors.New("record sealed planning review: demoted finding linkage is invalid")
		}
	}
	if len(input.DemotedFindings) > 0 && (input.Review.Status != "cleared" || input.DemoteUnresolvedBlockersEvidence == "") {
		return errors.New("record sealed planning review: demoted findings require a cleared demotion review and its evidence")
	}
	encoded, err := json.Marshal(canonical)
	if err != nil {
		return err
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		if err := insertPlanningPhaseReviewTx(ctx, transaction, input.Review, micros); err != nil {
			return err
		}
		for _, finding := range canonical {
			if err := insertPlanningHostileReviewTx(ctx, transaction, finding, micros); err != nil {
				return err
			}
		}
		result, err := transaction.sql.ExecContext(ctx, `INSERT INTO planning_phase_review_seals
			(review_id, finding_count, findings_sha256, created_at_unix_micros) VALUES (?, ?, ?, ?)`,
			input.Review.ID, len(canonical), planningBodySHA(string(encoded)), micros)
		if err != nil {
			return repositoryWriteError("seal planning phase review", err)
		}
		if changed, _ := result.RowsAffected(); changed != 1 {
			return fmt.Errorf("seal planning phase review: %w", ErrConflict)
		}
		for _, finding := range input.DemotedFindings {
			// NOT insertPlanningHostileReviewTx: its guard demands a BLOCKED
			// owning review, and a demoted finding attaches to the CLEARED
			// demotion review — rung 158 passes 3 and 4 lost their cascades
			// to that mismatch reading as a bare write conflict. The guard
			// here demands exactly the demotion review instead.
			blocks := 0
			if finding.BlocksSuccessors {
				blocks = 1
			}
			result, err := transaction.sql.ExecContext(ctx, `INSERT INTO planning_hostile_reviews (
				id, graph_id, frontier_revision, phase_turn_id, phase_review_id, finding_id, severity,
				artifact_span_redacted, invariant_redacted, counterexample_redacted, regression_redacted,
				disposition, blocks_successors, created_at_unix_micros)
				SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? WHERE EXISTS (
				 SELECT 1 FROM planning_phase_reviews WHERE id = ? AND graph_id = ? AND frontier_revision = ? AND phase_turn_id = ?
				   AND status = 'cleared' AND reviewer_lineage = 'essential-refinement-demotion-v1')`,
				finding.ID, finding.GraphID, finding.FrontierRevision, finding.PhaseTurnID, finding.PhaseReviewID, finding.FindingID,
				finding.Severity, finding.ArtifactSpanRedacted, finding.InvariantRedacted, finding.CounterexampleRedacted,
				finding.RegressionRedacted, finding.Disposition, blocks, micros, finding.PhaseReviewID, finding.GraphID,
				finding.FrontierRevision, finding.PhaseTurnID)
			if err != nil {
				return repositoryWriteError("record demoted hostile finding", err)
			}
			if changed, _ := result.RowsAffected(); changed != 1 {
				return fmt.Errorf("record demoted hostile finding: %w", ErrConflict)
			}
			if _, err := transaction.sql.ExecContext(ctx, `INSERT INTO planning_hostile_review_resolutions (
				review_id, resolver_turn_id, resolved_frontier_revision, evidence_redacted, created_at_unix_micros
			) VALUES (?, ?, ?, ?, ?)`,
				finding.ID, input.Review.PhaseTurnID, input.Review.FrontierRevision,
				input.DemoteUnresolvedBlockersEvidence, micros); err != nil {
				return repositoryWriteError("resolve demoted finding", err)
			}
		}
		if input.Review.Status == "cleared" && input.DemoteUnresolvedBlockersEvidence != "" {
			if _, err := transaction.sql.ExecContext(ctx, `INSERT INTO planning_hostile_review_resolutions (
				review_id, resolver_turn_id, resolved_frontier_revision, evidence_redacted, created_at_unix_micros
			) SELECT finding.id, ?, ?, ?, ?
			  FROM planning_hostile_reviews AS finding
			  WHERE finding.graph_id=? AND finding.frontier_revision=?
			    AND finding.disposition='confirmed' AND finding.blocks_successors=1
			    AND NOT EXISTS (SELECT 1 FROM planning_hostile_review_resolutions AS resolution
			                    WHERE resolution.review_id=finding.id)`,
				input.Review.PhaseTurnID, input.Review.FrontierRevision,
				input.DemoteUnresolvedBlockersEvidence, micros,
				input.Review.GraphID, input.Review.FrontierRevision); err != nil {
				return repositoryWriteError("demote unresolved blocking findings", err)
			}
		}
		if input.Review.Status == "cleared" {
			if err := resolveRepairedPlanningFindingsTx(ctx, transaction, input.Review, micros); err != nil {
				return err
			}
			if err := promoteReviewedCompiledPlanningGraphTx(ctx, transaction, input.Review, micros); err != nil {
				return err
			}
		} else if input.Review.Status == "blocked" {
			// A rejected compiled proposal must re-enter planning so its exact
			// execution phase can be corrected. The sealed review remains the
			// sole authority for that repair dispatch.
			if _, err := transaction.sql.ExecContext(ctx, `UPDATE planning_graphs SET state='planning', updated_at_unix_micros=?
				WHERE id=? AND current_revision=? AND state='awaiting-final-review'`, micros, input.Review.GraphID, input.Review.FrontierRevision); err != nil {
				return repositoryWriteError("reopen blocked compiled plan", err)
			}
		}
		return nil
	})
}

func resolveRepairedPlanningFindingsTx(ctx context.Context, transaction *Transaction, review RecordPlanningPhaseReview, micros int64) error {
	var repairReviewID string
	if err := transaction.sql.QueryRowContext(ctx, `SELECT coalesce(repair_review_id, '')
		FROM planning_phase_turns WHERE id=? AND graph_id=? AND accepted_revision=?`,
		review.PhaseTurnID, review.GraphID, review.FrontierRevision).Scan(&repairReviewID); err != nil {
		return fmt.Errorf("load repaired planning review: %w", ErrConflict)
	}
	if repairReviewID == "" {
		return nil
	}
	reviewIDs, err := loadCausalPlanningRepairReviewIDsTx(ctx, transaction, review.GraphID, repairReviewID)
	if err != nil {
		return err
	}
	resolved := int64(0)
	for _, blockedReviewID := range reviewIDs {
		result, err := transaction.sql.ExecContext(ctx, `INSERT INTO planning_hostile_review_resolutions (
		review_id, resolver_turn_id, resolved_frontier_revision, evidence_redacted, created_at_unix_micros
	) SELECT finding.id, ?, ?, ?, ?
	  FROM planning_hostile_reviews AS finding
	  JOIN planning_phase_reviews AS blocked ON blocked.id=finding.phase_review_id AND blocked.status='blocked'
	  JOIN planning_phase_review_seals AS seal ON seal.review_id=blocked.id
	  WHERE blocked.id=? AND blocked.graph_id=? AND finding.disposition='confirmed' AND finding.blocks_successors=1
	    AND NOT EXISTS (SELECT 1 FROM planning_hostile_review_resolutions AS resolution WHERE resolution.review_id=finding.id)`,
			review.PhaseTurnID, review.FrontierRevision, "independent hostile re-review cleared the complete accepted repair chain", micros,
			blockedReviewID, review.GraphID)
		if err != nil {
			return repositoryWriteError("resolve repaired planning findings", err)
		}
		changed, _ := result.RowsAffected()
		resolved += changed
	}
	if resolved == 0 {
		return fmt.Errorf("resolve repaired planning findings: causal chain has no unresolved blocker: %w", ErrConflict)
	}
	return nil
}

func loadCausalPlanningRepairReviewIDsTx(ctx context.Context, transaction *Transaction, graphID, repairReviewID string) ([]string, error) {
	reviewIDs := []string{}
	seen := map[string]bool{}
	for repairReviewID != "" {
		if seen[repairReviewID] {
			return nil, fmt.Errorf("resolve repaired planning findings: cyclic repair chain: %w", ErrConflict)
		}
		seen[repairReviewID] = true
		var legacyCount int
		var parent string
		err := transaction.sql.QueryRowContext(ctx, `SELECT count(*),coalesce(max(coalesce(turn.repair_review_id,'')),'')
			FROM planning_phase_reviews AS blocked
			JOIN planning_phase_review_seals AS seal ON seal.review_id=blocked.id
			JOIN planning_phase_turns AS turn ON turn.id=blocked.phase_turn_id AND turn.graph_id=blocked.graph_id
			WHERE blocked.id=? AND blocked.graph_id=? AND blocked.status='blocked'`, repairReviewID, graphID).Scan(&legacyCount, &parent)
		if err != nil {
			return nil, fmt.Errorf("load causal planning repair chain: %w", ErrConflict)
		}
		if legacyCount == 1 {
			reviewIDs = append(reviewIDs, repairReviewID)
			repairReviewID = parent
			continue
		}
		// A fresh canonical L9 review is not a legacy planning_phase_review.
		// Authenticate its exact staged base and walk through that integration's
		// model-authored patch inputs to the one batch that produced it. This
		// preserves the legacy blocked review as the resolution authority without
		// pretending the canonical review owns legacy hostile-finding rows.
		var canonicalParentCount int
		if err := transaction.sql.QueryRowContext(ctx, `SELECT count(DISTINCT prior.source_review_id),coalesce(min(prior.source_review_id),'')
			FROM repair_epoch_reviews AS canonical
			JOIN repair_epochs AS epoch ON epoch.id=canonical.epoch_id AND epoch.graph_id=?
			JOIN repair_batches AS current ON current.epoch_id=canonical.epoch_id
			  AND current.source_review_id=canonical.id AND current.base_candidate_sha256=canonical.candidate_sha256
			JOIN repair_stage_integrations AS integration ON integration.epoch_id=canonical.epoch_id
			  AND integration.output_revision_id=current.base_revision_id
			JOIN repair_stage_integration_inputs AS input ON input.integration_id=integration.id
			JOIN repair_staged_revisions AS staged ON staged.id=input.input_revision_id
			  AND staged.epoch_id=canonical.epoch_id AND staged.origin_group_id IS NOT NULL
			JOIN repair_batch_groups AS membership ON membership.group_id=staged.origin_group_id
			JOIN repair_batches AS prior ON prior.id=membership.batch_id AND prior.epoch_id=canonical.epoch_id
			WHERE canonical.id=? AND canonical.status='blocked' AND canonical.sealed=1`, graphID, repairReviewID).Scan(&canonicalParentCount, &parent); err != nil || canonicalParentCount != 1 {
			return nil, fmt.Errorf("load causal planning repair chain: %w", ErrConflict)
		}
		repairReviewID = parent
	}
	return reviewIDs, nil
}

func promoteReviewedCompiledPlanningGraphTx(ctx context.Context, transaction *Transaction, review RecordPlanningPhaseReview, micros int64) error {
	promotion, err := transaction.sql.ExecContext(ctx,
		`UPDATE planning_graphs SET state = 'compiled', updated_at_unix_micros = ?
		 WHERE id = ? AND current_revision = ? AND state IN ('awaiting-final-review','planning')
		   AND EXISTS (SELECT 1 FROM planning_frontier_revisions AS frontier
		               WHERE frontier.graph_id = ? AND frontier.revision = ?
		                 AND (frontier.compiled_plan_sha256 IS NOT NULL OR EXISTS (
		                     SELECT 1 FROM planning_frontier_compilations AS compilation
		                     WHERE compilation.graph_id=frontier.graph_id AND compilation.frontier_revision=frontier.revision)))
		   AND EXISTS (SELECT 1 FROM planning_phase_turns
		               WHERE id = ? AND graph_id = ? AND phase = 'execution'
		                 AND state = 'accepted' AND accepted_revision = ?)`,
		micros, review.GraphID, review.FrontierRevision, review.GraphID, review.FrontierRevision,
		review.PhaseTurnID, review.GraphID, review.FrontierRevision)
	if err != nil {
		return repositoryWriteError("promote reviewed compiled plan", err)
	}
	if changed, _ := promotion.RowsAffected(); changed != 1 {
		var state string
		var eligible int
		if err := transaction.sql.QueryRowContext(ctx, `SELECT graph.state,
			EXISTS (SELECT 1 FROM planning_frontier_revisions AS frontier
			        JOIN planning_phase_turns AS turn ON turn.graph_id=frontier.graph_id
			          AND turn.accepted_revision=frontier.revision AND turn.id=? AND turn.phase='execution'
			        WHERE frontier.graph_id=graph.id AND frontier.revision=graph.current_revision
			          AND (frontier.compiled_plan_sha256 IS NOT NULL OR EXISTS (
			              SELECT 1 FROM planning_frontier_compilations AS compilation
			              WHERE compilation.graph_id=frontier.graph_id AND compilation.frontier_revision=frontier.revision)))
			FROM planning_graphs AS graph WHERE graph.id=? AND graph.current_revision=?`,
			review.PhaseTurnID, review.GraphID, review.FrontierRevision).Scan(&state, &eligible); err != nil ||
			(state != "compiled" && !(state == "planning" && eligible == 0)) {
			return fmt.Errorf("promote reviewed compiled plan: %w", ErrConflict)
		}
	}
	return nil
}

// PromoteRetainedReviewedCompiledPlanningGraph reconciles the narrow crash
// window in which a canonical repair promoted an execution candidate while
// leaving the graph in planning, then the ordinary hostile review sealed a
// clearance before the compiled-state update ran. Every authority needed for
// promotion is rechecked in one statement; no provider is contacted.
func (repositories *Repositories) PromoteRetainedReviewedCompiledPlanningGraph(
	ctx context.Context,
	graphID string,
	taskID domain.TaskID,
	runID domain.RunID,
	repositoryRevision string,
	requirementRevision uint64,
	compileOptions *planning.CompileOptions,
) (bool, error) {
	if repositories == nil || repositories.database == nil || cleanStorageID(graphID) == "" || taskID.IsZero() || runID.IsZero() || strings.TrimSpace(repositoryRevision) == "" || requirementRevision == 0 {
		return false, errors.New("promote retained reviewed compiled planning graph: identity is invalid")
	}
	var graphBody, state string
	var revision uint64
	var inlineCompiled, externalCompiled, eligible int
	if err := repositories.database.sql.QueryRowContext(ctx, `SELECT frontier.graph_redacted_json, graph.state,
		graph.current_revision, frontier.compiled_plan_sha256 IS NOT NULL,
		EXISTS (SELECT 1 FROM planning_frontier_compilations AS compilation
		        WHERE compilation.graph_id=frontier.graph_id AND compilation.frontier_revision=frontier.revision),
		EXISTS (SELECT 1 FROM planning_phase_turns AS turn
		        JOIN planning_phase_reviews AS review ON review.graph_id=turn.graph_id
		          AND review.frontier_revision=turn.accepted_revision AND review.phase_turn_id=turn.id AND review.status='cleared'
		        JOIN planning_phase_review_seals AS seal ON seal.review_id=review.id
		        WHERE turn.graph_id=graph.id AND turn.phase='execution' AND turn.state='accepted'
		          AND turn.accepted_revision=graph.current_revision
		          AND NOT EXISTS (SELECT 1 FROM planning_hostile_reviews AS finding
		                          WHERE finding.phase_review_id=review.id AND finding.disposition='confirmed' AND finding.blocks_successors=1
		                            AND NOT EXISTS (SELECT 1 FROM planning_hostile_review_resolutions AS resolution WHERE resolution.review_id=finding.id)))
		FROM planning_graphs AS graph JOIN planning_frontier_revisions AS frontier
		  ON frontier.graph_id=graph.id AND frontier.revision=graph.current_revision
		WHERE graph.id=? AND graph.task_id=? AND graph.run_id=? AND graph.repository_revision=? AND graph.requirement_revision=?`,
		graphID, taskID, runID, repositoryRevision, requirementRevision).Scan(&graphBody, &state, &revision, &inlineCompiled, &externalCompiled, &eligible); err != nil {
		return false, nil
	}
	if state == "compiled" && (inlineCompiled == 1 || externalCompiled == 1) {
		return true, nil
	}
	// Compilation is only meaningful for the exact cleared execution frontier.
	// Checking eligibility after Compile made every ordinary mid-cascade resume
	// try to compile an intent/interface graph and fail on missing verification
	// provenance before the SQL gate could correctly say "not eligible".
	if eligible != 1 {
		return false, nil
	}
	var compiled planning.CompiledPlan
	if inlineCompiled == 0 {
		if compileOptions == nil {
			return false, nil
		}
		var graph planning.Graph
		if err := json.Unmarshal([]byte(graphBody), &graph); err != nil || graph.ID != graphID || graph.Revision != revision {
			return false, fmt.Errorf("promote retained reviewed compiled planning graph: decode frontier: %w", ErrCorrupt)
		}
		var err error
		compiled, err = planning.Compile(graph, *compileOptions)
		if err != nil {
			return false, fmt.Errorf("promote retained reviewed compiled planning graph: deterministic compilation: %w", err)
		}
		if err := planning.ValidateCompiledPlanEncoding(compiled); err != nil {
			return false, fmt.Errorf("promote retained reviewed compiled planning graph: %w", err)
		}
	}
	_, micros := repositories.timestamp()
	promoted := false
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		var eligible int
		if err := transaction.sql.QueryRowContext(ctx, `SELECT count(*) FROM planning_graphs AS graph
			JOIN planning_frontier_revisions AS frontier ON frontier.graph_id=graph.id AND frontier.revision=graph.current_revision
			WHERE graph.id=? AND graph.task_id=? AND graph.run_id=? AND graph.repository_revision=? AND graph.requirement_revision=?
			  AND graph.current_revision=? AND graph.state IN ('planning','compiled')
			  AND NOT EXISTS (SELECT 1 FROM planning_frontier_compilations AS attached
			                  WHERE attached.graph_id=frontier.graph_id AND attached.frontier_revision=frontier.revision)
			  AND EXISTS (SELECT 1 FROM planning_phase_turns AS turn
			              JOIN planning_phase_reviews AS review ON review.graph_id=turn.graph_id
			                AND review.frontier_revision=turn.accepted_revision AND review.phase_turn_id=turn.id AND review.status='cleared'
			              JOIN planning_phase_review_seals AS seal ON seal.review_id=review.id
			              WHERE turn.graph_id=graph.id AND turn.phase='execution' AND turn.state='accepted'
			                AND turn.accepted_revision=graph.current_revision
			                AND NOT EXISTS (SELECT 1 FROM planning_hostile_reviews AS finding
			                                WHERE finding.phase_review_id=review.id AND finding.disposition='confirmed' AND finding.blocks_successors=1
			                                  AND NOT EXISTS (SELECT 1 FROM planning_hostile_review_resolutions AS resolution WHERE resolution.review_id=finding.id)))`,
			graphID, taskID, runID, repositoryRevision, requirementRevision, revision).Scan(&eligible); err != nil || eligible != 1 {
			return nil
		}
		if inlineCompiled == 0 {
			result, err := transaction.sql.ExecContext(ctx, `INSERT OR IGNORE INTO planning_frontier_compilations(
				graph_id,frontier_revision,compiled_plan_sha256,compiled_plan_redacted_json,compile_policy_id,compile_policy_sha256,created_at_unix_micros
			) VALUES(?,?,?,?,?,?,?)`, graphID, revision, compiled.PlanSHA256, string(compiled.CanonicalJSON), compiled.CompilePolicyID, compiled.CompilePolicySHA256, micros)
			if err != nil {
				return repositoryWriteError("attach retained planning compilation", err)
			}
			if changed, _ := result.RowsAffected(); changed != 1 {
				var matches int
				if err := transaction.sql.QueryRowContext(ctx, `SELECT count(*) FROM planning_frontier_compilations
					WHERE graph_id=? AND frontier_revision=? AND compiled_plan_sha256=? AND compiled_plan_redacted_json=?
					  AND compile_policy_id=? AND compile_policy_sha256=?`, graphID, revision, compiled.PlanSHA256,
					string(compiled.CanonicalJSON), compiled.CompilePolicyID, compiled.CompilePolicySHA256).Scan(&matches); err != nil || matches != 1 {
					return fmt.Errorf("attach retained planning compilation: %w", ErrConflict)
				}
			}
		}
		result, err := transaction.sql.ExecContext(ctx, `UPDATE planning_graphs SET state='compiled',updated_at_unix_micros=?
			WHERE id=? AND current_revision=? AND state IN ('planning','compiled')
			  AND EXISTS (SELECT 1 FROM planning_frontier_revisions AS frontier WHERE frontier.graph_id=? AND frontier.revision=?
			              AND (frontier.compiled_plan_sha256 IS NOT NULL OR EXISTS (SELECT 1 FROM planning_frontier_compilations AS compilation
			                  WHERE compilation.graph_id=frontier.graph_id AND compilation.frontier_revision=frontier.revision)))`,
			micros, graphID, revision, graphID, revision)
		if err != nil {
			return repositoryWriteError("promote retained reviewed compiled planning graph", err)
		}
		changed, _ := result.RowsAffected()
		promoted = changed == 1
		return nil
	})
	return promoted, err
}

func insertPlanningPhaseReviewTx(ctx context.Context, transaction *Transaction, input RecordPlanningPhaseReview, micros int64) error {
	result, err := transaction.sql.ExecContext(ctx, `INSERT INTO planning_phase_reviews (
		id, graph_id, frontier_revision, phase_turn_id, reviewer_identifier, reviewer_provider,
		reviewer_lineage, reviewer_rank, status, report_sha256, report_redacted, created_at_unix_micros,
		candidate_projection_sha256, reviewer_context_manifest_sha256, reviewer_prompt_sha256,
		reviewer_schema_sha256, producer_prompt_sha256, context_isolation_policy_id, reviewer_model_revision)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? WHERE EXISTS (
		 SELECT 1 FROM planning_phase_turns WHERE id = ? AND graph_id = ? AND accepted_revision = ?
		 AND model_identifier <> ? AND producer_provider <> ? AND producer_lineage <> ? AND producer_rank <= ?)`,
		input.ID, input.GraphID, input.FrontierRevision, input.PhaseTurnID, input.ReviewerIdentifier,
		input.ReviewerProvider, input.ReviewerLineage, input.ReviewerRank, input.Status, input.ReportSHA256,
		input.ReportRedacted, micros, optionalPlanningReviewValue(input.CandidateProjectionSHA256),
		optionalPlanningReviewValue(input.ReviewerContextManifestSHA256), optionalPlanningReviewValue(input.ReviewerPromptSHA256),
		optionalPlanningReviewValue(input.ReviewerSchemaSHA256), optionalPlanningReviewValue(input.ProducerPromptSHA256),
		optionalPlanningReviewValue(input.ContextIsolationPolicyID), optionalPlanningReviewValue(input.ReviewerModelRevision),
		input.PhaseTurnID, input.GraphID, input.FrontierRevision,
		input.ReviewerIdentifier, input.ReviewerProvider, input.ReviewerLineage, input.ReviewerRank)
	if err != nil {
		return repositoryWriteError("record planning phase review", err)
	}
	if changed, _ := result.RowsAffected(); changed != 1 {
		return fmt.Errorf("record planning phase review: %w", ErrConflict)
	}
	return nil
}

// ListConfirmedUnresolvedPlanningFindings returns the graph's confirmed,
// blocking hostile-review findings that no repair ever resolved, oldest
// first. This is what an abandoned cascade owes the run that continues
// without it (PIPE-151f): a finding the hostile review CONFIRMED is
// knowledge about the requirement, not about the cascade, and it must not
// die with the machinery that found it.
func (repositories *Repositories) ListConfirmedUnresolvedPlanningFindings(
	ctx context.Context,
	graphID string,
) ([]RecordPlanningHostileReview, error) {
	if cleanStorageID(graphID) == "" {
		return nil, errors.New("list confirmed planning findings: graph is required")
	}
	rows, err := repositories.database.sql.QueryContext(ctx, `
		SELECT id, graph_id, frontier_revision, phase_turn_id, phase_review_id,
		       finding_id, severity, artifact_span_redacted, invariant_redacted,
		       counterexample_redacted, regression_redacted, disposition,
		       blocks_successors
		FROM planning_hostile_reviews AS finding
		WHERE graph_id = ? AND disposition = 'confirmed' AND blocks_successors = 1
		  AND NOT EXISTS (
		    SELECT 1 FROM planning_hostile_review_resolutions AS resolution
		    WHERE resolution.review_id = finding.id
		  )
		ORDER BY created_at_unix_micros, id`, graphID)
	if err != nil {
		return nil, classify("list confirmed planning findings", err)
	}
	defer rows.Close()
	var findings []RecordPlanningHostileReview
	for rows.Next() {
		var finding RecordPlanningHostileReview
		var blocks int
		if err := rows.Scan(
			&finding.ID, &finding.GraphID, &finding.FrontierRevision,
			&finding.PhaseTurnID, &finding.PhaseReviewID, &finding.FindingID,
			&finding.Severity, &finding.ArtifactSpanRedacted,
			&finding.InvariantRedacted, &finding.CounterexampleRedacted,
			&finding.RegressionRedacted, &finding.Disposition, &blocks,
		); err != nil {
			return nil, classify("list confirmed planning findings", err)
		}
		finding.BlocksSuccessors = blocks != 0
		findings = append(findings, finding)
	}
	return findings, rows.Err()
}

func insertPlanningHostileReviewTx(ctx context.Context, transaction *Transaction, input RecordPlanningHostileReview, micros int64) error {
	blocks := 0
	if input.BlocksSuccessors {
		blocks = 1
	}
	result, err := transaction.sql.ExecContext(ctx, `INSERT INTO planning_hostile_reviews (
		id, graph_id, frontier_revision, phase_turn_id, phase_review_id, finding_id, severity,
		artifact_span_redacted, invariant_redacted, counterexample_redacted, regression_redacted,
		disposition, blocks_successors, created_at_unix_micros)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? WHERE EXISTS (
		 SELECT 1 FROM planning_phase_reviews WHERE id = ? AND graph_id = ? AND frontier_revision = ? AND phase_turn_id = ? AND status = 'blocked')`,
		input.ID, input.GraphID, input.FrontierRevision, input.PhaseTurnID, input.PhaseReviewID, input.FindingID,
		input.Severity, input.ArtifactSpanRedacted, input.InvariantRedacted, input.CounterexampleRedacted,
		input.RegressionRedacted, input.Disposition, blocks, micros, input.PhaseReviewID, input.GraphID,
		input.FrontierRevision, input.PhaseTurnID)
	if err != nil {
		return repositoryWriteError("record planning hostile review", err)
	}
	if changed, _ := result.RowsAffected(); changed != 1 {
		return fmt.Errorf("record planning hostile review: %w", ErrConflict)
	}
	return nil
}

func validatePlanningPhaseReview(input RecordPlanningPhaseReview) error {
	if cleanStorageID(input.ID) == "" || cleanStorageID(input.GraphID) == "" || input.FrontierRevision == 0 || cleanStorageID(input.PhaseTurnID) == "" || cleanStorageID(input.ReviewerIdentifier) == "" || cleanStorageID(input.ReviewerProvider) == "" || cleanStorageID(input.ReviewerLineage) == "" || input.ReviewerRank == 0 || !oneOf(input.Status, "cleared", "blocked") || !validPlanningBody(input.ReportRedacted) || planningBodySHA(input.ReportRedacted) != input.ReportSHA256 {
		return errors.New("record planning phase review: evidence is invalid")
	}
	provenance := []string{input.CandidateProjectionSHA256, input.ReviewerContextManifestSHA256,
		input.ReviewerPromptSHA256, input.ReviewerSchemaSHA256, input.ProducerPromptSHA256,
		input.ContextIsolationPolicyID}
	populated := 0
	for _, value := range provenance {
		if strings.TrimSpace(value) != "" {
			populated++
		}
	}
	if populated != 0 && (populated != len(provenance) ||
		!validPlanningSHA(input.CandidateProjectionSHA256) || !validPlanningSHA(input.ReviewerContextManifestSHA256) ||
		!validPlanningSHA(input.ReviewerPromptSHA256) || !validPlanningSHA(input.ReviewerSchemaSHA256) ||
		!validPlanningSHA(input.ProducerPromptSHA256)) {
		return errors.New("record planning hostile review: context provenance is incomplete")
	}
	return nil
}

func optionalPlanningReviewValue(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}

func validatePlanningHostileReview(input RecordPlanningHostileReview) error {
	if cleanStorageID(input.ID) == "" || cleanStorageID(input.GraphID) == "" || input.FrontierRevision == 0 || cleanStorageID(input.PhaseTurnID) == "" || cleanStorageID(input.PhaseReviewID) == "" || cleanStorageID(input.FindingID) == "" || !oneOf(input.Severity, "blocker", "high", "medium", "low") || !oneOf(input.Disposition, "confirmed", "duplicate", "unsupported", "accepted-limitation") || input.BlocksSuccessors != (input.Disposition == "confirmed" && oneOf(input.Severity, "blocker", "high")) {
		return errors.New("record planning hostile review: identity is invalid")
	}
	for _, value := range []string{input.ArtifactSpanRedacted, input.InvariantRedacted, input.CounterexampleRedacted, input.RegressionRedacted} {
		if strings.TrimSpace(value) == "" || len(value) > 8192 {
			return errors.New("record planning hostile review: evidence is invalid")
		}
	}
	return nil
}

// ReviewedPlanningResume is the exact immutable boundary from which one
// successor planning phase may be dispatched. The graph remains owned by the
// same task and run; a resume never manufactures a replacement session.
type ReviewedPlanningResume struct {
	Graph          planning.Graph
	AcceptedTurnID string
	ReviewID       string
	NextPhase      planning.PhaseKind
	NextSubject    string
}

type BlockedPlanningRepair struct {
	Graph    planning.Graph
	ReviewID string
	Phase    planning.PhaseKind
	Subject  string
	Report   string
	Findings []RecordPlanningHostileReview
	// AuthorizedArtifactIDs is typed reviewer routing recovered from the
	// immutable canonical review payload. It narrows a conservative legacy
	// frontier lease; it never expands the durable group's write scope.
	AuthorizedArtifactIDs map[string][]string
	Attempt               uint32
}

type PlanningRecoveryState string

const (
	PlanningRecoveryAcceptedUnreviewed PlanningRecoveryState = "accepted-unreviewed"
	PlanningRecoveryResponded          PlanningRecoveryState = "responded"
	PlanningRecoveryRejectedRetry      PlanningRecoveryState = "rejected-retry"
	PlanningRecoveryDispatchedUnsafe   PlanningRecoveryState = "dispatched-unsafe"
)

type RecoverablePlanningTurn struct {
	State   PlanningRecoveryState
	Graph   planning.Graph
	Turn    PlanningPhaseTurn
	Attempt uint32
}

// PlanningReviewPauseHeld authenticates an already-completed review pause.
// It is the idempotent replay path for a caller that lost the transition
// response after both task and run became paused.
func (repositories *Repositories) PlanningReviewPauseHeld(
	ctx context.Context, graphID string, taskID domain.TaskID, runID domain.RunID,
	revision uint64, turnID string,
) (bool, error) {
	if cleanStorageID(graphID) == "" || taskID.IsZero() || runID.IsZero() ||
		revision == 0 {
		return false, errors.New("planning review pause identity is incomplete")
	}
	var count int
	query :=
		`SELECT count(*)
		 FROM planning_graphs AS graph
		 JOIN tasks AS task ON task.id = graph.task_id AND task.state = 'paused'
		 JOIN runs AS run ON run.id = graph.run_id AND run.task_id = task.id AND run.state = 'paused'
		 JOIN planning_phase_turns AS turn
		   ON turn.graph_id = graph.id
		  AND turn.state = 'accepted' AND turn.accepted_revision = graph.current_revision
		 WHERE graph.id = ? AND graph.task_id = ? AND graph.run_id = ?
		   AND graph.current_revision = ?`
	args := []any{graphID, taskID, runID, revision}
	if turnID != "" {
		query += " AND turn.id = ?"
		args = append(args, turnID)
	}
	err := repositories.database.sql.QueryRowContext(ctx, query, args...).Scan(&count)
	if err != nil {
		return false, classify("authenticate planning review pause", err)
	}
	return count == 1, nil
}

// LoadRecoverablePlanningTurn classifies non-reviewed current-frontier states
// without contacting a provider. A dispatched turn is deliberately reported
// as unsafe until retained provider request identity makes replay exactly-once.
func (repositories *Repositories) LoadRecoverablePlanningTurn(ctx context.Context, graphID string,
	taskID domain.TaskID, runID domain.RunID, repositoryRevision string, requirementRevision uint64) (RecoverablePlanningTurn, error) {
	var encoded, graphState string
	var current uint64
	err := repositories.database.sql.QueryRowContext(ctx, `SELECT frontier.graph_redacted_json, graph.current_revision, graph.state
		FROM planning_graphs AS graph JOIN planning_frontier_revisions AS frontier ON frontier.graph_id=graph.id AND frontier.revision=graph.current_revision
		JOIN tasks AS task ON task.id=graph.task_id AND task.state='running'
		JOIN runs AS run ON run.id=graph.run_id AND run.task_id=graph.task_id AND run.state IN ('starting','running')
		WHERE graph.id=? AND graph.task_id=? AND graph.run_id=? AND graph.repository_revision=? AND graph.requirement_revision=? AND graph.state IN ('planning','awaiting-final-review')`,
		graphID, taskID, runID, repositoryRevision, requirementRevision).Scan(&encoded, &current, &graphState)
	if err != nil {
		return RecoverablePlanningTurn{}, fmt.Errorf("load recoverable planning turn: %w", ErrConflict)
	}
	var graph planning.Graph
	if json.Unmarshal([]byte(encoded), &graph) != nil || graph.Revision != current || graph.Validate() != nil {
		return RecoverablePlanningTurn{}, errors.New("load recoverable planning turn: retained frontier is corrupt")
	}
	var turn PlanningPhaseTurn
	var acceptedRevision *int64
	err = repositories.database.sql.QueryRowContext(ctx, `SELECT id, graph_id, predecessor_revision, phase, subject, state,
		dispatch_key, coalesce(repair_review_id,''), model_identifier, producer_provider, producer_lineage, producer_rank, model_effort, route_basis_redacted, provider_prompt_sha256,
		provider_prompt_redacted, replay_prompt_sha256, replay_prompt_redacted, schema_sha256,
		schema_redacted_json, coalesce(reply_sha256,''), coalesce(reply_redacted,''), coalesce(event_sha256,''),
		coalesce(event_redacted,''), coalesce(usage_redacted_json,''), coalesce(decode_result,''),
		coalesce(semantic_result,''), coalesce(rejection_redacted,''), accepted_revision, turn_source, coalesce(derivation_rule_id,''), coalesce(derivation_rule_version,'')
		FROM planning_phase_turns WHERE graph_id=? AND (predecessor_revision=? OR accepted_revision=?)
		AND (state<>'rejected' OR reply_sha256 IS NOT NULL)
		ORDER BY updated_at_unix_micros DESC, id DESC LIMIT 1`, graphID, current, current).Scan(
		&turn.ID, &turn.GraphID, &turn.PredecessorRevision, &turn.Phase, &turn.Subject, &turn.State, &turn.DispatchKey, &turn.RepairReviewID,
		&turn.ModelIdentifier, &turn.ProducerProvider, &turn.ProducerLineage, &turn.ProducerRank, &turn.ModelEffort, &turn.RouteBasisRedacted, &turn.ProviderPromptSHA256, &turn.ProviderPromptRedacted,
		&turn.ReplayPromptSHA256, &turn.ReplayPromptRedacted, &turn.SchemaSHA256, &turn.SchemaRedactedJSON, &turn.ReplySHA256,
		&turn.ReplyRedacted, &turn.EventSHA256, &turn.EventRedacted, &turn.UsageRedactedJSON, &turn.DecodeResult, &turn.SemanticResult, &turn.RejectionRedacted, &acceptedRevision, &turn.TurnSource, &turn.DerivationRuleID, &turn.DerivationRuleVersion)
	if err != nil {
		return RecoverablePlanningTurn{}, fmt.Errorf("load recoverable planning turn: %w", ErrConflict)
	}
	if acceptedRevision != nil {
		turn.AcceptedRevision = uint64(*acceptedRevision)
	}
	// AcceptPlanningPhase deliberately moves a complete execution frontier to
	// awaiting-final-review before the independent reviewer is dispatched. The
	// recovery loader is also the in-run dispatcher boundary, so excluding that
	// state made the final review unreachable and paused every completed plan.
	// Admit only the exact accepted execution turn; every other phase/state in
	// this graph state remains a conflict.
	if graphState == "awaiting-final-review" &&
		(turn.Phase != planning.PhaseExecution || turn.State != "accepted" || turn.AcceptedRevision != current) {
		return RecoverablePlanningTurn{}, fmt.Errorf("load recoverable planning turn: invalid final-review frontier: %w", ErrConflict)
	}
	var state PlanningRecoveryState
	attempt := uint32(1)
	switch turn.State {
	case "accepted":
		var reviews int
		_ = repositories.database.sql.QueryRowContext(ctx, `SELECT count(*) FROM planning_phase_reviews WHERE graph_id=? AND frontier_revision=?`, graphID, current).Scan(&reviews)
		if reviews != 0 {
			return RecoverablePlanningTurn{}, fmt.Errorf("load recoverable planning turn: reviewed frontier has another scheduler state: %w", ErrConflict)
		}
		state = PlanningRecoveryAcceptedUnreviewed
	case "responded":
		state = PlanningRecoveryResponded
	case "dispatched":
		state = PlanningRecoveryDispatchedUnsafe
	case "rejected":
		var attempts uint32
		if err := repositories.database.sql.QueryRowContext(ctx, `SELECT count(*) FROM planning_phase_turns WHERE graph_id=? AND predecessor_revision=? AND phase=? AND state='rejected' AND reply_sha256 IS NOT NULL`, graphID, current, turn.Phase).Scan(&attempts); err != nil {
			return RecoverablePlanningTurn{}, err
		}
		if attempts >= planningRejectedRetryBudget {
			return RecoverablePlanningTurn{}, fmt.Errorf("load recoverable planning turn: rejected retry budget exhausted: %w", ErrConflict)
		}
		state = PlanningRecoveryRejectedRetry
		// The same count the budget was checked against, not a second query:
		// a concurrent rejected-turn insert between two reads let the
		// returned Attempt exceed the budget this function just validated.
		attempt = attempts + 1
	default:
		return RecoverablePlanningTurn{}, fmt.Errorf("load recoverable planning turn: unsupported state %q: %w", turn.State, ErrConflict)
	}
	return RecoverablePlanningTurn{State: state, Graph: graph, Turn: turn, Attempt: attempt}, nil
}

// planningRejectedRetryBudget bounds retries of a rejected planning turn at
// one frontier. Eight, not five: planningRungFloorForAttempt raises the
// routing floor one rung per pair of rejections from the third attempt on,
// and the budget has to leave room to actually reach the configured ceiling
// before the run is durably paused for operator direction.
const planningRejectedRetryBudget = 8

// LoadBlockedPlanningRepair returns the sealed, unresolved blocking findings
// for the complete same-phase repair chain. A repair must retain earlier
// invariants as well as close the newest finding; otherwise whole-artifact
// regeneration can alternate between two individually valid corrections.
// An unsealed review is indistinguishable from a reviewer still writing
// findings and therefore cannot authorize provider work.
func (repositories *Repositories) LoadBlockedPlanningRepair(ctx context.Context, graphID string,
	taskID domain.TaskID, runID domain.RunID, repositoryRevision string, requirementRevision uint64) (BlockedPlanningRepair, error) {
	var encoded, reviewID, phaseText, subject, report string
	var current uint64
	err := repositories.database.sql.QueryRowContext(ctx, `SELECT frontier.graph_redacted_json,
		graph.current_revision, review.id, turn.phase, turn.subject, review.report_redacted
		FROM planning_graphs AS graph
		JOIN planning_frontier_revisions AS frontier ON frontier.graph_id=graph.id AND frontier.revision=graph.current_revision
		JOIN planning_phase_turns AS turn ON turn.graph_id=graph.id AND turn.accepted_revision=graph.current_revision
		JOIN planning_phase_reviews AS review ON review.graph_id=graph.id AND review.frontier_revision=graph.current_revision AND review.phase_turn_id=turn.id AND review.status='blocked'
		JOIN planning_phase_review_seals AS seal ON seal.review_id=review.id
		JOIN tasks AS task ON task.id=graph.task_id AND task.state='running'
		JOIN runs AS run ON run.id=graph.run_id AND run.task_id=graph.task_id AND run.state IN ('starting','running')
		WHERE graph.id=? AND graph.task_id=? AND graph.run_id=? AND graph.repository_revision=? AND graph.requirement_revision=? AND graph.state='planning'
		AND NOT EXISTS (SELECT 1 FROM planning_phase_turns AS live WHERE live.graph_id=graph.id AND live.predecessor_revision=graph.current_revision AND live.state IN ('dispatched','responded'))`,
		graphID, taskID, runID, repositoryRevision, requirementRevision).Scan(&encoded, &current, &reviewID, &phaseText, &subject, &report)
	if err != nil {
		return BlockedPlanningRepair{}, fmt.Errorf("load blocked planning repair: %w", ErrConflict)
	}
	var graph planning.Graph
	if json.Unmarshal([]byte(encoded), &graph) != nil || graph.Revision != current || graph.Validate() != nil {
		return BlockedPlanningRepair{}, errors.New("load blocked planning repair: retained frontier is corrupt")
	}
	rows, err := repositories.database.sql.QueryContext(ctx, `SELECT finding.id, finding.graph_id, finding.frontier_revision,
		finding.phase_turn_id, finding.phase_review_id, finding.finding_id, finding.severity, finding.artifact_span_redacted,
		finding.invariant_redacted, finding.counterexample_redacted, finding.regression_redacted, finding.disposition, finding.blocks_successors
		FROM planning_hostile_reviews AS finding
		JOIN planning_phase_reviews AS prior_review
		  ON prior_review.id=finding.phase_review_id AND prior_review.graph_id=finding.graph_id
		JOIN planning_phase_review_seals AS prior_seal ON prior_seal.review_id=prior_review.id
		JOIN planning_phase_turns AS prior_turn
		  ON prior_turn.id=prior_review.phase_turn_id AND prior_turn.graph_id=finding.graph_id
		WHERE finding.graph_id=? AND prior_turn.phase=? AND prior_review.frontier_revision<=?
		  AND finding.disposition='confirmed' AND finding.blocks_successors=1
		  AND NOT EXISTS (SELECT 1 FROM planning_hostile_review_resolutions AS resolution
		                  WHERE resolution.review_id=finding.id)
		ORDER BY prior_review.frontier_revision, finding.id`, graphID, phaseText, current)
	if err != nil {
		return BlockedPlanningRepair{}, err
	}
	defer func() { _ = rows.Close() }()
	findings := []RecordPlanningHostileReview{}
	for rows.Next() {
		var finding RecordPlanningHostileReview
		var blocks int
		if err := rows.Scan(&finding.ID, &finding.GraphID, &finding.FrontierRevision, &finding.PhaseTurnID, &finding.PhaseReviewID, &finding.FindingID, &finding.Severity, &finding.ArtifactSpanRedacted, &finding.InvariantRedacted, &finding.CounterexampleRedacted, &finding.RegressionRedacted, &finding.Disposition, &blocks); err != nil {
			return BlockedPlanningRepair{}, err
		}
		finding.BlocksSuccessors = blocks == 1
		findings = append(findings, finding)
	}
	if len(findings) == 0 || !slices.ContainsFunc(findings, func(f RecordPlanningHostileReview) bool { return f.BlocksSuccessors }) {
		return BlockedPlanningRepair{}, fmt.Errorf("load blocked planning repair: no blocking findings: %w", ErrConflict)
	}
	var rejected uint32
	if err := repositories.database.sql.QueryRowContext(ctx, `SELECT count(*) FROM planning_phase_turns
		WHERE graph_id=? AND predecessor_revision=? AND phase=? AND repair_review_id=? AND state='rejected'`,
		graphID, current, phaseText, reviewID).Scan(&rejected); err != nil {
		return BlockedPlanningRepair{}, err
	}
	if rejected >= planningRejectedRetryBudget {
		return BlockedPlanningRepair{}, fmt.Errorf("load blocked planning repair: rejected retry budget exhausted: %w", ErrConflict)
	}
	return BlockedPlanningRepair{Graph: graph, ReviewID: reviewID, Phase: planning.PhaseKind(phaseText), Subject: subject, Report: report, Findings: findings, Attempt: rejected + 1}, nil
}

// LoadReviewedPlanningResume authenticates a paused adaptive-planning
// frontier before any provider is contacted. RecordPlanningPhaseDispatch is
// still the final CAS, so concurrent resumers cannot both spend a turn.
func (repositories *Repositories) LoadReviewedPlanningResume(ctx context.Context, graphID string,
	taskID domain.TaskID, runID domain.RunID, repositoryRevision string, requirementRevision uint64) (ReviewedPlanningResume, error) {
	if repositories == nil || repositories.database == nil || cleanStorageID(graphID) == "" ||
		taskID.String() == "" || runID.String() == "" || strings.TrimSpace(repositoryRevision) == "" || requirementRevision == 0 {
		return ReviewedPlanningResume{}, errors.New("load reviewed planning resume: identity is invalid")
	}
	var encoded, turnID, reviewID string
	var current uint64
	err := repositories.database.sql.QueryRowContext(ctx, `
		SELECT frontier.graph_redacted_json, graph.current_revision, turn.id, review.id
		FROM planning_graphs AS graph
		JOIN planning_frontier_revisions AS frontier
		  ON frontier.graph_id = graph.id AND frontier.revision = graph.current_revision
		JOIN planning_phase_turns AS turn
		  ON turn.graph_id = graph.id AND turn.accepted_revision = graph.current_revision
		JOIN planning_phase_reviews AS review
		  ON review.graph_id = graph.id AND review.frontier_revision = graph.current_revision
		 AND review.phase_turn_id = turn.id AND review.status = 'cleared'
		JOIN planning_phase_review_seals AS seal ON seal.review_id = review.id
		WHERE graph.id = ? AND graph.task_id = ? AND graph.run_id = ?
		  AND graph.repository_revision = ? AND graph.requirement_revision = ?
		  AND graph.state = 'planning'
		  AND EXISTS (SELECT 1 FROM tasks AS task WHERE task.id = graph.task_id AND task.state = 'running')
		  AND EXISTS (SELECT 1 FROM runs AS run WHERE run.id = graph.run_id AND run.task_id = graph.task_id AND run.state IN ('starting','running'))
		  AND NOT EXISTS (
		    SELECT 1 FROM planning_hostile_reviews AS finding
		    WHERE finding.phase_review_id = review.id
		      AND finding.disposition = 'confirmed' AND finding.blocks_successors = 1
		      AND NOT EXISTS (SELECT 1 FROM planning_hostile_review_resolutions AS resolution
		                      WHERE resolution.review_id = finding.id))
		  AND NOT EXISTS (
		    SELECT 1 FROM planning_phase_turns AS live
		    WHERE live.graph_id = graph.id AND live.predecessor_revision = graph.current_revision
		      AND live.state IN ('dispatched','responded','rejected'))`,
		graphID, taskID, runID, repositoryRevision, requirementRevision).Scan(&encoded, &current, &turnID, &reviewID)
	if err != nil {
		return ReviewedPlanningResume{}, fmt.Errorf("load reviewed planning resume: %w", ErrConflict)
	}
	var graph planning.Graph
	if err := json.Unmarshal([]byte(encoded), &graph); err != nil || graph.Revision != current || graph.Validate() != nil {
		return ReviewedPlanningResume{}, errors.New("load reviewed planning resume: retained frontier is corrupt")
	}
	phase, subject, ok := graph.NextRequiredWork()
	if !ok {
		return ReviewedPlanningResume{}, fmt.Errorf("load reviewed planning resume: frontier has no successor: %w", ErrConflict)
	}
	return ReviewedPlanningResume{Graph: graph, AcceptedTurnID: turnID, ReviewID: reviewID, NextPhase: phase, NextSubject: subject}, nil
}

// LoadSealedVerificationExecutionResume loads only the trusted verification
// promotion frontier. It exists because that coordinator mutation has no
// provider phase turn of its own, while execution must consume its exact hash.
func (repositories *Repositories) LoadSealedVerificationExecutionResume(ctx context.Context, graphID string, taskID domain.TaskID, runID domain.RunID) (planning.Graph, error) {
	var encoded string
	var current uint64
	err := repositories.database.sql.QueryRowContext(ctx, `SELECT frontier.graph_redacted_json, graph.current_revision
		FROM planning_graphs AS graph JOIN planning_frontier_revisions AS frontier ON frontier.graph_id=graph.id AND frontier.revision=graph.current_revision
		WHERE graph.id=? AND graph.task_id=? AND graph.run_id=? AND graph.state='planning'
		AND EXISTS (SELECT 1 FROM planning_frontier_revisions AS prior WHERE prior.graph_id=graph.id AND prior.revision=graph.current_revision-1
		AND EXISTS (SELECT 1 FROM planning_phase_reviews AS review JOIN planning_phase_review_seals AS seal ON seal.review_id=review.id WHERE review.graph_id=graph.id AND review.frontier_revision=prior.revision AND review.status='cleared'))`, graphID, taskID, runID).Scan(&encoded, &current)
	if err != nil {
		return planning.Graph{}, fmt.Errorf("load sealed verification execution resume: %w", ErrConflict)
	}
	var graph planning.Graph
	if json.Unmarshal([]byte(encoded), &graph) != nil || graph.Revision != current || graph.Validate() != nil {
		return planning.Graph{}, errors.New("sealed verification frontier is corrupt")
	}
	if err := validateSealedVerificationExecutionFrontier(graph); err != nil {
		return planning.Graph{}, fmt.Errorf("load sealed verification execution resume: %w: %w", err, ErrConflict)
	}
	phase, _, ok := graph.NextRequiredWork()
	if !ok || phase != planning.PhaseExecution {
		return planning.Graph{}, fmt.Errorf("sealed verification frontier does not require execution: %w", ErrConflict)
	}
	return graph, nil
}

func validateSealedVerificationExecutionFrontier(graph planning.Graph) error {
	nodes := make(map[string]planning.Node, len(graph.Nodes))
	for _, node := range graph.Nodes {
		nodes[node.ID] = node
	}
	acceptance, independent, active := false, false, 0
	for _, obligation := range graph.Obligations {
		if obligation.State != planning.ObligationActive {
			continue
		}
		active++
		oracle, ok := nodes[obligation.OracleProvenanceID]
		if obligation.OracleProvenanceID == "" || !ok || oracle.Kind != planning.NodeVerification ||
			oracle.Authority != planning.AuthorityCoordinator || oracle.Verification == nil ||
			oracle.Verification.SchemaVersion != 4 || !slices.Contains(oracle.InputObligationIDs, obligation.ID) ||
			!slices.ContainsFunc(graph.Edges, func(edge planning.Edge) bool {
				return edge.From == obligation.SourceNodeID && edge.To == oracle.ID && edge.Kind == planning.EdgeVerifiedBy
			}) {
			return fmt.Errorf("active obligation %q lacks sealed verification authority", obligation.ID)
		}
		switch oracle.Verification.OracleClass {
		case planning.OracleAcceptance:
			acceptance = true
		case planning.OracleIndependentReview:
			independent = true
		default:
			return fmt.Errorf("active obligation %q uses untrusted oracle class %q", obligation.ID, oracle.Verification.OracleClass)
		}
	}
	if active == 0 || !acceptance || !independent {
		return errors.New("verification frontier lacks composed acceptance and independent-review authority")
	}
	return nil
}

func (repositories *Repositories) CreatePlanningGraph(
	ctx context.Context,
	input CreatePlanningGraph,
) error {
	if repositories == nil || repositories.database == nil {
		return errors.New("create planning graph: repository is unavailable")
	}
	if input.TaskID.IsZero() || input.RunID.IsZero() || cleanStorageID(input.GraphID) == "" ||
		cleanStorageID(input.RepositoryRevision) == "" || input.RequirementRevision == 0 {
		return errors.New("create planning graph: binding or initial revision is invalid")
	}
	_, micros := repositories.timestamp()
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		var body, expectedSHA string
		if err := transaction.sql.QueryRowContext(ctx,
			`SELECT message.body_redacted, requirement.original_body_sha256
			 FROM task_requirement_revisions AS requirement
			 JOIN messages AS message ON message.id = requirement.message_id
			 JOIN runs AS run ON run.id = ? AND run.task_id = requirement.task_id
			 WHERE requirement.task_id = ? AND requirement.revision = ?`,
			input.RunID, input.TaskID, input.RequirementRevision).Scan(&body, &expectedSHA); err != nil {
			return fmt.Errorf("load planning seed authority: %w", ErrConflict)
		}
		graph, err := planning.NewSeed(planning.SeedInput{GraphID: input.GraphID,
			RepositoryRevision: input.RepositoryRevision, RequirementRevision: input.RequirementRevision,
			RequirementBody: body, RequirementSHA256: expectedSHA})
		if err != nil {
			return fmt.Errorf("construct planning seed: %w", err)
		}
		encoded, digest, err := encodedPlanningGraph(graph)
		if err != nil {
			return fmt.Errorf("encode planning seed: %w", err)
		}
		if _, err := transaction.sql.ExecContext(ctx,
			`INSERT INTO planning_graphs (
				id, task_id, run_id, schema_version, repository_revision, requirement_revision,
				max_phase_nodes, current_revision, state,
				created_at_unix_micros, updated_at_unix_micros
			) VALUES (?, ?, ?, ?, ?, ?, ?, 1, 'planning', ?, ?)`,
			graph.ID, input.TaskID, input.RunID, graph.SchemaVersion,
			graph.RepositoryRevision, graph.RequirementRevision, graph.MaxPhaseNodes, micros, micros); err != nil {
			return repositoryWriteError("insert planning graph", err)
		}
		if _, err := transaction.sql.ExecContext(ctx,
			`INSERT INTO planning_frontier_revisions (
				graph_id, revision, predecessor_revision, graph_sha256,
				graph_redacted_json, created_at_unix_micros
			) VALUES (?, 1, 0, ?, ?, ?)`,
			graph.ID, digest, string(encoded), micros); err != nil {
			return repositoryWriteError("insert initial planning frontier", err)
		}
		return nil
	})
	return err
}

func (repositories *Repositories) RecordPlanningPhaseDispatch(
	ctx context.Context,
	input RecordPlanningPhaseDispatch,
) error {
	if repositories == nil || repositories.database == nil {
		return errors.New("record planning phase dispatch: repository is unavailable")
	}
	if input.TurnSource == "" {
		input.TurnSource = "provider"
	}
	if err := validatePlanningDispatch(input); err != nil {
		return err
	}
	var frontierJSON string
	if err := repositories.database.sql.QueryRowContext(ctx,
		`SELECT frontier.graph_redacted_json
		 FROM planning_graphs AS graph
		 JOIN planning_frontier_revisions AS frontier
		   ON frontier.graph_id = graph.id AND frontier.revision = graph.current_revision
		 JOIN tasks AS task ON task.id = graph.task_id AND task.state = 'running'
		 JOIN runs AS run ON run.id = graph.run_id AND run.task_id = graph.task_id
		   AND run.state IN ('starting','running')
		 WHERE graph.id = ? AND graph.current_revision = ? AND graph.state = 'planning'`,
		input.GraphID, input.PredecessorRevision).Scan(&frontierJSON); err != nil {
		return fmt.Errorf("load planning dispatch frontier: %w", ErrConflict)
	}
	var frontier planning.Graph
	if err := json.Unmarshal([]byte(frontierJSON), &frontier); err != nil {
		return fmt.Errorf("decode planning dispatch frontier: %w", err)
	}
	if input.RepairReviewID == "" {
		next, subject, ok := frontier.NextRequiredWork()
		// A profile that omits the architecture phase still needs the
		// architecture ARTIFACT before behavior can derive: the coordinator's
		// degenerate-partition derivation is behavior's prerequisite, worked
		// at the behavior frontier as a zero-cost trusted turn (rung 100 r8;
		// see architecture-degenerate-quotient-v1). Only that exact derived
		// rule may dispatch out of phase, and only when behavior is next.
		degeneratePrerequisite := ok && next == planning.PhaseBehavior &&
			input.Phase == planning.PhaseArchitecture &&
			input.TurnSource == "coordinator-derivation" &&
			input.DerivationRuleID == "architecture-degenerate-quotient"
		if !degeneratePrerequisite && (!ok || next != input.Phase || subject != "" && subject != input.Subject) {
			return fmt.Errorf("record planning phase dispatch: phase %q is not next required phase %q: %w", input.Phase, next, ErrConflict)
		}
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		result, err := transaction.sql.ExecContext(ctx,
			`INSERT INTO planning_phase_turns (
			id, graph_id, predecessor_revision, phase, subject, state,
			dispatch_key, repair_review_id, model_identifier, producer_provider,
			producer_lineage, producer_rank, model_effort, route_basis_redacted,
			provider_prompt_sha256, provider_prompt_redacted,
			replay_prompt_sha256, replay_prompt_redacted,
			schema_sha256, schema_redacted_json,
			turn_source, derivation_rule_id, derivation_rule_version,
			created_at_unix_micros, updated_at_unix_micros
		) SELECT ?, ?, ?, ?, ?, 'dispatched',
		         ?, ?, ?, ?, ?, ?, ?, ?,
		         ?, ?,
		         ?, ?,
		         ?, ?,
		         ?, ?, ?,
		         ?, ?
		WHERE EXISTS (
			SELECT 1 FROM planning_graphs AS graph
			JOIN tasks AS task ON task.id = graph.task_id AND task.state = 'running'
			JOIN runs AS run ON run.id = graph.run_id AND run.task_id = graph.task_id
			  AND run.state IN ('starting','running')
			WHERE graph.id = ? AND graph.current_revision = ? AND graph.state = 'planning'
			  AND (
			    (? IS NULL AND (
			      NOT EXISTS (
			        SELECT 1 FROM planning_phase_turns AS accepted_turn
			        WHERE accepted_turn.graph_id = ?
			          AND accepted_turn.accepted_revision = ?
			      )
			      OR EXISTS (
			        SELECT 1 FROM planning_phase_reviews AS phase_review
			        JOIN planning_phase_review_seals AS seal ON seal.review_id = phase_review.id
			        WHERE phase_review.graph_id = ?
			          AND phase_review.frontier_revision = ?
			          AND phase_review.status = 'cleared'
			      )
			    ))
			    OR
			    (? IS NOT NULL AND EXISTS (
			      SELECT 1 FROM planning_phase_reviews AS phase_review
			      JOIN planning_phase_review_seals AS seal ON seal.review_id = phase_review.id
			      JOIN planning_phase_turns AS reviewed_turn ON reviewed_turn.id = phase_review.phase_turn_id
			      WHERE phase_review.id = ? AND phase_review.graph_id = ?
			        AND phase_review.frontier_revision = ?
			        AND phase_review.status = 'blocked'
			        AND reviewed_turn.phase = ?
			        AND EXISTS (SELECT 1 FROM planning_hostile_reviews AS review
			                    WHERE review.phase_review_id = phase_review.id
			                      AND review.disposition = 'confirmed' AND review.blocks_successors = 1)
			    ))
			    OR
			    (? IS NOT NULL AND ? IS NOT NULL AND EXISTS (
			      SELECT 1 FROM repair_epoch_reviews AS epoch_review
			      JOIN repair_epochs AS epoch ON epoch.id = epoch_review.epoch_id
			      JOIN repair_epoch_review_payloads AS payload ON payload.review_id = epoch_review.id
			      JOIN repair_batches AS batch ON batch.epoch_id = epoch.id
			        AND batch.source_review_id = epoch_review.id
			        AND batch.base_candidate_sha256 = epoch_review.candidate_sha256
			      JOIN repair_groups AS repair_group ON repair_group.id = ?
			        AND repair_group.epoch_id = epoch.id
			        AND repair_group.current_attempt_id = ?
			        AND repair_group.base_candidate_sha256 = epoch_review.candidate_sha256
			      JOIN repair_group_attempts AS repair_attempt ON repair_attempt.id = ?
			        AND repair_attempt.group_id = repair_group.id
			      WHERE epoch_review.id = ? AND epoch_review.status = 'blocked' AND epoch_review.sealed = 1
			        AND epoch.id = ? AND epoch.graph_id = graph.id
			        AND epoch.frontier_revision = graph.current_revision
			        AND epoch.state IN ('epoch-open','patching','integrating','reviewing')
			        AND repair_group.state = 'running'
			        AND repair_attempt.state IN ('running','result-persisted')
			        AND json_extract(payload.payload_redacted_json, '$.phase') = ?
			    ))
			  )
		)`,
			input.ID, input.GraphID, input.PredecessorRevision, input.Phase,
			input.Subject, input.DispatchKey, nullablePlanningString(input.RepairReviewID),
			input.ModelIdentifier, input.ProducerProvider, input.ProducerLineage, input.ProducerRank, input.ModelEffort,
			input.RouteBasisRedacted, input.ProviderPromptSHA256,
			input.ProviderPromptRedacted, input.ReplayPromptSHA256,
			input.ReplayPromptRedacted, input.SchemaSHA256, input.SchemaRedactedJSON,
			input.TurnSource, nullablePlanningString(input.DerivationRuleID), nullablePlanningString(input.DerivationRuleVersion),
			micros, micros,
			input.GraphID, input.PredecessorRevision,
			nullablePlanningString(input.RepairReviewID), input.GraphID, input.PredecessorRevision,
			input.GraphID, input.PredecessorRevision,
			nullablePlanningString(input.RepairReviewID), input.RepairReviewID, input.GraphID,
			input.PredecessorRevision, input.Phase,
			nullablePlanningString(input.RepairReviewID), nullableDomainString(input.RepairEpochID), nullableDomainString(input.RepairGroupID),
			nullableDomainString(input.RepairAttemptID), nullableDomainString(input.RepairAttemptID), input.RepairReviewID, nullableDomainString(input.RepairEpochID), input.Phase)
		if err != nil {
			return repositoryWriteError("record planning phase dispatch", err)
		}
		if changed, _ := result.RowsAffected(); changed != 1 {
			return fmt.Errorf("record planning phase dispatch: %w", ErrConflict)
		}
		return nil
	})
}

func (repositories *Repositories) RecordPlanningPhaseResponse(
	ctx context.Context,
	input RecordPlanningPhaseResponse,
) error {
	if repositories == nil || repositories.database == nil {
		return errors.New("record planning phase response: repository is unavailable")
	}
	if input.ResponseProvenance != nil {
		if err := validatePlanningResponseProvenance(*input.ResponseProvenance); err != nil {
			return fmt.Errorf("record planning phase response provenance: %w", err)
		}
		if input.ResponseProvenance.PhaseTurnID != input.ID {
			return errors.New("record planning phase response provenance names a different phase turn")
		}
	}
	if cleanStorageID(input.ID) == "" || !validPlanningBody(input.ReplyRedacted) ||
		!validPlanningBody(input.EventRedacted) ||
		planningBodySHA(input.ReplyRedacted) != input.ReplySHA256 ||
		planningBodySHA(input.EventRedacted) != input.EventSHA256 ||
		!json.Valid([]byte(input.UsageRedactedJSON)) ||
		input.SemanticAccepted && !input.DecodeAccepted {
		return errors.New("record planning phase response: evidence is invalid")
	}
	decodeResult, semanticResult := "rejected", "rejected"
	if input.DecodeAccepted {
		decodeResult = "accepted"
	}
	if input.SemanticAccepted {
		semanticResult = "accepted"
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		result, err := transaction.sql.ExecContext(ctx,
			`UPDATE planning_phase_turns
		 SET state = 'responded', reply_sha256 = ?, reply_redacted = ?,
		     event_sha256 = ?, event_redacted = ?,
		     usage_redacted_json = ?, decode_result = ?, semantic_result = ?,
		     updated_at_unix_micros = ?
		 WHERE id = ? AND state = 'dispatched'`,
			input.ReplySHA256, input.ReplyRedacted, input.EventSHA256,
			input.EventRedacted, input.UsageRedactedJSON,
			decodeResult, semanticResult, micros, input.ID)
		if err != nil {
			return repositoryWriteError("record planning phase response", err)
		}
		if changed, _ := result.RowsAffected(); changed != 1 {
			return fmt.Errorf("record planning phase response: %w", ErrConflict)
		}
		if input.ResponseProvenance != nil {
			if err := recordPlanningResponseProvenanceTx(ctx, transaction, *input.ResponseProvenance, micros); err != nil {
				return err
			}
		}
		return nil
	})
}

func (repositories *Repositories) PlanningPhaseTurnByDispatchKey(
	ctx context.Context,
	graphID string,
	dispatchKey string,
) (PlanningPhaseTurn, error) {
	if repositories == nil || repositories.database == nil {
		return PlanningPhaseTurn{}, errors.New("read planning phase turn: repository is unavailable")
	}
	if cleanStorageID(graphID) == "" || cleanStorageID(dispatchKey) == "" {
		return PlanningPhaseTurn{}, errors.New("read planning phase turn: identity is invalid")
	}
	var turn PlanningPhaseTurn
	var acceptedRevision *int64
	err := repositories.database.sql.QueryRowContext(ctx,
		`SELECT id, graph_id, predecessor_revision, phase, subject, state,
		        dispatch_key, coalesce(repair_review_id, ''), model_identifier, producer_provider, producer_lineage, producer_rank, model_effort, route_basis_redacted,
		        provider_prompt_sha256, provider_prompt_redacted,
		        replay_prompt_sha256, replay_prompt_redacted,
		        schema_sha256, schema_redacted_json,
		        coalesce(reply_sha256, ''), coalesce(reply_redacted, ''),
		        coalesce(event_sha256, ''), coalesce(event_redacted, ''),
		        coalesce(usage_redacted_json, ''), coalesce(decode_result, ''),
		        coalesce(semantic_result, ''), coalesce(rejection_redacted, ''),
		        accepted_revision, turn_source, coalesce(derivation_rule_id,''), coalesce(derivation_rule_version,'')
		 FROM planning_phase_turns WHERE graph_id = ? AND dispatch_key = ?`,
		graphID, dispatchKey).Scan(
		&turn.ID, &turn.GraphID, &turn.PredecessorRevision, &turn.Phase,
		&turn.Subject, &turn.State, &turn.DispatchKey, &turn.RepairReviewID, &turn.ModelIdentifier,
		&turn.ProducerProvider, &turn.ProducerLineage, &turn.ProducerRank, &turn.ModelEffort, &turn.RouteBasisRedacted,
		&turn.ProviderPromptSHA256, &turn.ProviderPromptRedacted,
		&turn.ReplayPromptSHA256, &turn.ReplayPromptRedacted,
		&turn.SchemaSHA256, &turn.SchemaRedactedJSON,
		&turn.ReplySHA256, &turn.ReplyRedacted, &turn.EventSHA256,
		&turn.EventRedacted, &turn.UsageRedactedJSON, &turn.DecodeResult,
		&turn.SemanticResult, &turn.RejectionRedacted, &acceptedRevision, &turn.TurnSource, &turn.DerivationRuleID, &turn.DerivationRuleVersion)
	if err != nil {
		return PlanningPhaseTurn{}, classify("read planning phase turn", err)
	}
	if acceptedRevision != nil {
		turn.AcceptedRevision = uint64(*acceptedRevision)
	}
	return turn, nil
}

// ListPlanningPhaseRejections returns every rejection this graph has
// retained from a provider turn whose reply actually arrived, oldest
// first. This is the read side of the PIPE-151bo run-global rejection
// bound: the coordinator normalizes these against the current retry report
// so a rejection the run already paid for keeps counting toward the
// three-strike abandonment across cascade re-entries — rung 6 re-entered
// its interface cascade three times and paid eight sol turns for one
// unchanged rejection because the in-memory streak started blind each
// time.
//
// Only a turn whose reply was retained counts (reply_sha256 not null):
// AbandonPlanningPhaseDispatch also records state='rejected' for a turn
// lost at the transport before any answer existed, and counting THOSE
// would let dropped sockets walk a run toward abandonment.
func (repositories *Repositories) ListPlanningPhaseRejections(
	ctx context.Context,
	graphID string,
) ([]string, error) {
	if repositories == nil || repositories.database == nil {
		return nil, errors.New("list planning rejections: repository is unavailable")
	}
	if cleanStorageID(graphID) == "" {
		return nil, errors.New("list planning rejections: identity is invalid")
	}
	rows, err := repositories.database.sql.QueryContext(ctx,
		`SELECT coalesce(rejection_redacted, '')
		 FROM planning_phase_turns
		 WHERE graph_id = ? AND state = 'rejected'
		   AND reply_sha256 IS NOT NULL AND rejection_redacted IS NOT NULL
		 ORDER BY created_at_unix_micros ASC`,
		graphID)
	if err != nil {
		return nil, classify("list planning rejections", err)
	}
	defer func() { _ = rows.Close() }()
	var rejections []string
	for rows.Next() {
		var rejection string
		if err := rows.Scan(&rejection); err != nil {
			return nil, classify("list planning rejections", err)
		}
		if strings.TrimSpace(rejection) != "" {
			rejections = append(rejections, rejection)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, classify("list planning rejections", err)
	}
	return rejections, nil
}

func (repositories *Repositories) AcceptPlanningPhase(
	ctx context.Context,
	turnID string,
	expectedRevision uint64,
	graph planning.Graph,
	compileOptions *planning.CompileOptions,
) error {
	return repositories.AcceptPlanningPhaseWithAnnotations(
		ctx, turnID, expectedRevision, graph, compileOptions, nil,
	)
}

// AcceptPlanningPhaseWithAnnotations accepts a phase and, in the same
// transaction, retains the gate annotations that admitting the candidate
// produced (PIPE-147b).
//
// It is a separate entry point rather than a sixth parameter on
// AcceptPlanningPhase because exactly one of the twelve acceptance sites
// produces annotations, and widening the shared signature would put an
// always-nil argument at the other eleven.
//
// The atomicity is the point. Writing the annotations after acceptance would
// admit a crash window in which an accepted revision exists with no record of
// what the host changed to accept it -- which is indistinguishable from a
// candidate that needed no correction, and is exactly the silence these records
// exist to prevent.
func (repositories *Repositories) AcceptPlanningPhaseWithAnnotations(
	ctx context.Context,
	turnID string,
	expectedRevision uint64,
	graph planning.Graph,
	compileOptions *planning.CompileOptions,
	annotations []RecordPlanningGateAnnotation,
) error {
	if repositories == nil || repositories.database == nil {
		return errors.New("accept planning phase: repository is unavailable")
	}
	if err := validatePlanningGateAnnotations(annotations); err != nil {
		return fmt.Errorf("accept planning phase: %w", err)
	}
	if cleanStorageID(turnID) == "" || graph.Revision != expectedRevision+1 {
		return errors.New("accept planning phase: turn or revision is invalid")
	}
	encoded, digest, err := encodedPlanningGraph(graph)
	if err != nil {
		return fmt.Errorf("accept planning phase: %w", err)
	}
	var compiledHash any
	var compiledJSON any
	var compilePolicyID any
	var compilePolicySHA any
	if compileOptions != nil {
		compiled, err := planning.Compile(graph, *compileOptions)
		if err != nil {
			return fmt.Errorf("accept planning phase: deterministic compilation: %w", err)
		}
		if !validPlanningSHA(compiled.PlanSHA256) || len(compiled.CanonicalJSON) > maximumPlanningSnapshotBytes {
			return errors.New("accept planning phase: compiled plan is invalid")
		}
		if err := planning.ValidateCompiledPlanEncoding(compiled); err != nil {
			return fmt.Errorf("accept planning phase: %w", err)
		}
		compiledHash, compiledJSON = compiled.PlanSHA256, string(compiled.CanonicalJSON)
		compilePolicyID, compilePolicySHA = compiled.CompilePolicyID, compiled.CompilePolicySHA256
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		var previousJSON string
		var acceptedPhase planning.PhaseKind
		var repairReviewID string
		if err := transaction.sql.QueryRowContext(ctx,
			`SELECT frontier.graph_redacted_json, turn.phase,
			        coalesce(turn.repair_review_id, '')
			 FROM planning_graphs AS graph
			 JOIN planning_frontier_revisions AS frontier
			   ON frontier.graph_id = graph.id AND frontier.revision = graph.current_revision
			 JOIN planning_phase_turns AS turn ON turn.id = ? AND turn.graph_id = graph.id
			 WHERE graph.id = ? AND graph.current_revision = ? AND graph.state = 'planning'
			   AND graph.schema_version = ? AND graph.repository_revision = ?
			   AND graph.max_phase_nodes = ?`,
			turnID, graph.ID, expectedRevision, graph.SchemaVersion,
			graph.RepositoryRevision, graph.MaxPhaseNodes).Scan(
			&previousJSON, &acceptedPhase, &repairReviewID); err != nil {
			return fmt.Errorf("load predecessor planning frontier: %w", ErrConflict)
		}
		var previous planning.Graph
		if err := json.Unmarshal([]byte(previousJSON), &previous); err != nil {
			return fmt.Errorf("decode predecessor planning frontier: %w", err)
		}
		if err := planning.ValidateTransition(previous, graph, acceptedPhase); err != nil {
			return fmt.Errorf("accept planning phase transition: %w", err)
		}
		result, err := transaction.sql.ExecContext(ctx,
			`UPDATE planning_graphs
			 SET current_revision = ?, updated_at_unix_micros = ?,
			     state = CASE WHEN ? IS NULL THEN state ELSE 'awaiting-final-review' END
			 WHERE id = ? AND current_revision = ? AND state = 'planning'`,
			graph.Revision, micros, compiledHash, graph.ID, expectedRevision)
		if err != nil {
			return repositoryWriteError("advance planning graph frontier", err)
		}
		if changed, _ := result.RowsAffected(); changed != 1 {
			return fmt.Errorf("advance planning graph frontier: %w", ErrConflict)
		}
		if _, err := transaction.sql.ExecContext(ctx,
			`INSERT INTO planning_frontier_revisions (
				graph_id, revision, predecessor_revision, graph_sha256,
				graph_redacted_json, compiled_plan_sha256,
				compiled_plan_redacted_json, compile_policy_id, compile_policy_sha256,
				created_at_unix_micros
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			graph.ID, graph.Revision, expectedRevision, digest, string(encoded),
			compiledHash, compiledJSON, compilePolicyID, compilePolicySHA, micros); err != nil {
			return repositoryWriteError("insert planning frontier", err)
		}
		turn, err := transaction.sql.ExecContext(ctx,
			`UPDATE planning_phase_turns
			 SET state = 'accepted', accepted_revision = ?, updated_at_unix_micros = ?
			 WHERE id = ? AND graph_id = ? AND predecessor_revision = ?
			   AND state = 'responded' AND decode_result = 'accepted'
			   AND semantic_result = 'accepted'`,
			graph.Revision, micros, turnID, graph.ID, expectedRevision)
		if err != nil {
			return repositoryWriteError("accept planning phase turn", err)
		}
		if changed, _ := turn.RowsAffected(); changed != 1 {
			return fmt.Errorf("accept planning phase turn: %w", ErrConflict)
		}
		// After the turn's accepted_revision is set, so the trigger binding an
		// annotation to the turn that accepted its revision can see it.
		return insertPlanningGateAnnotations(
			ctx, transaction, graph.ID, graph.Revision, turnID, micros, annotations,
		)
	})
}

func (repositories *Repositories) RejectPlanningPhase(
	ctx context.Context,
	input RejectPlanningPhase,
) error {
	if repositories == nil || repositories.database == nil {
		return errors.New("reject planning phase: repository is unavailable")
	}
	if cleanStorageID(input.ID) == "" || strings.TrimSpace(input.ReasonRedacted) == "" ||
		len(input.ReasonRedacted) > 8192 {
		return errors.New("reject planning phase: evidence is invalid")
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		result, err := transaction.sql.ExecContext(ctx,
			`UPDATE planning_phase_turns
		 SET state = 'rejected', rejection_redacted = ?, updated_at_unix_micros = ?
		 WHERE id = ? AND state = 'responded'`, input.ReasonRedacted, micros, input.ID)
		if err != nil {
			return repositoryWriteError("reject planning phase", err)
		}
		if changed, _ := result.RowsAffected(); changed != 1 {
			return fmt.Errorf("reject planning phase: %w", ErrConflict)
		}
		return nil
	})
}

// AbandonPlanningPhaseDispatch records that a process lost ownership of a
// provider call before any response was retained. It never accepts or invents
// model output; it only closes the exact dispatched turn so its owning repair
// attempt can be failed and safely retried by the durable scheduler.
func (repositories *Repositories) AbandonPlanningPhaseDispatch(ctx context.Context, input RejectPlanningPhase) error {
	if repositories == nil || repositories.database == nil {
		return errors.New("abandon planning phase dispatch: repository is unavailable")
	}
	if cleanStorageID(input.ID) == "" || strings.TrimSpace(input.ReasonRedacted) == "" || len(input.ReasonRedacted) > 8192 {
		return errors.New("abandon planning phase dispatch: evidence is invalid")
	}
	_, micros := repositories.timestamp()
	result, err := repositories.database.sql.ExecContext(ctx, `UPDATE planning_phase_turns SET state='rejected', rejection_redacted=?, updated_at_unix_micros=? WHERE id=? AND state='dispatched' AND reply_sha256 IS NULL`, input.ReasonRedacted, micros, input.ID)
	if err != nil {
		return repositoryWriteError("abandon planning phase dispatch", err)
	}
	if changed, _ := result.RowsAffected(); changed != 1 {
		return fmt.Errorf("abandon planning phase dispatch: %w", ErrConflict)
	}
	return nil
}

func (repositories *Repositories) recordUnsealedPlanningHostileReviewForLegacyTest(
	ctx context.Context,
	input RecordPlanningHostileReview,
) error {
	if repositories == nil || repositories.database == nil {
		return errors.New("record planning hostile review: repository is unavailable")
	}
	if cleanStorageID(input.ID) == "" || cleanStorageID(input.GraphID) == "" ||
		input.FrontierRevision == 0 || cleanStorageID(input.PhaseTurnID) == "" ||
		cleanStorageID(input.PhaseReviewID) == "" ||
		cleanStorageID(input.FindingID) == "" ||
		!oneOf(input.Severity, "blocker", "high", "medium", "low") ||
		!oneOf(input.Disposition, "confirmed", "duplicate", "unsupported", "accepted-limitation") {
		return errors.New("record planning hostile review: identity is invalid")
	}
	if input.BlocksSuccessors != (input.Disposition == "confirmed" &&
		oneOf(input.Severity, "blocker", "high")) {
		return errors.New("record planning hostile review: blocking disposition is inconsistent")
	}
	for _, value := range []string{input.ArtifactSpanRedacted, input.InvariantRedacted,
		input.CounterexampleRedacted, input.RegressionRedacted} {
		if strings.TrimSpace(value) == "" || len(value) > 8192 {
			return errors.New("record planning hostile review: evidence is invalid")
		}
	}
	blocks := 0
	if input.BlocksSuccessors {
		blocks = 1
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		result, err := transaction.sql.ExecContext(ctx,
			`INSERT INTO planning_hostile_reviews (
			id, graph_id, frontier_revision, phase_turn_id, phase_review_id, finding_id,
			severity, artifact_span_redacted, invariant_redacted,
			counterexample_redacted, regression_redacted, disposition,
			blocks_successors, created_at_unix_micros
		) SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
		WHERE EXISTS (
			SELECT 1 FROM planning_phase_turns AS turn
			JOIN planning_phase_reviews AS phase_review
			  ON phase_review.id = ? AND phase_review.phase_turn_id = turn.id
			WHERE turn.id = ? AND turn.graph_id = ? AND turn.accepted_revision = ?
			  AND phase_review.status = 'blocked'
		)`,
			input.ID, input.GraphID, input.FrontierRevision, input.PhaseTurnID,
			input.PhaseReviewID, input.FindingID, input.Severity, input.ArtifactSpanRedacted,
			input.InvariantRedacted, input.CounterexampleRedacted,
			input.RegressionRedacted, input.Disposition, blocks, micros,
			input.PhaseReviewID, input.PhaseTurnID, input.GraphID, input.FrontierRevision)
		if err != nil {
			return repositoryWriteError("record planning hostile review", err)
		}
		if changed, _ := result.RowsAffected(); changed != 1 {
			return fmt.Errorf("record planning hostile review: %w", ErrConflict)
		}
		return nil
	})
}

func (repositories *Repositories) recordUnsealedPlanningPhaseReviewForLegacyTest(
	ctx context.Context,
	input RecordPlanningPhaseReview,
) error {
	if repositories == nil || repositories.database == nil {
		return errors.New("record planning phase review: repository is unavailable")
	}
	if cleanStorageID(input.ID) == "" || cleanStorageID(input.GraphID) == "" ||
		input.FrontierRevision == 0 || cleanStorageID(input.PhaseTurnID) == "" ||
		cleanStorageID(input.ReviewerIdentifier) == "" || cleanStorageID(input.ReviewerProvider) == "" ||
		cleanStorageID(input.ReviewerLineage) == "" || input.ReviewerRank == 0 ||
		!oneOf(input.Status, "cleared", "blocked") ||
		!validPlanningBody(input.ReportRedacted) ||
		planningBodySHA(input.ReportRedacted) != input.ReportSHA256 {
		return errors.New("record planning phase review: evidence is invalid")
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		result, err := transaction.sql.ExecContext(ctx,
			`INSERT INTO planning_phase_reviews (
			id, graph_id, frontier_revision, phase_turn_id,
			reviewer_identifier, reviewer_provider, reviewer_lineage, reviewer_rank,
			status, report_sha256, report_redacted,
			created_at_unix_micros
		) SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
		WHERE EXISTS (
			SELECT 1 FROM planning_phase_turns
			WHERE id = ? AND graph_id = ? AND accepted_revision = ?
			  AND model_identifier <> ? AND producer_provider <> ?
			  AND producer_lineage <> ? AND producer_rank <= ?
		)`, input.ID, input.GraphID, input.FrontierRevision, input.PhaseTurnID,
			input.ReviewerIdentifier, input.ReviewerProvider, input.ReviewerLineage, input.ReviewerRank,
			input.Status, input.ReportSHA256, input.ReportRedacted, micros,
			input.PhaseTurnID, input.GraphID,
			input.FrontierRevision, input.ReviewerIdentifier, input.ReviewerProvider,
			input.ReviewerLineage, input.ReviewerRank)
		if err != nil {
			return repositoryWriteError("record planning phase review", err)
		}
		if changed, _ := result.RowsAffected(); changed != 1 {
			return fmt.Errorf("record planning phase review: %w", ErrConflict)
		}
		return nil
	})
}

func (repositories *Repositories) applyPlanningScreeningsForTest(ctx context.Context, graphID string,
	expectedRevision uint64, screened []planning.FeatureEvidence) (planning.Graph, error) {
	return repositories.applyTrustedPlanningMutation(ctx, graphID, expectedRevision, false,
		func(_ *Transaction, graph planning.Graph) (planning.Graph, error) {
			return planning.ApplyTrustedScreenings(graph, screened)
		})
}

func (repositories *Repositories) promotePlanningVerificationForTest(ctx context.Context, graphID string,
	expectedRevision uint64, evidence planning.TrustedEvidence) (planning.Graph, error) {
	return repositories.applyTrustedPlanningMutation(ctx, graphID, expectedRevision, true,
		func(_ *Transaction, graph planning.Graph) (planning.Graph, error) {
			return planning.PromoteVerification(graph, evidence)
		})
}

// SealPlanningVerificationFrontier atomically composes requirement acceptance
// and independent-review authority from one exact reviewed predecessor.
func (repositories *Repositories) SealPlanningVerificationFrontier(ctx context.Context, graphID string,
	expectedRevision, requirementRevision uint64, acceptanceSourceID, reviewSourceID string) (planning.Graph, error) {
	if requirementRevision == 0 || cleanStorageID(acceptanceSourceID) == "" || cleanStorageID(reviewSourceID) == "" {
		return planning.Graph{}, errors.New("planning verification evidence keys are invalid")
	}
	return repositories.applyTrustedPlanningMutation(ctx, graphID, expectedRevision, true,
		func(transaction *Transaction, graph planning.Graph) (planning.Graph, error) {
			var analysisJSON, contentSHA string
			if err := transaction.sql.QueryRowContext(ctx,
				`SELECT analysis_json, content_sha256 FROM task_requirement_revisions AS requirement
				 JOIN planning_graphs AS planning_graph ON planning_graph.task_id = requirement.task_id
				 WHERE planning_graph.id = ? AND planning_graph.requirement_revision = ?
				   AND requirement.revision = planning_graph.requirement_revision`, graphID, requirementRevision).Scan(&analysisJSON, &contentSHA); err != nil {
				return planning.Graph{}, fmt.Errorf("load acceptance evidence: %w", ErrConflict)
			}
			var analysis RequirementAnalysis
			if json.Unmarshal([]byte(analysisJSON), &analysis) != nil || analysis.Validate() != nil ||
				hashJSON(analysisJSON) != contentSHA {
				return planning.Graph{}, errors.New("acceptance evidence is corrupt")
			}
			sourceIndex := slices.IndexFunc(graph.Nodes, func(node planning.Node) bool { return node.ID == acceptanceSourceID })
			if sourceIndex < 0 {
				return planning.Graph{}, errors.New("acceptance proposal is missing")
			}
			covered := []string{}
			for _, obligationID := range graph.Nodes[sourceIndex].InputObligationIDs {
				for _, obligation := range graph.Obligations {
					if obligation.ID == obligationID && obligation.Authority == planning.AuthorityUser &&
						obligation.SourceNodeID == "intent-1" {
						covered = append(covered, obligationID)
					}
				}
			}
			if len(covered) != len(graph.Nodes[sourceIndex].InputObligationIDs) {
				return planning.Graph{}, errors.New("requirement acceptance proposal includes uncovered obligations")
			}
			composed, err := planning.PromoteVerification(graph, planning.TrustedEvidence{
				ID: fmt.Sprintf("requirement-acceptance-%d", requirementRevision), SHA256: contentSHA,
				OracleClass: planning.OracleAcceptance, RuleID: "promote-exact-acceptance",
				RuleVersion: "v1", SourceNodeID: acceptanceSourceID})
			if err != nil {
				return planning.Graph{}, err
			}
			acceptanceOracleID := promotedOracleID(composed, graph)
			// Compose in memory into the same successor revision.
			composed.Revision = graph.Revision
			sourceIndex = slices.IndexFunc(composed.Nodes, func(node planning.Node) bool { return node.ID == reviewSourceID })
			if sourceIndex < 0 {
				return planning.Graph{}, errors.New("independent review proposal is missing")
			}
			source := composed.Nodes[sourceIndex]
			if source.Verification == nil || source.Verification.OracleClass != planning.OracleImplementationCandidate || source.Verification.Strategy != "property-feasibility-optimality" {
				return planning.Graph{}, errors.New("independent review proposal has wrong candidate class")
			}
			for _, obligationID := range source.InputObligationIDs {
				index := slices.IndexFunc(composed.Obligations, func(obligation planning.Obligation) bool { return obligation.ID == obligationID })
				if index < 0 || composed.Obligations[index].State != planning.ObligationActive ||
					slices.Contains([]planning.AuthorityClass{planning.AuthorityUser}, composed.Obligations[index].Authority) {
					return planning.Graph{}, errors.New("independent review proposal covers non-model authority")
				}
			}
			var reviewID, reportSHA string
			if err := transaction.sql.QueryRowContext(ctx,
				`SELECT id, report_sha256 FROM planning_phase_reviews
				 WHERE graph_id = ? AND frontier_revision = ? AND status = 'cleared'`,
				graphID, graph.Revision).Scan(&reviewID, &reportSHA); err != nil {
				return planning.Graph{}, fmt.Errorf("load independent review evidence: %w", ErrConflict)
			}
			if !validPlanningSHA(reportSHA) {
				return planning.Graph{}, errors.New("independent review evidence has invalid identity")
			}
			sealed, err := planning.PromoteVerification(composed, planning.TrustedEvidence{ID: reviewID,
				SHA256: reportSHA, OracleClass: planning.OracleIndependentReview,
				RuleID: "promote-independent-review", RuleVersion: "v1", SourceNodeID: reviewSourceID})
			if err != nil {
				return planning.Graph{}, err
			}
			reviewOracleID := promotedOracleID(sealed, composed)
			if acceptanceOracleID == "" || reviewOracleID == "" {
				return planning.Graph{}, errors.New("verification seal did not create both trusted oracles")
			}
			// Every active obligation must resolve exactly to one oracle created
			// by this seal, with matching input membership and verified-by edge.
			for _, obligation := range sealed.Obligations {
				if obligation.State != planning.ObligationActive {
					continue
				}
				if obligation.OracleProvenanceID != acceptanceOracleID && obligation.OracleProvenanceID != reviewOracleID {
					return planning.Graph{}, fmt.Errorf("verification seal leaves obligation %q outside trusted promotions", obligation.ID)
				}
				oracleIndex := slices.IndexFunc(sealed.Nodes, func(node planning.Node) bool { return node.ID == obligation.OracleProvenanceID })
				if oracleIndex < 0 || sealed.Nodes[oracleIndex].Kind != planning.NodeVerification ||
					sealed.Nodes[oracleIndex].Authority != planning.AuthorityCoordinator ||
					!slices.Contains(sealed.Nodes[oracleIndex].InputObligationIDs, obligation.ID) ||
					!slices.ContainsFunc(sealed.Edges, func(edge planning.Edge) bool {
						return edge.From == obligation.SourceNodeID && edge.To == obligation.OracleProvenanceID && edge.Kind == planning.EdgeVerifiedBy
					}) {
					return planning.Graph{}, fmt.Errorf("verification seal gives obligation %q invalid oracle lineage", obligation.ID)
				}
			}
			return sealed, nil
		})
}

func promotedOracleID(after, before planning.Graph) string {
	beforeIDs := map[string]bool{}
	for _, node := range before.Nodes {
		beforeIDs[node.ID] = true
	}
	for _, node := range after.Nodes {
		if !beforeIDs[node.ID] && node.Kind == planning.NodeVerification && node.Authority == planning.AuthorityCoordinator {
			return node.ID
		}
	}
	return ""
}

// ApplyPlanningRequirementScreenings loads immutable deterministic intake by
// key; callers cannot assert repository/coordinator evidence fields.
func (repositories *Repositories) ApplyPlanningRequirementScreenings(ctx context.Context, graphID string,
	expectedRevision, requirementRevision uint64) (planning.Graph, error) {
	return repositories.applyTrustedPlanningMutation(ctx, graphID, expectedRevision, false,
		func(transaction *Transaction, graph planning.Graph) (planning.Graph, error) {
			var analysisJSON, requirementBody string
			if err := transaction.sql.QueryRowContext(ctx,
				`SELECT requirement.analysis_json, message.body_redacted FROM task_requirement_revisions AS requirement
				 JOIN planning_graphs AS planning_graph ON planning_graph.task_id = requirement.task_id
				 JOIN messages AS message ON message.id = requirement.message_id
				 WHERE planning_graph.id = ? AND planning_graph.requirement_revision = ?
				   AND requirement.revision = planning_graph.requirement_revision`, graphID, requirementRevision).Scan(&analysisJSON, &requirementBody); err != nil {
				return planning.Graph{}, fmt.Errorf("load screening evidence: %w", ErrConflict)
			}
			var analysis RequirementAnalysis
			if err := json.Unmarshal([]byte(analysisJSON), &analysis); err != nil {
				return planning.Graph{}, err
			}
			var storedSHA string
			if err := transaction.sql.QueryRowContext(ctx,
				`SELECT content_sha256 FROM task_requirement_revisions AS requirement
				 JOIN planning_graphs AS planning_graph ON planning_graph.task_id = requirement.task_id
				 WHERE planning_graph.id = ? AND planning_graph.requirement_revision = ?
				   AND requirement.revision = planning_graph.requirement_revision`, graphID, requirementRevision).Scan(&storedSHA); err != nil ||
				analysis.Validate() != nil || hashJSON(analysisJSON) != storedSHA {
				return planning.Graph{}, errors.New("screening evidence is corrupt")
			}
			facts := deterministicRequirementRiskFacts(requirementBody, analysis)
			updates := make([]planning.FeatureEvidence, 0, len(graph.Profile.Screenings))
			for _, dimension := range graph.Profile.Screenings {
				present, known := facts[dimension]
				state := planning.EvidenceUnknown
				if known && present {
					state = planning.EvidencePresent
				}
				if known && !present {
					state = planning.EvidenceAbsent
				}
				evidence := fmt.Sprintf("durable requirement analysis %d screened %s; known=%t present=%t", requirementRevision, dimension, known, present)
				updates = append(updates, planning.FeatureEvidence{Dimension: dimension, State: state, Evidence: evidence,
					Origin: planning.AuthorityCoordinator, SourceRevision: fmt.Sprintf("requirement-%d", requirementRevision),
					RuleVersion: "requirement-screening-v2", ContentSHA256: planningBodySHA(evidence), Confidence: map[bool]uint8{true: 100, false: 0}[known], Screened: true})
			}
			return planning.ApplyTrustedScreenings(graph, updates)
		})
}

// ApplyPlanningFullCascadeAudit persists the explicit full-audit schedule
// without changing screened risk evidence.
func (repositories *Repositories) ApplyPlanningFullCascadeAudit(ctx context.Context, graphID string, expectedRevision uint64) (planning.Graph, error) {
	return repositories.applyTrustedPlanningMutation(ctx, graphID, expectedRevision, false,
		func(_ *Transaction, graph planning.Graph) (planning.Graph, error) {
			return planning.RequireFullCascadeAudit(graph)
		})
}

func deterministicRequirementRiskFacts(body string, analysis RequirementAnalysis) map[planning.RiskDimension]bool {
	lower := strings.ToLower(body)
	containsAny := func(values ...string) bool {
		return slices.ContainsFunc(values, func(value string) bool { return strings.Contains(lower, value) })
	}
	facts := map[planning.RiskDimension]bool{}
	for _, dimension := range []planning.RiskDimension{
		planning.RiskAmbiguity, planning.RiskBehaviors, planning.RiskBoundaries, planning.RiskState,
		planning.RiskPersistence, planning.RiskEffects, planning.RiskInteraction, planning.RiskSecurity,
		planning.RiskConcurrency, planning.RiskDependencies, planning.RiskMigration, planning.RiskPerformance,
		planning.RiskNovelAlgorithm, planning.RiskCrossPackage, planning.RiskBlastRadius, planning.RiskReuse,
		planning.RiskRequirementSize, planning.RiskAcceptance,
	} {
		facts[dimension] = false // presence in the map means deterministically examined
	}
	facts[planning.RiskAmbiguity] = len(analysis.Ambiguities) > 0
	facts[planning.RiskBehaviors] = len(analysis.AcceptanceCriteria) > 8
	facts[planning.RiskBoundaries] = containsAny("multiple interfaces", "multiple commands", "http route", "websocket", "grpc", "client and server")
	// Ephemeral algorithmic state is real state, but it is not persistence.
	// Keeping these dimensions separate prevents both under-routing an
	// automaton/stack task and over-routing a routine CLI as a database task.
	facts[planning.RiskState] = containsAny("operand stack", "with a stack", "automaton", "failure link", "priority queue", "heap", "state machine", "counter", "cache", "session", "stored state", "global state")
	facts[planning.RiskPersistence] = containsAny("database", "sqlite", "postgres", "mysql", "persist", "migration", "schema", "disk")
	facts[planning.RiskEffects] = containsAny("http server", "network", "write file", "writes a file", "database", "send email", "payment")
	facts[planning.RiskInteraction] = containsAny("http server", "websocket", "grpc", "multiple interfaces", "client and server", "then n ", "one per line", "sentinel", "delimiter", "ordered records")
	// A CLI's lexical "tokens" are not security credentials. Keep credential
	// token phrases explicit so parser requirements do not inflate risk depth.
	facts[planning.RiskSecurity] = containsAny("authentication", "authorization", "permission", "password", "secret", "access token", "api token", "bearer token", "credential token", "encrypt", "rbac")
	facts[planning.RiskConcurrency] = containsAny("concurrent", "parallel", "goroutine", "thread-safe", "race", "atomic")
	facts[planning.RiskDependencies] = containsAny("third-party", "external dependency", "new dependency", "library dependency")
	facts[planning.RiskMigration] = containsAny("migration", "backfill", "schema upgrade", "database schema")
	facts[planning.RiskPerformance] = containsAny("latency", "throughput", "performance", "benchmark", "memory limit", "requests per second", "scan the text once", "single pass", "linear time")
	facts[planning.RiskNovelAlgorithm] = containsAny("novel algorithm", "optimization problem", "shortest path", "dynamic programming", "cryptographic algorithm", "aho-corasick", "automaton", "failure links")
	facts[planning.RiskCrossPackage] = len(analysis.ExplicitFiles) > 2 || containsAny("multi-package", "across packages", "multiple packages")
	facts[planning.RiskBlastRadius] = len(analysis.ExplicitFiles) > 5 || containsAny("repository-wide", "all packages", "breaking change")
	facts[planning.RiskReuse] = containsAny("reusable component", "registry", "plugin", "shared library")
	facts[planning.RiskRequirementSize] = len(analysis.AcceptanceCriteria)+len(analysis.ExplicitFiles)+len(analysis.ExplicitSymbols) > 12
	facts[planning.RiskAcceptance] = len(analysis.AcceptanceCriteria) > 4
	return facts
}

func (repositories *Repositories) applyTrustedPlanningMutation(ctx context.Context, graphID string,
	expectedRevision uint64, requiresClearedReview bool,
	mutate func(*Transaction, planning.Graph) (planning.Graph, error)) (planning.Graph, error) {
	if repositories == nil || repositories.database == nil || cleanStorageID(graphID) == "" || expectedRevision == 0 {
		return planning.Graph{}, errors.New("trusted planning mutation: identity is invalid")
	}
	_, micros := repositories.timestamp()
	var resultGraph planning.Graph
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		var encodedPrevious string
		query := `SELECT frontier.graph_redacted_json FROM planning_graphs AS graph
		 JOIN planning_frontier_revisions AS frontier ON frontier.graph_id = graph.id AND frontier.revision = graph.current_revision
		 WHERE graph.id = ? AND graph.current_revision = ? AND graph.state = 'planning'`
		if requiresClearedReview {
			query += ` AND EXISTS (SELECT 1 FROM planning_phase_reviews AS review
			 WHERE review.graph_id = graph.id AND review.frontier_revision = graph.current_revision AND review.status = 'cleared')`
		}
		if err := transaction.sql.QueryRowContext(ctx, query, graphID, expectedRevision).Scan(&encodedPrevious); err != nil {
			return fmt.Errorf("load trusted planning frontier: %w", ErrConflict)
		}
		var previous planning.Graph
		if err := json.Unmarshal([]byte(encodedPrevious), &previous); err != nil {
			return err
		}
		// PIPE-148h. THE ROW AND ITS PAYLOAD HAVE TO AGREE ABOUT THE REVISION.
		//
		// The compare-and-swap above guards on graph.current_revision -- a
		// column. The successor below is computed as previous.Revision+1 --
		// a number embedded in graph_redacted_json. Nothing checked that the
		// two were the same, so a row whose payload had drifted would be
		// guarded on one revision and advanced from another, and the CAS would
		// report success for a write it did not actually serialise.
		//
		// THE TRACE, since the ticket asks whether drift is reachable: it is
		// not, through any current write path. The only writers of
		// graph_redacted_json are AcceptPlanningPhase and this function, and
		// both set the column and the payload from the same value in the same
		// statement, so they cannot diverge without a hand-edited database or a
		// future writer that sets them independently.
		//
		// It is checked anyway, because the cost is one comparison and the
		// failure mode is a silently mis-serialised planning frontier -- the
		// kind of corruption that surfaces as an unexplainable graph three
		// phases later. A guard that is only correct because of what today's
		// writers happen to do is one new writer away from being wrong.
		if previous.Revision != expectedRevision {
			return typedError(ErrConflict, "trusted planning mutation",
				fmt.Errorf(
					"frontier row is at revision %d but its stored graph claims %d; "+
						"the compare-and-swap and the successor would disagree",
					expectedRevision, previous.Revision))
		}
		proposed, err := mutate(transaction, previous)
		if err != nil {
			return err
		}
		if proposed.ID != previous.ID || proposed.Revision != previous.Revision+1 ||
			proposed.RepositoryRevision != previous.RepositoryRevision {
			return errors.New("trusted planning mutation changed identity")
		}
		encoded, digest, err := encodedPlanningGraph(proposed)
		if err != nil {
			return err
		}
		advance, err := transaction.sql.ExecContext(ctx,
			`UPDATE planning_graphs SET current_revision = ?, max_phase_nodes = ?, updated_at_unix_micros = ?
			 WHERE id = ? AND current_revision = ? AND state = 'planning'`,
			proposed.Revision, proposed.MaxPhaseNodes, micros, graphID, expectedRevision)
		if err != nil {
			return repositoryWriteError("advance trusted planning frontier", err)
		}
		if changed, _ := advance.RowsAffected(); changed != 1 {
			return fmt.Errorf("advance trusted planning frontier: %w", ErrConflict)
		}
		if _, err := transaction.sql.ExecContext(ctx,
			`INSERT INTO planning_frontier_revisions (graph_id, revision, predecessor_revision,
			 graph_sha256, graph_redacted_json, created_at_unix_micros) VALUES (?, ?, ?, ?, ?, ?)`,
			graphID, proposed.Revision, expectedRevision, digest, string(encoded), micros); err != nil {
			return repositoryWriteError("insert trusted planning frontier", err)
		}
		resultGraph = proposed
		return nil
	})
	return resultGraph, err
}

func encodedPlanningGraph(graph planning.Graph) ([]byte, string, error) {
	if err := graph.Validate(); err != nil {
		return nil, "", err
	}
	encoded, err := graph.CanonicalJSON()
	if err != nil {
		return nil, "", err
	}
	if len(encoded) > maximumPlanningSnapshotBytes {
		return nil, "", errors.New("planning graph exceeds snapshot bound")
	}
	sum := sha256.Sum256(encoded)
	return encoded, hex.EncodeToString(sum[:]), nil
}

func validatePlanningDispatch(input RecordPlanningPhaseDispatch) error {
	for _, value := range []string{input.ID, input.GraphID, input.Subject,
		input.DispatchKey, input.ModelIdentifier, input.ProducerProvider, input.ProducerLineage,
		input.ModelEffort, input.RouteBasisRedacted} {
		if cleanStorageID(value) == "" {
			return errors.New("record planning phase dispatch: identity is invalid")
		}
	}
	if input.PredecessorRevision == 0 || input.ProducerRank == 0 || len(input.Subject) > 1024 ||
		len(input.RouteBasisRedacted) > 4096 ||
		!validPlanningBody(input.ProviderPromptRedacted) ||
		!validPlanningBody(input.ReplayPromptRedacted) ||
		!json.Valid([]byte(input.SchemaRedactedJSON)) ||
		planningBodySHA(input.ProviderPromptRedacted) != input.ProviderPromptSHA256 ||
		planningBodySHA(input.ReplayPromptRedacted) != input.ReplayPromptSHA256 ||
		planningBodySHA(input.SchemaRedactedJSON) != input.SchemaSHA256 {
		return errors.New("record planning phase dispatch: evidence is invalid")
	}
	if input.RepairReviewID != "" && cleanStorageID(input.RepairReviewID) == "" {
		return errors.New("record planning phase dispatch: repair review is invalid")
	}
	canonicalRepairIDs := !input.RepairEpochID.IsZero() || !input.RepairGroupID.IsZero() || !input.RepairAttemptID.IsZero()
	if canonicalRepairIDs && (input.RepairReviewID == "" || input.RepairEpochID.IsZero() || input.RepairGroupID.IsZero() || input.RepairAttemptID.IsZero()) {
		return errors.New("record planning phase dispatch: canonical repair scope is incomplete")
	}
	if !oneOf(input.TurnSource, "provider", "coordinator-derivation") ||
		(input.TurnSource == "coordinator-derivation") != (cleanStorageID(input.DerivationRuleID) != "" && cleanStorageID(input.DerivationRuleVersion) != "") {
		return errors.New("record planning phase dispatch: source provenance is invalid")
	}
	if input.TurnSource == "provider" {
		if !slices.Contains(pipeline.KnownModels(), input.ModelIdentifier) ||
			!slices.Contains(pipeline.KnownEfforts(), input.ModelEffort) ||
			input.ProducerProvider == "unreported-provider" {
			return errors.New("record planning phase dispatch: provider model or effort provenance is invalid")
		}
	} else if input.ModelIdentifier != "codeflux-coordinator" ||
		input.ProducerProvider != "deterministic-local" || input.ModelEffort != "deterministic" {
		return errors.New("record planning phase dispatch: coordinator derivation provenance is invalid")
	}
	return nil
}

func validPlanningSHA(value string) bool {
	return len(value) == 64 && strings.Trim(value, "0123456789abcdef") == ""
}

func validPlanningBody(value string) bool {
	return value != "" && len(value) <= 256<<10
}

func planningBodySHA(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func cleanStorageID(value string) string {
	if strings.TrimSpace(value) != value || value == "" || len(value) > 255 {
		return ""
	}
	return value
}

func oneOf(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}

func nullablePlanningString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func nullableDomainString(value fmt.Stringer) any {
	if value.String() == "" {
		return nil
	}
	return value.String()
}

// ListBlockedPlanningReviewReports returns every blocked hostile-review
// report retained for a graph, oldest first, each clipped to a bounded
// projection size.
//
// PIPE-174n. A blocked finding whose repair already cleared is settled
// NEGATIVE knowledge, and phases that never see it can reintroduce exactly
// what the reviewer rejected: rung 6's execution phase reasserted the LF
// generalization review r7 had blocked at verification, and the final review
// blocked the sealed plan for the same defect (2026-08-27). Later phase
// dispatches project these rulings so a rejected claim costs a prompt line,
// not a second review-block-repair cycle.
func (repositories *Repositories) ListBlockedPlanningReviewReports(ctx context.Context, graphID string) ([]string, error) {
	rows, err := repositories.database.sql.QueryContext(ctx,
		`SELECT coalesce(report_redacted,'') FROM planning_phase_reviews
		 WHERE graph_id = ? AND status = 'blocked' ORDER BY created_at_unix_micros LIMIT 8`, graphID)
	if err != nil {
		return nil, classify("list blocked planning review reports", err)
	}
	defer rows.Close()
	reports := []string{}
	for rows.Next() {
		var report string
		if err := rows.Scan(&report); err != nil {
			return nil, classify("list blocked planning review reports", err)
		}
		report = strings.TrimSpace(report)
		if len(report) > 600 {
			report = report[:600]
		}
		if report != "" {
			reports = append(reports, report)
		}
	}
	return reports, rows.Err()
}
