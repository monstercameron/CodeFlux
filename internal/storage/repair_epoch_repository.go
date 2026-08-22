package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
)

// OpenRepairEpoch binds one repair transaction to the exact promoted planning frontier.
type OpenRepairEpoch struct {
	Epoch                   domain.RepairEpoch
	InitialStagedRevisionID domain.StagedRevisionID
	ProvenanceHash          domain.ContentHash
}

// OpenRepairEpoch atomically creates an epoch, its initial state-history row,
// and S0. A retry with the same graph/frontier boundary returns the existing
// epoch; a different identity or candidate is a conflict.
func (repositories *Repositories) OpenRepairEpoch(ctx context.Context, input OpenRepairEpoch) (domain.RepairEpoch, error) {
	epoch, err := domain.NewRepairEpoch(input.Epoch)
	if err != nil || input.InitialStagedRevisionID.IsZero() || input.ProvenanceHash.IsZero() || epoch.State != domain.RepairEpochStateOpen {
		return domain.RepairEpoch{}, fmt.Errorf("open repair epoch: %w", domain.ErrInvalidRepairRecord)
	}
	_, micros := repositories.timestamp()
	err = repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		var existingID, existingProject, existingTask, existingRun, existingExpected, existingCandidate, existingStaged, existingProvenance string
		scanErr := transaction.sql.QueryRowContext(ctx, `SELECT e.id,e.project_id,e.task_id,e.run_id,e.expected_frontier_sha256,e.initial_candidate_sha256,s.id,s.provenance_sha256
			FROM repair_epochs e JOIN repair_staged_revisions s ON s.epoch_id=e.id AND s.sequence=1
			WHERE e.graph_id=? AND e.frontier_revision=?`, epoch.GraphID, epoch.FrontierRevision).Scan(&existingID, &existingProject, &existingTask, &existingRun, &existingExpected, &existingCandidate, &existingStaged, &existingProvenance)
		if scanErr == nil {
			if existingID == epoch.ID.String() && existingProject == epoch.ProjectID.String() && existingTask == epoch.TaskID.String() && existingRun == epoch.RunID.String() && existingExpected == epoch.ExpectedFrontierHash.String() && existingCandidate == epoch.InitialCandidateHash.String() && existingStaged == input.InitialStagedRevisionID.String() && existingProvenance == input.ProvenanceHash.String() {
				return nil
			}
			return fmt.Errorf("open repair epoch: %w", ErrConflict)
		}
		if !errors.Is(scanErr, sql.ErrNoRows) {
			return classify("read repair epoch idempotency key", scanErr)
		}
		result, execErr := transaction.sql.ExecContext(ctx, `INSERT INTO repair_epochs
			(id,project_id,task_id,run_id,graph_id,frontier_revision,expected_frontier_sha256,initial_candidate_sha256,state,created_at_unix_micros,updated_at_unix_micros)
			SELECT ?,?,?,?,?,?,?,?,'epoch-open',?,?
			WHERE EXISTS (SELECT 1 FROM planning_graphs g JOIN planning_frontier_revisions f ON f.graph_id=g.id AND f.revision=g.current_revision
				JOIN tasks t ON t.id=g.task_id JOIN repositories r ON r.id=t.repository_id JOIN runs run ON run.id=? AND run.task_id=t.id
				WHERE g.id=? AND g.task_id=? AND r.project_id=? AND g.current_revision=? AND g.state='compiled' AND f.graph_sha256=?)`,
			epoch.ID, epoch.ProjectID, epoch.TaskID, epoch.RunID, epoch.GraphID, epoch.FrontierRevision,
			epoch.ExpectedFrontierHash, epoch.InitialCandidateHash, micros, micros,
			epoch.RunID, epoch.GraphID, epoch.TaskID, epoch.ProjectID, epoch.FrontierRevision, epoch.ExpectedFrontierHash)
		if execErr != nil {
			return repositoryWriteError("open repair epoch", execErr)
		}
		changed, _ := result.RowsAffected()
		if changed != 1 {
			return fmt.Errorf("open repair epoch: %w", ErrStaleRevision)
		}
		if _, execErr = transaction.sql.ExecContext(ctx, `INSERT INTO repair_epoch_state_history(epoch_id,sequence,from_state,to_state,reason_sha256,created_at_unix_micros) VALUES (?,1,NULL,'epoch-open',?,?)`, epoch.ID, input.ProvenanceHash, micros); execErr != nil {
			return repositoryWriteError("record repair epoch opening", execErr)
		}
		if _, execErr = transaction.sql.ExecContext(ctx, `INSERT INTO repair_staged_revisions(id,epoch_id,sequence,parent_sha256,content_sha256,patch_proposal_id,status,provenance_sha256,created_at_unix_micros) VALUES (?,?,1,?,?,NULL,'candidate',?,?)`, input.InitialStagedRevisionID, epoch.ID, epoch.ExpectedFrontierHash, epoch.InitialCandidateHash, input.ProvenanceHash, micros); execErr != nil {
			return repositoryWriteError("record initial staged revision", execErr)
		}
		if _, execErr = transaction.sql.ExecContext(ctx, `INSERT INTO repair_staged_revision_status_history(staged_revision_id,sequence,from_status,to_status,gate_result_id,evidence_sha256,created_at_unix_micros) VALUES(?,1,NULL,'candidate',NULL,?,?)`, input.InitialStagedRevisionID, input.ProvenanceHash, micros); execErr != nil {
			return repositoryWriteError("record initial staged status", execErr)
		}
		return nil
	})
	if err != nil {
		return domain.RepairEpoch{}, err
	}
	return repositories.GetRepairEpoch(ctx, epoch.ProjectID, epoch.ID)
}

func (repositories *Repositories) GetRepairEpoch(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID) (domain.RepairEpoch, error) {
	var value domain.RepairEpoch
	var state string
	err := repositories.database.sql.QueryRowContext(ctx, `SELECT id,project_id,task_id,run_id,graph_id,frontier_revision,expected_frontier_sha256,initial_candidate_sha256,state FROM repair_epochs WHERE id=? AND project_id=?`, epochID, projectID).Scan(&value.ID, &value.ProjectID, &value.TaskID, &value.RunID, &value.GraphID, &value.FrontierRevision, &value.ExpectedFrontierHash, &value.InitialCandidateHash, &state)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.RepairEpoch{}, fmt.Errorf("get repair epoch: %w", ErrNotFound)
	}
	if err != nil {
		return domain.RepairEpoch{}, classify("get repair epoch", err)
	}
	value.State, err = domain.ParseRepairEpochState(state)
	if err != nil {
		return domain.RepairEpoch{}, fmt.Errorf("get repair epoch: %w", ErrCorrupt)
	}
	return domain.NewRepairEpoch(value)
}

