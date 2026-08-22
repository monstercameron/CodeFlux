package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"codeflux.dev/codeflux/internal/domain"
)

// PIPE-139cl / PIPE-139cm. See migrations/000095_prompt_audit_boundaries.sql
// for the durable shape this file reads and writes.

const (
	MaximumPromptBoundaryEnvelopeBytes = 32 << 10
	MaximumPromptBoundarySchemaBytes   = 16 << 10
	MaximumPromptBoundaryReplyBytes    = 32 << 10
)

// PromptBoundary is one retained Rung 33 prompt-audit boundary: the exact
// redacted prompt, schema, and reply for one actual model prompt boundary,
// plus whatever decision PIPE-139cm's hostile review has reached for it so
// far.
type PromptBoundary struct {
	ID                domain.PromptBoundaryID
	TaskID            domain.TaskID
	RunID             domain.RunID
	Kind              domain.PromptBoundaryKind
	RepairCategory    string
	Revision          uint32
	SequenceIndex     uint32
	Envelope          domain.PromptBoundaryEnvelope
	PromptSHA256      string
	Schema            domain.PromptBoundarySchema
	SchemaSHA256      string
	ReplyRedactedJSON string
	ReplySHA256       string
	DecisionState     domain.PromptBoundaryDecisionState
	DecidedAt         *time.Time
	CreatedAt         time.Time
}

// RecordPromptBoundary declares intent to durably retain one actual model
// prompt boundary that a provider turn just completed.
type RecordPromptBoundary struct {
	TaskID            domain.TaskID
	RunID             domain.RunID
	Kind              domain.PromptBoundaryKind
	RepairCategory    string
	Envelope          domain.PromptBoundaryEnvelope
	Schema            domain.PromptBoundarySchema
	ReplyRedactedJSON string
}