// TransitionRepairEpoch performs one host-owned compare-and-swap transition.
func (repositories *Repositories) TransitionRepairEpoch(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID, from, to domain.RepairEpochState, reason domain.ContentHash) (domain.RepairEpoch, error) {
	if projectID.IsZero() || epochID.IsZero() || reason.IsZero() {
		return domain.RepairEpoch{}, fmt.Errorf("transition repair epoch: %w", domain.ErrInvalidRepairRecord)
	}
	if err := domain.ValidateRepairEpochTransition(from, to); err != nil {
		return domain.RepairEpoch{}, err
	}
	_, micros := repositories.timestamp()
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		result, err := transaction.sql.ExecContext(ctx, `UPDATE repair_epochs SET state=?,updated_at_unix_micros=? WHERE id=? AND project_id=? AND state=?`, to, micros, epochID, projectID, from)
		if err != nil {
			return repositoryWriteError("transition repair epoch", err)
		}
		if changed, _ := result.RowsAffected(); changed != 1 {
			return fmt.Errorf("transition repair epoch: %w", ErrStaleRevision)
		}
		var sequence int
		if err := transaction.sql.QueryRowContext(ctx, `SELECT coalesce(max(sequence),0)+1 FROM repair_epoch_state_history WHERE epoch_id=?`, epochID).Scan(&sequence); err != nil {
			return classify("allocate repair epoch history", err)
		}
		_, err = transaction.sql.ExecContext(ctx, `INSERT INTO repair_epoch_state_history(epoch_id,sequence,from_state,to_state,reason_sha256,created_at_unix_micros) VALUES(?,?,?,?,?,?)`, epochID, sequence, from, to, reason, micros)
		return repositoryWriteError("record repair epoch transition", err)
	})
	if err != nil {
		return domain.RepairEpoch{}, err
	}
	return repositories.GetRepairEpoch(ctx, projectID, epochID)
}

// RecordRepairInvariant stores one immutable, content-addressed invariant.
func (repositories *Repositories) RecordRepairInvariant(ctx context.Context, input domain.Invariant) (domain.Invariant, error) {
	value, err := domain.NewInvariant(input)
	if err != nil {
		return domain.Invariant{}, err
	}
	_, micros := repositories.timestamp()
	_, err = repositories.database.sql.ExecContext(ctx, `INSERT INTO repair_invariants(id,project_id,statement_sha256,source_revision_sha256,provenance_sha256,created_at_unix_micros) VALUES(?,?,?,?,?,?)`, value.ID, value.ProjectID, value.StatementHash, value.SourceRevisionHash, value.ProvenanceHash, micros)
	if err != nil {
		return domain.Invariant{}, repositoryWriteError("record repair invariant", err)
	}
	return value, nil
}

// RecordAuthorityItem persists authority and its affected surfaces atomically.
func (repositories *Repositories) RecordAuthorityItem(ctx context.Context, input domain.AuthorityItem) (domain.AuthorityItem, error) {
	value, err := domain.NewAuthorityItem(input)
	if err != nil {
		return domain.AuthorityItem{}, err
	}
	_, micros := repositories.timestamp()
	err = repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		var oracle any
		if value.OracleHash != nil {
			oracle = value.OracleHash.String()
		}
		var invariant any
		if !value.InvariantID.IsZero() {
			invariant = value.InvariantID.String()
		}
		_, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_authority_items(id,project_id,invariant_id,kind,source,recorded_by,source_revision_sha256,oracle_sha256,authority_sha256,provenance_sha256,status,created_at_unix_micros,updated_at_unix_micros) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, value.ID, value.ProjectID, invariant, value.Kind, value.Source, value.RecordedBy, value.SourceRevisionHash, oracle, value.AuthorityHash, value.ProvenanceHash, value.Status, micros, micros)
		if err != nil {
			return repositoryWriteError("record authority item", err)
		}
		for ordinal, surface := range value.AffectedSurfaces {
			if _, err = tx.sql.ExecContext(ctx, `INSERT INTO repair_authority_surfaces(authority_item_id,ordinal,surface) VALUES(?,?,?)`, value.ID, ordinal, surface); err != nil {
				return repositoryWriteError("record authority surface", err)
			}
		}
		if _, err = tx.sql.ExecContext(ctx, `INSERT INTO repair_authority_status_history(authority_item_id,sequence,from_status,to_status,replacement_authority_item_id,evidence_sha256,created_at_unix_micros) VALUES(?,1,NULL,?,NULL,NULL,?)`, value.ID, value.Status, micros); err != nil {
			return repositoryWriteError("record authority status", err)
		}
		return nil
	})
	if err != nil {
		return domain.AuthorityItem{}, err
	}
	return value, nil
}

// ListAuthorityItems returns only authority belonging to one project.
func (repositories *Repositories) ListAuthorityItems(ctx context.Context, projectID domain.ProjectID, kind domain.AuthorityKind) ([]domain.AuthorityItem, error) {
	if projectID.IsZero() || !kind.IsValid() {
		return nil, fmt.Errorf("list authority items: %w", domain.ErrInvalidRepairRecord)
	}
	rows, err := repositories.database.sql.QueryContext(ctx, `SELECT id,invariant_id,source,recorded_by,source_revision_sha256,oracle_sha256,authority_sha256,provenance_sha256,status FROM repair_authority_items WHERE project_id=? AND kind=? ORDER BY created_at_unix_micros,id`, projectID, kind)
	if err != nil {
		return nil, classify("list authority items", err)
	}
	var result []domain.AuthorityItem
	for rows.Next() {
		var value domain.AuthorityItem
		var invariant, oracle sql.NullString
		var source, recorded, status string
		value.ProjectID = projectID
		value.Kind = kind
		if err := rows.Scan(&value.ID, &invariant, &source, &recorded, &value.SourceRevisionHash, &oracle, &value.AuthorityHash, &value.ProvenanceHash, &status); err != nil {
			return nil, classify("scan authority item", err)
		}
		if invariant.Valid {
			value.InvariantID, _ = domain.ParseInvariantID(invariant.String)
		}
		value.Source, _ = domain.ParseAuthoritySource(source)
		value.RecordedBy, _ = domain.ParseAuthoritySource(recorded)
		value.Status, _ = domain.ParseAuthorityStatus(status)
		if oracle.Valid {
			hash, _ := domain.ParseContentHash(oracle.String)
			value.OracleHash = &hash
		}
		result = append(result, value)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, classify("close authority items", err)
	}
	// PIPE-148g. ONE QUERY FOR EVERY SURFACE, NOT ONE PER ITEM.
	//
	// This used to call listAuthoritySurfaces inside the loop: an authority set
	// of 400 items issued 401 queries, against the AGENTS.md rule forbidding
	// unbounded database reads. The cost is not the row count -- it is that the
	// query count grows with the data, so a set that is merely large behaves
	// like a set that is pathological.
	//
	// The replacement reads every surface for the project and kind in one
	// statement and distributes them in memory. The join is on the same
	// predicate the item query already used, so the two cannot select different
	// items.
	surfaces, err := repositories.authoritySurfacesByItem(ctx, projectID, kind)
	if err != nil {
		return nil, err
	}
	for index := range result {
		result[index].AffectedSurfaces = surfaces[result[index].ID]
		valid, err := domain.NewAuthorityItem(result[index])
		if err != nil {
			return nil, fmt.Errorf("scan authority item: %w", ErrCorrupt)
		}
		result[index] = valid
	}
	return result, nil
}