// RecordPromptBoundary durably retains one boundary's exact redacted
// prompt/schema/reply triple, refuses a triple whose schema and reply
// disagree (domain.ValidatePromptBoundaryBinding), and refuses to begin the
// boundary at all until its predecessor in the same run survived
// independent hostile review (domain.ValidatePromptBoundarySequenceEntry) --
// PIPE-139cl's "No later prompt boundary may run until the current boundary
// survives independent hostile review".
func (repositories *Repositories) RecordPromptBoundary(
	ctx context.Context,
	input RecordPromptBoundary,
) (PromptBoundary, error) {
	if input.TaskID.IsZero() || input.RunID.IsZero() {
		return PromptBoundary{}, errors.New("record prompt boundary: task and run identity are required")
	}
	if err := domain.ValidatePromptBoundaryIdentity(input.Kind, input.RepairCategory); err != nil {
		return PromptBoundary{}, err
	}
	if err := domain.ValidatePromptBoundaryBinding(input.Schema, input.ReplyRedactedJSON); err != nil {
		return PromptBoundary{}, err
	}
	envelopeJSON, err := json.Marshal(input.Envelope)
	if err != nil {
		return PromptBoundary{}, err
	}
	if len(envelopeJSON) > MaximumPromptBoundaryEnvelopeBytes {
		return PromptBoundary{}, errors.New("record prompt boundary: retained prompt envelope exceeds the bound")
	}
	schemaJSON, err := json.Marshal(input.Schema)
	if err != nil {
		return PromptBoundary{}, err
	}
	if len(schemaJSON) > MaximumPromptBoundarySchemaBytes {
		return PromptBoundary{}, errors.New("record prompt boundary: retained schema exceeds the bound")
	}
	if !json.Valid([]byte(input.ReplyRedactedJSON)) || len(input.ReplyRedactedJSON) > MaximumPromptBoundaryReplyBytes {
		return PromptBoundary{}, errors.New("record prompt boundary: retained reply is invalid or exceeds the bound")
	}

	promptSHA := sha256Hex(string(envelopeJSON))
	schemaSHA := sha256Hex(string(schemaJSON))
	replySHA := sha256Hex(input.ReplyRedactedJSON)

	now, micros := repositories.timestamp()
	var result PromptBoundary
	err = repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		var runTaskID domain.TaskID
		if scanErr := transaction.sql.QueryRowContext(
			ctx, `SELECT task_id FROM runs WHERE id = ?`, input.RunID,
		).Scan(&runTaskID); errors.Is(scanErr, sql.ErrNoRows) {
			return typedError(ErrNotFound, "record prompt boundary", errors.New("run does not exist"))
		} else if scanErr != nil {
			return classify("load run for prompt boundary", scanErr)
		}
		if runTaskID != input.TaskID {
			return typedError(
				ErrNotFound, "record prompt boundary", errors.New("run does not belong to the given task"),
			)
		}

		previous, previousExists, findErr := findLatestPromptBoundarySlot(ctx, transaction.sql, input.RunID)
		if findErr != nil {
			return findErr
		}
		nextSequence := uint32(1)
		if previousExists {
			nextSequence = previous.sequence + 1
		}
		sameSlot := previousExists && previous.kind == input.Kind && previous.repairCategory == input.RepairCategory
		if seqErr := domain.ValidatePromptBoundarySequenceEntry(
			previousExists, previous.decision, sameSlot,
		); seqErr != nil {
			return typedError(ErrConflict, "record prompt boundary", seqErr)
		}

		revision, revisionErr := countPromptBoundaryRevisions(
			ctx, transaction.sql, input.RunID, input.Kind, input.RepairCategory,
		)
		if revisionErr != nil {
			return revisionErr
		}
		revision++

		id, idErr := domain.NewPromptBoundaryID()
		if idErr != nil {
			return idErr
		}
		if _, execErr := transaction.sql.ExecContext(
			ctx,
			`INSERT INTO prompt_audit_boundaries (
				id, task_id, run_id, boundary_kind, repair_category, revision,
				sequence_index, prompt_envelope_redacted_json, prompt_sha256,
				schema_redacted_json, schema_sha256, reply_redacted_json,
				reply_sha256, created_at_unix_micros
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, input.TaskID, input.RunID, string(input.Kind), input.RepairCategory, revision,
			nextSequence, string(envelopeJSON), promptSHA,
			string(schemaJSON), schemaSHA, input.ReplyRedactedJSON,
			replySHA, micros,
		); execErr != nil {
			return repositoryWriteError("record prompt boundary", execErr)
		}

		result = PromptBoundary{
			ID: id, TaskID: input.TaskID, RunID: input.RunID, Kind: input.Kind,
			RepairCategory: input.RepairCategory, Revision: revision, SequenceIndex: nextSequence,
			Envelope: input.Envelope, PromptSHA256: promptSHA,
			Schema: input.Schema, SchemaSHA256: schemaSHA,
			ReplyRedactedJSON: input.ReplyRedactedJSON, ReplySHA256: replySHA,
			DecisionState: domain.PromptBoundaryDecisionStatePending, CreatedAt: now,
		}
		return nil
	})
	if err != nil {
		return PromptBoundary{}, err
	}
	return result, nil
}

// promptBoundarySlot is the identity + decision of one run's most recently
// retained boundary, used to decide both the next sequence_index and whether
// the boundary about to be recorded is a same-slot retry of it.
type promptBoundarySlot struct {
	sequence       uint32
	kind           domain.PromptBoundaryKind
	repairCategory string
	decision       domain.PromptBoundaryDecisionState
}

func findLatestPromptBoundarySlot(
	ctx context.Context,
	queries acceptanceQuerier,
	runID domain.RunID,
) (promptBoundarySlot, bool, error) {
	row := queries.QueryRowContext(
		ctx,
		`SELECT sequence_index, boundary_kind, repair_category, decision_state
		 FROM prompt_audit_boundaries WHERE run_id = ? ORDER BY sequence_index DESC LIMIT 1`,
		runID,
	)
	var (
		slot     promptBoundarySlot
		kind     string
		decision string
	)
	err := row.Scan(&slot.sequence, &kind, &slot.repairCategory, &decision)
	if errors.Is(err, sql.ErrNoRows) {
		return promptBoundarySlot{}, false, nil
	}
	if err != nil {
		return promptBoundarySlot{}, false, classify("load latest prompt boundary slot", err)
	}
	slot.kind = domain.PromptBoundaryKind(kind)
	slot.decision = domain.PromptBoundaryDecisionState(decision)
	return slot, true, nil
}

func countPromptBoundaryRevisions(
	ctx context.Context,
	queries acceptanceQuerier,
	runID domain.RunID,
	kind domain.PromptBoundaryKind,
	repairCategory string,
) (uint32, error) {
	var count uint32
	err := queries.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM prompt_audit_boundaries
		 WHERE run_id = ? AND boundary_kind = ? AND repair_category = ?`,
		runID, string(kind), repairCategory,
	).Scan(&count)
	if err != nil {
		return 0, classify("count prompt boundary revisions", err)
	}
	return count, nil
}

// GetPromptBoundary returns one retained boundary by identity, refused with
// ErrNotFound when no such boundary was ever recorded.
func (repositories *Repositories) GetPromptBoundary(
	ctx context.Context,
	id domain.PromptBoundaryID,
) (PromptBoundary, error) {
	row := repositories.database.sql.QueryRowContext(
		ctx,
		`SELECT id, task_id, run_id, boundary_kind, repair_category, revision,
		        sequence_index, prompt_envelope_redacted_json, prompt_sha256,
		        schema_redacted_json, schema_sha256, reply_redacted_json,
		        reply_sha256, decision_state, decided_at_unix_micros,
		        created_at_unix_micros
		 FROM prompt_audit_boundaries WHERE id = ?`,
		id,
	)
	boundary, err := scanPromptBoundary(row)
	if errors.Is(err, sql.ErrNoRows) {
		return PromptBoundary{}, typedError(ErrNotFound, "get prompt boundary", err)
	}
	if err != nil {
		return PromptBoundary{}, classify("get prompt boundary", err)
	}
	return boundary, nil
}

type promptBoundaryRow interface {
	Scan(dest ...any) error
}

func scanPromptBoundary(row promptBoundaryRow) (PromptBoundary, error) {
	var (
		boundary        PromptBoundary
		kind            string
		envelopeJSON    string
		schemaJSON      string
		decisionState   string
		decidedAtMicros sql.NullInt64
		createdAtMicros int64
	)
	if err := row.Scan(
		&boundary.ID, &boundary.TaskID, &boundary.RunID, &kind, &boundary.RepairCategory,
		&boundary.Revision, &boundary.SequenceIndex, &envelopeJSON, &boundary.PromptSHA256,
		&schemaJSON, &boundary.SchemaSHA256, &boundary.ReplyRedactedJSON, &boundary.ReplySHA256,
		&decisionState, &decidedAtMicros, &createdAtMicros,
	); err != nil {
		return PromptBoundary{}, err
	}
	boundary.Kind = domain.PromptBoundaryKind(kind)
	boundary.DecisionState = domain.PromptBoundaryDecisionState(decisionState)
	boundary.CreatedAt = repositoryTime(createdAtMicros)
	if decidedAtMicros.Valid {
		decided := repositoryTime(decidedAtMicros.Int64)
		boundary.DecidedAt = &decided
	}
	envelope, err := domain.ParsePromptBoundaryEnvelope(envelopeJSON)
	if err != nil {
		return PromptBoundary{}, err
	}
	boundary.Envelope = envelope
	schema, err := domain.ParsePromptBoundarySchema(schemaJSON)
	if err != nil {
		return PromptBoundary{}, err
	}
	boundary.Schema = schema
	return boundary, nil
}

// PromptBoundaryReviewFinding is one durable PIPE-139cm axis result for one
// retained boundary.
type PromptBoundaryReviewFinding struct {
	ID         domain.PromptBoundaryReviewFindingID
	BoundaryID domain.PromptBoundaryID
	Axis       domain.PromptBoundaryReviewAxis
	Outcome    domain.PromptBoundaryReviewOutcome
	Rationale  string
	RecordedAt time.Time
}

// RecordPromptBoundaryReviewFinding declares intent to durably attach one
// axis's hostile-review result to one still-undecided boundary.
type RecordPromptBoundaryReviewFinding struct {
	BoundaryID domain.PromptBoundaryID
	Axis       domain.PromptBoundaryReviewAxis
	Outcome    domain.PromptBoundaryReviewOutcome
	Rationale  string
}