// maximumAuthoritySurfaceRows bounds one set-valued surface read.
//
// A cap is required by the same rule the N+1 violated: a single query that
// returns without limit is unbounded too, it is just unbounded once instead of
// per row. The bound is high enough that no realistic authority set reaches it
// and low enough that a corrupted table cannot exhaust memory, and hitting it
// is an ERROR rather than a truncation -- a silently short surface list would
// make an authority item look narrower in scope than it is, which is the
// direction that admits a repair it should refuse.
const maximumAuthoritySurfaceRows = 100_000

// authoritySurfacesByItem reads every affected surface for one project and
// authority kind in a single query, grouped by item.
func (repositories *Repositories) authoritySurfacesByItem(
	ctx context.Context,
	projectID domain.ProjectID,
	kind domain.AuthorityKind,
) (map[domain.AuthorityItemID][]string, error) {
	rows, err := repositories.database.sql.QueryContext(ctx,
		`SELECT surface.authority_item_id, surface.surface
		   FROM repair_authority_surfaces AS surface
		   JOIN repair_authority_items AS item ON item.id = surface.authority_item_id
		  WHERE item.project_id = ? AND item.kind = ?
		  ORDER BY surface.authority_item_id, surface.ordinal
		  LIMIT ?`,
		projectID, kind, maximumAuthoritySurfaceRows+1)
	if err != nil {
		return nil, classify("list authority surfaces", err)
	}
	defer rows.Close()
	grouped := map[domain.AuthorityItemID][]string{}
	total := 0
	for rows.Next() {
		var rawID, surface string
		if err := rows.Scan(&rawID, &surface); err != nil {
			return nil, classify("scan authority surface", err)
		}
		total++
		if total > maximumAuthoritySurfaceRows {
			return nil, fmt.Errorf(
				"authority surfaces for this project exceed the %d-row read bound; "+
					"the set is larger than any realistic authority manifest and is "+
					"refused rather than truncated",
				maximumAuthoritySurfaceRows)
		}
		itemID, parseErr := domain.ParseAuthorityItemID(rawID)
		if parseErr != nil {
			return nil, fmt.Errorf("scan authority surface: %w", ErrCorrupt)
		}
		grouped[itemID] = append(grouped[itemID], surface)
	}
	return grouped, rows.Err()
}

type GoodLifecycleTransition struct {
	ProjectID       domain.ProjectID
	AuthorityItemID domain.AuthorityItemID
	From, To        domain.AuthorityStatus
	ReplacementID   *domain.AuthorityItemID
	EvidenceHash    *domain.ContentHash
}