// RecordPromptBoundaryReviewFinding durably records one axis's hostile
// review result. A retry naming the same (boundary, axis) with identical
// facts is idempotent; a retry that disagrees is refused as ErrConflict --
// axis findings are immutable history, matching prompt_audit_boundaries own
// content immutability. Recording against an already-decided boundary is
// refused: PIPE-139cm's whole point is that later work cannot repeat a
// closed review.
func (repositories *Repositories) RecordPromptBoundaryReviewFinding(
	ctx context.Context,
	input RecordPromptBoundaryReviewFinding,
) (PromptBoundaryReviewFinding, error) {
	finding := domain.PromptBoundaryReviewFinding{
		Axis: input.Axis, Outcome: input.Outcome, Rationale: input.Rationale,
	}
	if err := domain.ValidatePromptBoundaryReviewFinding(finding); err != nil {
		return PromptBoundaryReviewFinding{}, err
	}
	if input.BoundaryID.IsZero() {
		return PromptBoundaryReviewFinding{}, errors.New(
			"record prompt boundary review finding: boundary identity is required",
		)
	}

	_, micros := repositories.timestamp()
	var result PromptBoundaryReviewFinding
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		var decisionState string
		if scanErr := transaction.sql.QueryRowContext(
			ctx, `SELECT decision_state FROM prompt_audit_boundaries WHERE id = ?`, input.BoundaryID,
		).Scan(&decisionState); errors.Is(scanErr, sql.ErrNoRows) {
			return typedError(
				ErrNotFound, "record prompt boundary review finding", errors.New("boundary does not exist"),
			)
		} else if scanErr != nil {
			return classify("load boundary for review finding", scanErr)
		}
		if decisionState != string(domain.PromptBoundaryDecisionStatePending) {
			return typedError(
				ErrConflict, "record prompt boundary review finding",
				errors.New("boundary is already decided; later work cannot repeat a closed review"),
			)
		}

		existing, found, findErr := findPromptBoundaryReviewFinding(ctx, transaction.sql, input.BoundaryID, input.Axis)
		if findErr != nil {
			return findErr
		}
		if found {
			if existing.Outcome != input.Outcome || existing.Rationale != input.Rationale {
				return typedError(
					ErrConflict, "record prompt boundary review finding",
					errors.New("this axis already carries a different recorded finding"),
				)
			}
			result = existing
			return nil
		}

		id, idErr := domain.NewPromptBoundaryReviewFindingID()
		if idErr != nil {
			return idErr
		}
		if _, execErr := transaction.sql.ExecContext(
			ctx,
			`INSERT INTO prompt_audit_boundary_review_findings (
				id, boundary_id, axis, outcome, rationale_redacted, recorded_at_unix_micros
			) VALUES (?, ?, ?, ?, ?, ?)`,
			id, input.BoundaryID, string(input.Axis), string(input.Outcome), input.Rationale, micros,
		); execErr != nil {
			return repositoryWriteError("record prompt boundary review finding", execErr)
		}
		result = PromptBoundaryReviewFinding{
			ID: id, BoundaryID: input.BoundaryID, Axis: input.Axis,
			Outcome: input.Outcome, Rationale: input.Rationale, RecordedAt: repositoryTime(micros),
		}
		return nil
	})
	if err != nil {
		return PromptBoundaryReviewFinding{}, err
	}
	return result, nil
}

func findPromptBoundaryReviewFinding(
	ctx context.Context,
	queries acceptanceQuerier,
	boundaryID domain.PromptBoundaryID,
	axis domain.PromptBoundaryReviewAxis,
) (PromptBoundaryReviewFinding, bool, error) {
	row := queries.QueryRowContext(
		ctx,
		`SELECT id, outcome, rationale_redacted, recorded_at_unix_micros
		 FROM prompt_audit_boundary_review_findings WHERE boundary_id = ? AND axis = ?`,
		boundaryID, string(axis),
	)
	var (
		id        domain.PromptBoundaryReviewFindingID
		outcome   string
		rationale string
		micros    int64
	)
	err := row.Scan(&id, &outcome, &rationale, &micros)
	if errors.Is(err, sql.ErrNoRows) {
		return PromptBoundaryReviewFinding{}, false, nil
	}
	if err != nil {
		return PromptBoundaryReviewFinding{}, false, classify("load prompt boundary review finding", err)
	}
	return PromptBoundaryReviewFinding{
		ID: id, BoundaryID: boundaryID, Axis: axis,
		Outcome: domain.PromptBoundaryReviewOutcome(outcome), Rationale: rationale,
		RecordedAt: repositoryTime(micros),
	}, true, nil
}