// TransitionGood appends lifecycle evidence and changes only the current status.
func (repositories *Repositories) TransitionGood(ctx context.Context, input GoodLifecycleTransition) (domain.AuthorityItem, error) {
	if input.ProjectID.IsZero() || input.AuthorityItemID.IsZero() {
		return domain.AuthorityItem{}, fmt.Errorf("transition GOOD: %w", domain.ErrInvalidRepairRecord)
	}
	valid := input.From == domain.AuthorityStatusProvisional && input.To == domain.AuthorityStatusCommitted && input.ReplacementID == nil && input.EvidenceHash == nil || input.From == domain.AuthorityStatusCommitted && input.To == domain.AuthorityStatusSuperseded && input.ReplacementID != nil && !input.ReplacementID.IsZero() && input.EvidenceHash == nil || input.From == domain.AuthorityStatusCommitted && input.To == domain.AuthorityStatusInvalid && input.ReplacementID == nil && input.EvidenceHash != nil && !input.EvidenceHash.IsZero()
	if !valid {
		return domain.AuthorityItem{}, fmt.Errorf("transition GOOD: %w", domain.ErrInvalidTransition)
	}
	_, micros := repositories.timestamp()
	err := repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		if input.ReplacementID != nil {
			var count int
			if err := tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_authority_items WHERE id=? AND project_id=? AND kind='good' AND status='provisional'`, *input.ReplacementID, input.ProjectID).Scan(&count); err != nil || count != 1 {
				return fmt.Errorf("transition GOOD replacement: %w", ErrConflict)
			}
		}
		result, err := tx.sql.ExecContext(ctx, `UPDATE repair_authority_items SET status=?,updated_at_unix_micros=? WHERE id=? AND project_id=? AND kind='good' AND status=?`, input.To, micros, input.AuthorityItemID, input.ProjectID, input.From)
		if err != nil {
			return repositoryWriteError("transition GOOD", err)
		}
		if changed, _ := result.RowsAffected(); changed != 1 {
			return fmt.Errorf("transition GOOD: %w", ErrStaleRevision)
		}
		var sequence int
		if err := tx.sql.QueryRowContext(ctx, `SELECT coalesce(max(sequence),0)+1 FROM repair_authority_status_history WHERE authority_item_id=?`, input.AuthorityItemID).Scan(&sequence); err != nil {
			return classify("allocate GOOD history", err)
		}
		var replacement, evidence any
		if input.ReplacementID != nil {
			replacement = input.ReplacementID.String()
		}
		if input.EvidenceHash != nil {
			evidence = input.EvidenceHash.String()
		}
		_, err = tx.sql.ExecContext(ctx, `INSERT INTO repair_authority_status_history(authority_item_id,sequence,from_status,to_status,replacement_authority_item_id,evidence_sha256,created_at_unix_micros) VALUES(?,?,?,?,?,?,?)`, input.AuthorityItemID, sequence, input.From, input.To, replacement, evidence, micros)
		return repositoryWriteError("record GOOD history", err)
	})
	if err != nil {
		return domain.AuthorityItem{}, err
	}
	items, err := repositories.ListAuthorityItems(ctx, input.ProjectID, domain.AuthorityKindGood)
	if err != nil {
		return domain.AuthorityItem{}, err
	}
	for _, item := range items {
		if item.ID == input.AuthorityItemID {
			return item, nil
		}
	}
	return domain.AuthorityItem{}, fmt.Errorf("transition GOOD: %w", ErrNotFound)
}

type GoodLifecycleEvent struct {
	Sequence      uint64
	From          *domain.AuthorityStatus
	To            domain.AuthorityStatus
	ReplacementID *domain.AuthorityItemID
	EvidenceHash  *domain.ContentHash
}

func (repositories *Repositories) ListGoodLifecycle(ctx context.Context, projectID domain.ProjectID, id domain.AuthorityItemID) ([]GoodLifecycleEvent, error) {
	rows, err := repositories.database.sql.QueryContext(ctx, `SELECT h.sequence,h.from_status,h.to_status,h.replacement_authority_item_id,h.evidence_sha256 FROM repair_authority_status_history h JOIN repair_authority_items a ON a.id=h.authority_item_id WHERE h.authority_item_id=? AND a.project_id=? ORDER BY h.sequence`, id, projectID)
	if err != nil {
		return nil, classify("list GOOD history", err)
	}
	defer rows.Close()
	var result []GoodLifecycleEvent
	for rows.Next() {
		var event GoodLifecycleEvent
		var from, replacement, evidence sql.NullString
		var to string
		if err := rows.Scan(&event.Sequence, &from, &to, &replacement, &evidence); err != nil {
			return nil, err
		}
		parsed, _ := domain.ParseAuthorityStatus(to)
		event.To = parsed
		if from.Valid {
			value, _ := domain.ParseAuthorityStatus(from.String)
			event.From = &value
		}
		if replacement.Valid {
			value, _ := domain.ParseAuthorityItemID(replacement.String)
			event.ReplacementID = &value
		}
		if evidence.Valid {
			value, _ := domain.ParseContentHash(evidence.String)
			event.EvidenceHash = &value
		}
		result = append(result, event)
	}
	return result, rows.Err()
}

// FindingDependency is one immutable ordering or coupling edge.
type FindingDependency struct {
	PredecessorID domain.FindingID
	SuccessorID   domain.FindingID
	Strength      domain.DependencyStrength
	EvidenceHash  domain.ContentHash
}

// RecordRepairFindings normalizes one reviewer response as a single commit.
// A recurrence always receives a fresh ID and may name only a closed finding.
func (repositories *Repositories) RecordRepairFindings(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID, findings []domain.Finding, dependencies []FindingDependency) error {
	if projectID.IsZero() || epochID.IsZero() || len(findings) == 0 || len(findings) > 128 {
		return fmt.Errorf("record repair findings: %w", domain.ErrInvalidRepairRecord)
	}
	canonical := make(map[domain.FindingID]domain.Finding, len(findings))
	for _, raw := range findings {
		value, err := domain.NewFinding(raw)
		if err != nil || value.EpochID != epochID || value.Disposition == domain.FindingDispositionResolved || value.Disposition == domain.FindingDispositionStagedClosed || value.Disposition == domain.FindingDispositionCommittedClosed {
			return fmt.Errorf("record repair findings: %w", domain.ErrInvalidRepairRecord)
		}
		if _, duplicate := canonical[value.ID]; duplicate {
			return fmt.Errorf("record repair findings: %w", ErrConflict)
		}
		canonical[value.ID] = value
	}
	for _, edge := range dependencies {
		if edge.PredecessorID.IsZero() || edge.SuccessorID.IsZero() || edge.PredecessorID == edge.SuccessorID || !edge.Strength.IsValid() || edge.EvidenceHash.IsZero() {
			return fmt.Errorf("record repair findings: %w", domain.ErrInvalidRepairRecord)
		}
		if _, exists := canonical[edge.SuccessorID]; !exists {
			return fmt.Errorf("record repair findings: dependency successor is outside response: %w", domain.ErrInvalidRepairRecord)
		}
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		var epochCount int
		if err := tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_epochs WHERE id=? AND project_id=? AND state IN ('epoch-open','reviewing')`, epochID, projectID).Scan(&epochCount); err != nil || epochCount != 1 {
			return fmt.Errorf("record repair findings epoch: %w", ErrConflict)
		}
		existingCount := 0
		for id := range canonical {
			var count int
			if err := tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_findings WHERE id=?`, id).Scan(&count); err != nil {
				return classify("check repair finding replay", err)
			}
			existingCount += count
		}
		if existingCount > 0 {
			if existingCount != len(canonical) {
				return fmt.Errorf("record repair findings partial replay: %w", ErrConflict)
			}
			matches, err := repairFindingReplayMatches(ctx, tx, canonical, dependencies)
			if err != nil {
				return err
			}
			if !matches {
				return fmt.Errorf("record repair findings changed replay: %w", ErrConflict)
			}
			return nil
		}
		for _, value := range canonical {
			var invariantCount int
			if err := tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_invariants WHERE id=? AND project_id=?`, value.InvariantID, projectID).Scan(&invariantCount); err != nil || invariantCount != 1 {
				return fmt.Errorf("record repair finding invariant: %w", ErrConflict)
			}
			if value.RecurrenceOf != nil {
				var closedCount int
				if err := tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_findings f JOIN repair_epochs e ON e.id=f.epoch_id WHERE f.id=? AND e.project_id=? AND (SELECT d.to_disposition FROM repair_finding_dispositions d WHERE d.finding_id=f.id ORDER BY d.sequence DESC LIMIT 1)<>'open'`, *value.RecurrenceOf, projectID).Scan(&closedCount); err != nil || closedCount != 1 {
					return fmt.Errorf("record repair finding recurrence: %w", ErrConflict)
				}
			}
			if value.DuplicateOf != nil {
				var duplicateCount int
				if err := tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_findings f JOIN repair_epochs e ON e.id=f.epoch_id WHERE f.id=? AND e.project_id=?`, *value.DuplicateOf, projectID).Scan(&duplicateCount); err != nil || duplicateCount != 1 {
					return fmt.Errorf("record repair finding duplicate: %w", ErrConflict)
				}
			}
			var reproducer, recurrence, duplicate any
			if value.ReproducerHash != nil {
				reproducer = value.ReproducerHash.String()
			}
			if value.RecurrenceOf != nil {
				recurrence = value.RecurrenceOf.String()
			}
			if value.DuplicateOf != nil {
				duplicate = value.DuplicateOf.String()
			}
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_findings(id,epoch_id,invariant_id,observed_sha256,expected_sha256,counterexample_sha256,reproducer_sha256,regression_oracle_sha256,provenance_sha256,recurrence_of_id,duplicate_of_id,confidence_millionths,disposition,created_at_unix_micros) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, value.ID, epochID, value.InvariantID, value.ObservedHash, value.ExpectedHash, value.CounterexampleHash, reproducer, value.RegressionOracleHash, value.ProvenanceHash, recurrence, duplicate, value.ConfidenceMillionths, value.Disposition, micros); err != nil {
				return repositoryWriteError("record repair finding", err)
			}
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_finding_dispositions(finding_id,sequence,from_disposition,to_disposition,patch_proposal_id,gate_result_id,evidence_sha256,created_at_unix_micros) VALUES(?,1,NULL,?,NULL,NULL,?,?)`, value.ID, value.Disposition, value.ProvenanceHash, micros); err != nil {
				return repositoryWriteError("record initial finding disposition", err)
			}
			for _, authorityID := range value.AuthorityIDs {
				result, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_finding_authority(finding_id,authority_item_id) SELECT ?,id FROM repair_authority_items WHERE id=? AND project_id=?`, value.ID, authorityID, projectID)
				if err != nil {
					return repositoryWriteError("record repair finding authority", err)
				}
				if changed, _ := result.RowsAffected(); changed != 1 {
					return fmt.Errorf("record repair finding authority: %w", ErrConflict)
				}
			}
			for ordinal, surface := range value.AffectedSurfaces {
				if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_finding_surfaces(finding_id,ordinal,surface) VALUES(?,?,?)`, value.ID, ordinal, surface); err != nil {
					return repositoryWriteError("record repair finding surface", err)
				}
			}
		}
		for _, edge := range dependencies {
			var predecessorCount int
			if _, local := canonical[edge.PredecessorID]; local {
				predecessorCount = 1
			} else if err := tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_findings f JOIN repair_epochs e ON e.id=f.epoch_id WHERE f.id=? AND e.project_id=?`, edge.PredecessorID, projectID).Scan(&predecessorCount); err != nil {
				return classify("load repair dependency predecessor", err)
			}
			if predecessorCount != 1 {
				return fmt.Errorf("record repair finding dependency: %w", ErrConflict)
			}
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_finding_dependencies(predecessor_finding_id,successor_finding_id,strength,evidence_sha256,created_at_unix_micros) VALUES(?,?,?,?,?)`, edge.PredecessorID, edge.SuccessorID, edge.Strength, edge.EvidenceHash, micros); err != nil {
				return repositoryWriteError("record repair finding dependency", err)
			}
		}
		return nil
	})
}

func repairFindingReplayMatches(ctx context.Context, tx *Transaction, findings map[domain.FindingID]domain.Finding, dependencies []FindingDependency) (bool, error) {
	for _, want := range findings {
		var epoch, invariant, observed, expected, counterexample, regression, provenance, disposition string
		var reproducer, recurrence, duplicate sql.NullString
		var confidence uint32
		if err := tx.sql.QueryRowContext(ctx, `SELECT epoch_id,invariant_id,observed_sha256,expected_sha256,counterexample_sha256,reproducer_sha256,regression_oracle_sha256,provenance_sha256,recurrence_of_id,duplicate_of_id,confidence_millionths,disposition FROM repair_findings WHERE id=?`, want.ID).Scan(&epoch, &invariant, &observed, &expected, &counterexample, &reproducer, &regression, &provenance, &recurrence, &duplicate, &confidence, &disposition); err != nil {
			return false, classify("read repair finding replay", err)
		}
		optionalHash := func(value *domain.ContentHash) string {
			if value == nil {
				return ""
			}
			return value.String()
		}
		optionalID := func(value *domain.FindingID) string {
			if value == nil {
				return ""
			}
			return value.String()
		}
		if epoch != want.EpochID.String() || invariant != want.InvariantID.String() || observed != want.ObservedHash.String() || expected != want.ExpectedHash.String() || counterexample != want.CounterexampleHash.String() || reproducer.String != optionalHash(want.ReproducerHash) || regression != want.RegressionOracleHash.String() || provenance != want.ProvenanceHash.String() || recurrence.String != optionalID(want.RecurrenceOf) || duplicate.String != optionalID(want.DuplicateOf) || confidence != want.ConfidenceMillionths || disposition != string(want.Disposition) {
			return false, nil
		}
		rows, err := tx.sql.QueryContext(ctx, `SELECT surface FROM repair_finding_surfaces WHERE finding_id=? ORDER BY ordinal`, want.ID)
		if err != nil {
			return false, err
		}
		var surfaces []string
		for rows.Next() {
			var value string
			if err := rows.Scan(&value); err != nil {
				rows.Close()
				return false, err
			}
			surfaces = append(surfaces, value)
		}
		rows.Close()
		if len(surfaces) != len(want.AffectedSurfaces) {
			return false, nil
		}
		for index := range surfaces {
			if surfaces[index] != want.AffectedSurfaces[index] {
				return false, nil
			}
		}
		rows, err = tx.sql.QueryContext(ctx, `SELECT authority_item_id FROM repair_finding_authority WHERE finding_id=? ORDER BY authority_item_id`, want.ID)
		if err != nil {
			return false, err
		}
		actual := map[string]bool{}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return false, err
			}
			actual[id] = true
		}
		rows.Close()
		if len(actual) != len(want.AuthorityIDs) {
			return false, nil
		}
		for _, id := range want.AuthorityIDs {
			if !actual[id.String()] {
				return false, nil
			}
		}
	}
	expectedEdges := map[string]FindingDependency{}
	for _, edge := range dependencies {
		expectedEdges[edge.PredecessorID.String()+"\x00"+edge.SuccessorID.String()] = edge
	}
	actualEdges := map[string]FindingDependency{}
	for successor := range findings {
		rows, err := tx.sql.QueryContext(ctx, `SELECT predecessor_finding_id,strength,evidence_sha256 FROM repair_finding_dependencies WHERE successor_finding_id=?`, successor)
		if err != nil {
			return false, err
		}
		for rows.Next() {
			var predecessor, strength, evidence string
			if err := rows.Scan(&predecessor, &strength, &evidence); err != nil {
				rows.Close()
				return false, err
			}
			pid, _ := domain.ParseFindingID(predecessor)
			parsedStrength, _ := domain.ParseDependencyStrength(strength)
			hash, _ := domain.ParseContentHash(evidence)
			actualEdges[predecessor+"\x00"+successor.String()] = FindingDependency{PredecessorID: pid, SuccessorID: successor, Strength: parsedStrength, EvidenceHash: hash}
		}
		rows.Close()
	}
	if len(actualEdges) != len(expectedEdges) {
		return false, nil
	}
	for key, want := range expectedEdges {
		got, ok := actualEdges[key]
		if !ok || got != want {
			return false, nil
		}
	}
	return true, nil
}

// RecordPatchProposal persists one immutable delta and its exact finding set.
func (repositories *Repositories) RecordPatchProposal(ctx context.Context, projectID domain.ProjectID, input domain.PatchProposal) error {
	value, err := domain.NewPatchProposal(input)
	if err != nil || projectID.IsZero() {
		return fmt.Errorf("record patch proposal: %w", domain.ErrInvalidRepairRecord)
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		result, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_patch_proposals(id,epoch_id,base_sha256,predicted_reads_sha256,predicted_writes_sha256,patch_sha256,tests_sha256,assumptions_sha256,provenance_sha256,outcome,created_at_unix_micros) SELECT ?,?,?,?,?,?,?,?,?,?,? WHERE EXISTS(SELECT 1 FROM repair_epochs WHERE id=? AND project_id=? AND state='patching')`, value.ID, value.EpochID, value.BaseHash, value.PredictedReadHash, value.PredictedWriteHash, value.PatchHash, value.TestsHash, value.AssumptionsHash, value.ProvenanceHash, value.Outcome, micros, value.EpochID, projectID)
		if err != nil {
			return repositoryWriteError("record patch proposal", err)
		}
		if changed, _ := result.RowsAffected(); changed != 1 {
			return fmt.Errorf("record patch proposal: %w", ErrConflict)
		}
		for _, findingID := range value.FindingIDs {
			result, err = tx.sql.ExecContext(ctx, `INSERT INTO repair_patch_findings(patch_proposal_id,finding_id) SELECT ?,f.id FROM repair_findings f WHERE f.id=? AND f.epoch_id=?`, value.ID, findingID, value.EpochID)
			if err != nil {
				return repositoryWriteError("record patch finding", err)
			}
			if changed, _ := result.RowsAffected(); changed != 1 {
				return fmt.Errorf("record patch finding: %w", ErrConflict)
			}
		}
		return nil
	})
}

// RecordStagedRevision appends one content-addressed internal revision. The
// parent must be the exact latest staged hash and sequence allocation is CAS-like.
func (repositories *Repositories) RecordStagedRevision(ctx context.Context, projectID domain.ProjectID, input domain.StagedRevision) error {
	value, err := domain.NewStagedRevision(input)
	if err != nil || projectID.IsZero() || value.Status != domain.StagedRevisionStatusCandidate {
		return fmt.Errorf("record staged revision: %w", domain.ErrInvalidRepairRecord)
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		var latestSequence uint64
		var latestHash domain.ContentHash
		if err := tx.sql.QueryRowContext(ctx, `SELECT s.sequence,s.content_sha256 FROM repair_staged_revisions s JOIN repair_epochs e ON e.id=s.epoch_id WHERE s.epoch_id=? AND e.project_id=? ORDER BY s.sequence DESC LIMIT 1`, value.EpochID, projectID).Scan(&latestSequence, &latestHash); err != nil {
			return fmt.Errorf("record staged revision parent: %w", ErrConflict)
		}
		if value.Sequence != latestSequence+1 || value.ParentHash != latestHash {
			return fmt.Errorf("record staged revision parent: %w", ErrStaleRevision)
		}
		var patch any
		if value.PatchProposalID != nil {
			var count int
			if err := tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_patch_proposals WHERE id=? AND epoch_id=? AND outcome='applied'`, *value.PatchProposalID, value.EpochID).Scan(&count); err != nil || count != 1 {
				return fmt.Errorf("record staged revision patch: %w", ErrConflict)
			}
			patch = value.PatchProposalID.String()
		}
		if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_staged_revisions(id,epoch_id,sequence,parent_sha256,content_sha256,patch_proposal_id,status,provenance_sha256,created_at_unix_micros) VALUES(?,?,?,?,?,?,?,?,?)`, value.ID, value.EpochID, value.Sequence, value.ParentHash, value.ContentHash, patch, value.Status, value.ProvenanceHash, micros); err != nil {
			return repositoryWriteError("record staged revision", err)
		}
		_, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_staged_revision_status_history(staged_revision_id,sequence,from_status,to_status,gate_result_id,evidence_sha256,created_at_unix_micros) VALUES(?,1,NULL,'candidate',NULL,?,?)`, value.ID, value.ProvenanceHash, micros)
		return repositoryWriteError("record staged revision status", err)
	})
}

type FindingResolution struct {
	FindingID       domain.FindingID
	To              domain.FindingDisposition
	PatchProposalID domain.PatchProposalID
	GateResultID    string
	EvidenceHash    domain.ContentHash
}

// ResolveRepairFindings closes open identities through append-only patch and
// passing-gate evidence. The finding row itself never changes.
func (repositories *Repositories) ResolveRepairFindings(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID, resolutions []FindingResolution) error {
	if projectID.IsZero() || epochID.IsZero() || len(resolutions) == 0 {
		return fmt.Errorf("resolve repair findings: %w", domain.ErrInvalidRepairRecord)
	}
	seen := map[domain.FindingID]bool{}
	for _, value := range resolutions {
		if value.FindingID.IsZero() || value.To == domain.FindingDispositionOpen || !value.To.IsValid() || value.PatchProposalID.IsZero() || strings.TrimSpace(value.GateResultID) == "" || value.EvidenceHash.IsZero() || seen[value.FindingID] {
			return fmt.Errorf("resolve repair findings: %w", domain.ErrInvalidRepairRecord)
		}
		seen[value.FindingID] = true
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		for _, value := range resolutions {
			var latest string
			var sequence int
			if err := tx.sql.QueryRowContext(ctx, `SELECT d.to_disposition,d.sequence FROM repair_finding_dispositions d JOIN repair_findings f ON f.id=d.finding_id JOIN repair_epochs e ON e.id=f.epoch_id WHERE d.finding_id=? AND f.epoch_id=? AND e.project_id=? ORDER BY d.sequence DESC LIMIT 1`, value.FindingID, epochID, projectID).Scan(&latest, &sequence); err != nil || latest != string(domain.FindingDispositionOpen) {
				return fmt.Errorf("resolve repair finding state: %w", ErrStaleRevision)
			}
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_finding_dispositions(finding_id,sequence,from_disposition,to_disposition,patch_proposal_id,gate_result_id,evidence_sha256,created_at_unix_micros) VALUES(?,?,'open',?,?,?,?,?)`, value.FindingID, sequence+1, value.To, value.PatchProposalID, value.GateResultID, value.EvidenceHash, micros); err != nil {
				return repositoryWriteError("resolve repair finding", err)
			}
		}
		return nil
	})
}