// ListPromptBoundaryReviewFindings returns every axis finding recorded so
// far against one boundary, in no particular order.
func (repositories *Repositories) ListPromptBoundaryReviewFindings(
	ctx context.Context,
	boundaryID domain.PromptBoundaryID,
) ([]PromptBoundaryReviewFinding, error) {
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT id, axis, outcome, rationale_redacted, recorded_at_unix_micros
		 FROM prompt_audit_boundary_review_findings WHERE boundary_id = ? ORDER BY axis`,
		boundaryID,
	)
	if err != nil {
		return nil, classify("list prompt boundary review findings", err)
	}
	defer rows.Close()
	var findings []PromptBoundaryReviewFinding
	for rows.Next() {
		var (
			id        domain.PromptBoundaryReviewFindingID
			axis      string
			outcome   string
			rationale string
			micros    int64
		)
		if scanErr := rows.Scan(&id, &axis, &outcome, &rationale, &micros); scanErr != nil {
			return nil, classify("scan prompt boundary review finding", scanErr)
		}
		findings = append(findings, PromptBoundaryReviewFinding{
			ID: id, BoundaryID: boundaryID, Axis: domain.PromptBoundaryReviewAxis(axis),
			Outcome: domain.PromptBoundaryReviewOutcome(outcome), Rationale: rationale,
			RecordedAt: repositoryTime(micros),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, classify("iterate prompt boundary review findings", err)
	}
	return findings, nil
}

// PromptBoundaryReviewProgress reports how many of the eight declared
// PIPE-139cm axes have a recorded finding against one boundary, so far --
// the "partial database report" PIPE-139cl's ticket text asks for. Recorded
// < Total is unambiguously a partial review, distinguishable from a boundary
// that carries no findings at all (Recorded == 0) and from one whose review
// is actually complete (Recorded == Total).
func (repositories *Repositories) PromptBoundaryReviewProgress(
	ctx context.Context,
	boundaryID domain.PromptBoundaryID,
) (recorded int, total int, err error) {
	findings, err := repositories.ListPromptBoundaryReviewFindings(ctx, boundaryID)
	if err != nil {
		return 0, 0, err
	}
	return len(findings), len(domain.AllPromptBoundaryReviewAxes()), nil
}

// decisionSummaryEntry is the compact, secret-free {axis, outcome} shape
// persisted in decision_summary_redacted_json. Rationale text is not
// duplicated here -- it already lives, immutably, in
// prompt_audit_boundary_review_findings.
type decisionSummaryEntry struct {
	Axis    domain.PromptBoundaryReviewAxis    `json:"axis"`
	Outcome domain.PromptBoundaryReviewOutcome `json:"outcome"`
}

// DecidePromptBoundary derives and durably records one boundary's one-shot
// terminal decision from every finding recorded against it so far
// (domain.DerivePromptBoundaryDecision). It refuses -- without writing
// anything -- when fewer than all eight axes have been reviewed yet
// (domain.ErrPromptBoundaryReviewIncomplete): a partial review can never be
// silently promoted to a decision.
func (repositories *Repositories) DecidePromptBoundary(
	ctx context.Context,
	boundaryID domain.PromptBoundaryID,
) (PromptBoundary, error) {
	findings, err := repositories.ListPromptBoundaryReviewFindings(ctx, boundaryID)
	if err != nil {
		return PromptBoundary{}, err
	}
	domainFindings := make([]domain.PromptBoundaryReviewFinding, 0, len(findings))
	for _, finding := range findings {
		domainFindings = append(domainFindings, domain.PromptBoundaryReviewFinding{
			Axis: finding.Axis, Outcome: finding.Outcome, Rationale: finding.Rationale,
		})
	}
	decision, err := domain.DerivePromptBoundaryDecision(domainFindings)
	if err != nil {
		return PromptBoundary{}, err
	}
	if err := domain.ValidatePromptBoundaryDecisionTransition(
		domain.PromptBoundaryDecisionStatePending, decision,
	); err != nil {
		return PromptBoundary{}, err
	}

	summary := make([]decisionSummaryEntry, 0, len(findings))
	for _, finding := range findings {
		summary = append(summary, decisionSummaryEntry{Axis: finding.Axis, Outcome: finding.Outcome})
	}
	summaryJSON, err := json.Marshal(summary)
	if err != nil {
		return PromptBoundary{}, err
	}

	_, micros := repositories.timestamp()
	var result PromptBoundary
	err = repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		commandResult, execErr := transaction.sql.ExecContext(
			ctx,
			`UPDATE prompt_audit_boundaries
			 SET decision_state = ?, decision_summary_redacted_json = ?, decided_at_unix_micros = ?
			 WHERE id = ? AND decision_state = 'pending'`,
			string(decision), string(summaryJSON), micros, boundaryID,
		)
		if execErr != nil {
			return repositoryWriteError("decide prompt boundary", execErr)
		}
		affected, affectedErr := commandResult.RowsAffected()
		if affectedErr != nil {
			return classify("decide prompt boundary", affectedErr)
		}
		if affected == 0 {
			return typedError(
				ErrConflict, "decide prompt boundary",
				errors.New("boundary does not exist or was already decided"),
			)
		}
		row := transaction.sql.QueryRowContext(
			ctx,
			`SELECT id, task_id, run_id, boundary_kind, repair_category, revision,
			        sequence_index, prompt_envelope_redacted_json, prompt_sha256,
			        schema_redacted_json, schema_sha256, reply_redacted_json,
			        reply_sha256, decision_state, decided_at_unix_micros,
			        created_at_unix_micros
			 FROM prompt_audit_boundaries WHERE id = ?`,
			boundaryID,
		)
		boundary, scanErr := scanPromptBoundary(row)
		if scanErr != nil {
			return classify("reload decided prompt boundary", scanErr)
		}
		result = boundary
		return nil
	})
	if err != nil {
		return PromptBoundary{}, err
	}
	return result, nil
}