type StagedRevisionTransition struct {
	ProjectID        domain.ProjectID
	EpochID          domain.RepairEpochID
	StagedRevisionID domain.StagedRevisionID
	From, To         domain.StagedRevisionStatus
	GateResultID     string
	EvidenceHash     domain.ContentHash
}

// TransitionStagedRevision advances effective staged state by CAS while
// retaining the immutable staged identity and every earlier status.
func (repositories *Repositories) TransitionStagedRevision(ctx context.Context, input StagedRevisionTransition) error {
	legal := input.From == domain.StagedRevisionStatusCandidate && (input.To == domain.StagedRevisionStatusIntegrated || input.To == domain.StagedRevisionStatusRejected) || input.From == domain.StagedRevisionStatusIntegrated && (input.To == domain.StagedRevisionStatusCleared || input.To == domain.StagedRevisionStatusRejected)
	if input.ProjectID.IsZero() || input.EpochID.IsZero() || input.StagedRevisionID.IsZero() || !legal || input.EvidenceHash.IsZero() || ((input.To == domain.StagedRevisionStatusIntegrated || input.To == domain.StagedRevisionStatusCleared) && strings.TrimSpace(input.GateResultID) == "") {
		return fmt.Errorf("transition staged revision: %w", domain.ErrInvalidTransition)
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		var latest string
		var sequence int
		if err := tx.sql.QueryRowContext(ctx, `SELECT h.to_status,h.sequence FROM repair_staged_revision_status_history h JOIN repair_staged_revisions s ON s.id=h.staged_revision_id JOIN repair_epochs e ON e.id=s.epoch_id WHERE h.staged_revision_id=? AND s.epoch_id=? AND e.project_id=? ORDER BY h.sequence DESC LIMIT 1`, input.StagedRevisionID, input.EpochID, input.ProjectID).Scan(&latest, &sequence); err != nil || latest != string(input.From) {
			return fmt.Errorf("transition staged revision: %w", ErrStaleRevision)
		}
		var gate any
		if input.GateResultID != "" {
			gate = input.GateResultID
		}
		_, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_staged_revision_status_history(staged_revision_id,sequence,from_status,to_status,gate_result_id,evidence_sha256,created_at_unix_micros) VALUES(?,?,?,?,?,?,?)`, input.StagedRevisionID, sequence+1, input.From, input.To, gate, input.EvidenceHash, micros)
		return repositoryWriteError("transition staged revision", err)
	})
}

type RepairEpochReview struct {
	ID                                                          string
	ProjectID                                                   domain.ProjectID
	EpochID                                                     domain.RepairEpochID
	CandidateHash, ResponseHash, DimensionsHash, ProvenanceHash domain.ContentHash
	Cleared                                                     bool
}

// RecordRepairEpochReview seals one immutable, candidate-bound review.
func (repositories *Repositories) RecordRepairEpochReview(ctx context.Context, input RepairEpochReview) error {
	if strings.TrimSpace(input.ID) == "" || input.ProjectID.IsZero() || input.EpochID.IsZero() || input.CandidateHash.IsZero() || input.ResponseHash.IsZero() || input.DimensionsHash.IsZero() || input.ProvenanceHash.IsZero() {
		return fmt.Errorf("record repair epoch review: %w", domain.ErrInvalidRepairRecord)
	}
	status := "blocked"
	if input.Cleared {
		status = "cleared"
	}
	_, micros := repositories.timestamp()
	result, err := repositories.database.sql.ExecContext(ctx, `INSERT INTO repair_epoch_reviews(id,epoch_id,candidate_sha256,response_sha256,dimensions_sha256,status,sealed,provenance_sha256,created_at_unix_micros) SELECT ?,?,?,?,?,?,1,?,? WHERE EXISTS(SELECT 1 FROM repair_epochs WHERE id=? AND project_id=? AND state='reviewing')`, input.ID, input.EpochID, input.CandidateHash, input.ResponseHash, input.DimensionsHash, status, input.ProvenanceHash, micros, input.EpochID, input.ProjectID)
	if err != nil {
		return repositoryWriteError("record repair epoch review", err)
	}
	if changed, _ := result.RowsAffected(); changed != 1 {
		return fmt.Errorf("record repair epoch review: %w", ErrConflict)
	}
	return nil
}

type RepairGateResult struct {
	ID                      string
	ProjectID               domain.ProjectID
	EpochID                 domain.RepairEpochID
	CandidateHash           domain.ContentHash
	Level                   uint8
	GateKeyHash, ResultHash domain.ContentHash
	Passed                  bool
	ReviewID                string
}

func (repositories *Repositories) RecordRepairGateResult(ctx context.Context, input RepairGateResult) error {
	if strings.TrimSpace(input.ID) == "" || input.ProjectID.IsZero() || input.EpochID.IsZero() || input.Level > 9 || input.CandidateHash.IsZero() || input.GateKeyHash.IsZero() || input.ResultHash.IsZero() || (input.Level == 9) != (strings.TrimSpace(input.ReviewID) != "") {
		return fmt.Errorf("record repair gate result: %w", domain.ErrInvalidRepairRecord)
	}
	_, micros := repositories.timestamp()
	var review any
	if input.ReviewID != "" {
		review = input.ReviewID
	}
	result, err := repositories.database.sql.ExecContext(ctx, `INSERT INTO repair_gate_results(id,epoch_id,candidate_sha256,gate_level,gate_key_sha256,result_sha256,passed,review_id,created_at_unix_micros) SELECT ?,?,?,?,?,?,?,?,? WHERE EXISTS(SELECT 1 FROM repair_epochs WHERE id=? AND project_id=?)`, input.ID, input.EpochID, input.CandidateHash, input.Level, input.GateKeyHash, input.ResultHash, input.Passed, review, micros, input.EpochID, input.ProjectID)
	if err != nil {
		return repositoryWriteError("record repair gate result", err)
	}
	if changed, _ := result.RowsAffected(); changed != 1 {
		return fmt.Errorf("record repair gate result: %w", ErrConflict)
	}
	return nil
}

type PromoteRepairEpoch struct {
	ProjectID                  domain.ProjectID
	Promotion                  domain.Promotion
	CandidateGraphRedactedJSON string
}

// PromoteRepairEpoch performs the sole frontier CAS. It requires a promotable
// epoch, no open findings, a cleared staged candidate, passing levels 7-9, and
// a level-9 result whose hash is the exact cleared-review hash.
func (repositories *Repositories) PromoteRepairEpoch(ctx context.Context, input PromoteRepairEpoch) error {
	value, err := domain.NewPromotion(input.Promotion)
	if err != nil || input.ProjectID.IsZero() || value.Status != domain.PromotionStatusPromoted || strings.TrimSpace(input.CandidateGraphRedactedJSON) == "" || planningBodySHA(input.CandidateGraphRedactedJSON) != value.CandidateHash.String() {
		return fmt.Errorf("promote repair epoch: %w", domain.ErrInvalidRepairRecord)
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		var graphID string
		var revision uint64
		var expected, initial domain.ContentHash
		var state string
		if err := tx.sql.QueryRowContext(ctx, `SELECT graph_id,frontier_revision,expected_frontier_sha256,initial_candidate_sha256,state FROM repair_epochs WHERE id=? AND project_id=?`, value.EpochID, input.ProjectID).Scan(&graphID, &revision, &expected, &initial, &state); err != nil {
			return fmt.Errorf("promote repair epoch: %w", ErrConflict)
		}
		if state != string(domain.RepairEpochStatePromotable) || expected != value.ExpectedFrontierHash {
			return fmt.Errorf("promote repair epoch state: %w", ErrConflict)
		}
		var unmet int
		if err := tx.sql.QueryRowContext(ctx, `SELECT
			(SELECT count(*) FROM repair_findings f WHERE f.epoch_id=? AND (SELECT d.to_disposition FROM repair_finding_dispositions d WHERE d.finding_id=f.id ORDER BY d.sequence DESC LIMIT 1)='open') +
			(CASE WHEN EXISTS(SELECT 1 FROM repair_staged_revisions s WHERE s.epoch_id=? AND s.content_sha256=? AND (SELECT h.to_status FROM repair_staged_revision_status_history h WHERE h.staged_revision_id=s.id ORDER BY h.sequence DESC LIMIT 1)='cleared') THEN 0 ELSE 1 END) +
			(SELECT count(*) FROM (SELECT 7 AS level UNION ALL SELECT 8 UNION ALL SELECT 9) required WHERE NOT EXISTS(SELECT 1 FROM repair_gate_results g WHERE g.epoch_id=? AND g.candidate_sha256=? AND g.gate_level=required.level AND g.passed=1)) +
			(CASE WHEN EXISTS(SELECT 1 FROM repair_gate_results g JOIN repair_epoch_reviews r ON r.id=g.review_id WHERE g.epoch_id=? AND g.candidate_sha256=? AND g.gate_level=9 AND g.passed=1 AND g.result_sha256=? AND r.epoch_id=g.epoch_id AND r.candidate_sha256=g.candidate_sha256 AND r.response_sha256=g.result_sha256 AND r.status='cleared' AND r.sealed=1) THEN 0 ELSE 1 END)`, value.EpochID, value.EpochID, value.CandidateHash, value.EpochID, value.CandidateHash, value.EpochID, value.CandidateHash, value.ClearedReviewHash).Scan(&unmet); err != nil {
			return classify("check repair promotion barriers", err)
		}
		if unmet != 0 {
			return fmt.Errorf("promote repair epoch barriers: %w", ErrConflict)
		}
		result, err := tx.sql.ExecContext(ctx, `UPDATE planning_graphs SET current_revision=current_revision+1,updated_at_unix_micros=? WHERE id=? AND current_revision=? AND state='compiled' AND EXISTS(SELECT 1 FROM planning_frontier_revisions WHERE graph_id=? AND revision=? AND graph_sha256=?)`, micros, graphID, revision, graphID, revision, value.ExpectedFrontierHash)
		if err != nil {
			return repositoryWriteError("promote repair frontier", err)
		}
		if changed, _ := result.RowsAffected(); changed != 1 {
			return fmt.Errorf("promote repair frontier: %w", ErrStaleRevision)
		}
		if _, err = tx.sql.ExecContext(ctx, `INSERT INTO planning_frontier_revisions(graph_id,revision,predecessor_revision,graph_sha256,graph_redacted_json,created_at_unix_micros) VALUES(?,?,?,?,?,?)`, graphID, revision+1, revision, value.CandidateHash, input.CandidateGraphRedactedJSON, micros); err != nil {
			return repositoryWriteError("record promoted repair frontier", err)
		}
		// PIPE-148c. SELECTED BY STATUS, ORDERED DETERMINISTICALLY, AND
		// REFUSING AMBIGUITY.
		//
		// This used to select by content hash alone, with no status filter and
		// no ordering, and then stamp a hardcoded 'cleared'->'promoted'
		// transition on whatever row came back. Duplicate hashes ARE reachable
		// -- RecordOrLoadCanonicalRepairRevision can produce them -- and the
		// barrier above only proves that SOME row with this hash is cleared, not
		// that the row this query returns is the one. So promotion could stamp
		// an arbitrary row, and stamp it as having come from 'cleared' when it
		// had not: a fabricated state transition in an append-only history.
		//
		// The filter is now the same predicate the barrier checks -- the row
		// whose LATEST status is cleared -- so the row that satisfied the
		// barrier is the row that gets stamped.
		//
		// Two cleared rows sharing a hash are REFUSED rather than resolved by
		// ordering. Ordering makes the choice deterministic, which is worth
		// having, but determinism is not correctness: picking the lowest id
		// reproducibly would still be picking one of two candidates for reasons
		// unrelated to which is right. A refusal says so and stops.
		var stagedID string
		var statusSequence int
		var clearedCount int
		if err := tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_staged_revisions s
			WHERE s.epoch_id=? AND s.content_sha256=?
			  AND (SELECT h.to_status FROM repair_staged_revision_status_history h
			        WHERE h.staged_revision_id=s.id ORDER BY h.sequence DESC LIMIT 1)='cleared'`,
			value.EpochID, value.CandidateHash).Scan(&clearedCount); err != nil {
			return classify("count cleared staged revisions", err)
		}
		if clearedCount != 1 {
			return typedError(ErrConflict, "load promoted staged revision",
				fmt.Errorf(
					"%d staged revisions in epoch %s share candidate hash %s with a cleared "+
						"status; promotion refuses to choose between them",
					clearedCount, value.EpochID, value.CandidateHash))
		}
		if err := tx.sql.QueryRowContext(ctx, `SELECT s.id,(SELECT max(sequence) FROM repair_staged_revision_status_history WHERE staged_revision_id=s.id)
			FROM repair_staged_revisions s
			WHERE s.epoch_id=? AND s.content_sha256=?
			  AND (SELECT h.to_status FROM repair_staged_revision_status_history h
			        WHERE h.staged_revision_id=s.id ORDER BY h.sequence DESC LIMIT 1)='cleared'
			ORDER BY s.id LIMIT 1`, value.EpochID, value.CandidateHash).Scan(&stagedID, &statusSequence); err != nil {
			return fmt.Errorf("load promoted staged revision: %w", ErrConflict)
		}
		if _, err = tx.sql.ExecContext(ctx, `INSERT INTO repair_staged_revision_status_history(staged_revision_id,sequence,from_status,to_status,gate_result_id,evidence_sha256,created_at_unix_micros) VALUES(?,?,'cleared','promoted',NULL,?,?)`, stagedID, statusSequence+1, value.ProvenanceHash, micros); err != nil {
			return repositoryWriteError("record promoted staged status", err)
		}
		_, err = tx.sql.ExecContext(ctx, `INSERT INTO repair_promotions(id,epoch_id,expected_frontier_sha256,candidate_sha256,cleared_review_sha256,provenance_sha256,status,created_at_unix_micros) VALUES(?,?,?,?,?,?,'promoted',?)`, value.ID, value.EpochID, value.ExpectedFrontierHash, value.CandidateHash, value.ClearedReviewHash, value.ProvenanceHash, micros)
		return repositoryWriteError("record repair promotion", err)
	})
}
