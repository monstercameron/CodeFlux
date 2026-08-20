// Package storage: contradictions and tombstones (MEM-047).
//
// A contradiction is an owned, resolvable question the system cannot answer
// alone -- the definition of work for a person, and therefore the curation
// queue. An open one blocks its subject's auto-retirement, because retiring a
// memory whose correctness is under question answers the question by deletion.
//
// A tombstone is what stops retirement from being a loop. Without one, the same
// conditions that produced a retired memory reproduce it, it retires again, and
// nothing remembers having already decided.
package storage

import (
	"context"
	"database/sql"
	"errors"

	"codeflux.dev/codeflux/internal/domain"
)

// MemoryContradictionKind names what noticed the contradiction.
type MemoryContradictionKind string

const (
	// ContradictionFalsification: evidence directly refutes the claim.
	ContradictionFalsification MemoryContradictionKind = "falsification"
	// ContradictionCollision: two memories cannot both be true. Proves one is
	// false without proving which, which is why it opens a question rather
	// than quarantining anything.
	ContradictionCollision MemoryContradictionKind = "collision"
	// ContradictionRejectionPattern: an agent rejected the memory repeatedly
	// for the same stated reason. A truth signal arriving through an
	// effectiveness channel.
	ContradictionRejectionPattern MemoryContradictionKind = "rejection-pattern"
	// ContradictionStaleness: the base the claim was derived from has moved.
	ContradictionStaleness MemoryContradictionKind = "staleness"
)

// IsValid reports whether the kind is declared.
func (value MemoryContradictionKind) IsValid() bool {
	switch value {
	case ContradictionFalsification, ContradictionCollision,
		ContradictionRejectionPattern, ContradictionStaleness:
		return true
	default:
		return false
	}
}

// MemoryContradictionState is the resolution state machine.
type MemoryContradictionState string

const (
	ContradictionOpen                MemoryContradictionState = "open"
	ContradictionResolvedQuarantined MemoryContradictionState = "resolved-quarantined"
	ContradictionResolvedNarrowed    MemoryContradictionState = "resolved-narrowed"
	// ContradictionResolvedNotADefect is a real outcome, not an escape hatch:
	// two positives whose applicability turned out not to overlap resolve here,
	// and the row is the record that the pair was examined.
	ContradictionResolvedNotADefect MemoryContradictionState = "resolved-not-a-defect"
	// ContradictionSuperseded covers a contradiction whose subject was
	// re-minted under a new identity before anyone settled it. Without this
	// state those rows stay open forever and the open count -- the curation
	// queue -- decays into noise.
	ContradictionSuperseded MemoryContradictionState = "superseded"
)

// IsResolution reports whether the state is terminal.
func (value MemoryContradictionState) IsResolution() bool {
	switch value {
	case ContradictionResolvedQuarantined, ContradictionResolvedNarrowed,
		ContradictionResolvedNotADefect, ContradictionSuperseded:
		return true
	default:
		return false
	}
}

// OpenMemoryContradiction declares one contradiction to file.
type OpenMemoryContradiction struct {
	ID        string
	ProjectID domain.ProjectID
	Kind      MemoryContradictionKind
	// SubjectArtifactID is the memory the question is about.
	SubjectArtifactID domain.MemoryArtifactID
	// CounterpartArtifactID is required for a collision and forbidden
	// otherwise: only a collision has another party.
	CounterpartArtifactID *domain.MemoryArtifactID
	// EvidenceID is permitted only for a falsification, which is the only kind
	// that names the thing that refutes.
	EvidenceID     *domain.EvidenceID
	DetailRedacted string
	IdempotencyKey string
}

// MemoryContradiction is one stored contradiction.
type MemoryContradiction struct {
	ID                    string
	ProjectID             domain.ProjectID
	Kind                  MemoryContradictionKind
	SubjectArtifactID     domain.MemoryArtifactID
	CounterpartArtifactID *domain.MemoryArtifactID
	EvidenceID            *domain.EvidenceID
	DetailRedacted        string
	State                 MemoryContradictionState
	ResolvedBy            *string
	OpenedAtMicros        int64
	ResolvedAtMicros      *int64
	IdempotencyKey        string
}

// OpenMemoryContradiction files one contradiction, idempotently.
//
// Idempotency is load-bearing rather than defensive: collision detection
// re-runs on every co-retrieval, so without a deterministic key one
// disagreement would file one row per run and the curation queue would be
// unusable within a day. A retry with the same (subject, key) returns the
// existing row untouched.
func (repositories *Repositories) OpenMemoryContradiction(
	ctx context.Context,
	input OpenMemoryContradiction,
) (MemoryContradiction, error) {
	switch {
	case input.ID == "":
		return MemoryContradiction{}, errors.New("contradiction ID must not be empty")
	case input.ProjectID.IsZero():
		return MemoryContradiction{}, errors.New("project ID must not be empty")
	case !input.Kind.IsValid():
		return MemoryContradiction{}, errors.New("contradiction kind is not declared")
	case input.SubjectArtifactID.IsZero():
		return MemoryContradiction{}, errors.New("contradiction subject must not be empty")
	case input.IdempotencyKey == "":
		return MemoryContradiction{}, errors.New("contradiction idempotency key must not be empty")
	}
	if err := validateBounded("contradiction detail", input.DetailRedacted, 2048); err != nil {
		return MemoryContradiction{}, err
	}
	if input.DetailRedacted == "" {
		return MemoryContradiction{}, errors.New("contradiction detail must not be empty")
	}
	if (input.Kind == ContradictionCollision) != (input.CounterpartArtifactID != nil) {
		return MemoryContradiction{}, errors.New("a collision names a counterpart artifact and no other kind may")
	}
	if input.Kind != ContradictionFalsification && input.EvidenceID != nil {
		return MemoryContradiction{}, errors.New("only a falsification names the evidence that refutes")
	}

	if existing, found, err := repositories.findContradictionByIdempotency(ctx, input.SubjectArtifactID, input.IdempotencyKey); err != nil {
		return MemoryContradiction{}, err
	} else if found {
		return existing, nil
	}

	_, micros := repositories.timestamp()
	if err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		_, err := transaction.sql.ExecContext(
			ctx,
			`INSERT INTO memory_contradictions
			 (id, project_id, kind, subject_artifact_id, counterpart_artifact_id, evidence_id,
			  detail_redacted, state, resolved_by, opened_at_unix_micros, resolved_at_unix_micros, idempotency_key)
			 VALUES (?, ?, ?, ?, ?, ?, ?, 'open', NULL, ?, NULL, ?)`,
			input.ID, input.ProjectID, string(input.Kind), input.SubjectArtifactID,
			nullableMemoryArtifactID(input.CounterpartArtifactID), nullableEvidenceID(input.EvidenceID),
			input.DetailRedacted, micros, input.IdempotencyKey,
		)
		return repositoryWriteError("open memory contradiction", err)
	}); err != nil {
		return MemoryContradiction{}, err
	}
	return MemoryContradiction{
		ID: input.ID, ProjectID: input.ProjectID, Kind: input.Kind,
		SubjectArtifactID: input.SubjectArtifactID, CounterpartArtifactID: input.CounterpartArtifactID,
		EvidenceID: input.EvidenceID, DetailRedacted: input.DetailRedacted,
		State: ContradictionOpen, OpenedAtMicros: micros, IdempotencyKey: input.IdempotencyKey,
	}, nil
}

// ResolveMemoryContradiction moves one open contradiction to a terminal state.
//
// resolvedBy is required and unbounded in meaning on purpose: it is an oracle
// identity for a mechanical resolution or an approval identity for a human one,
// and a resolution nobody can be attributed to is not a resolution.
func (repositories *Repositories) ResolveMemoryContradiction(
	ctx context.Context,
	id string,
	state MemoryContradictionState,
	resolvedBy string,
) error {
	switch {
	case id == "":
		return errors.New("contradiction ID must not be empty")
	case !state.IsResolution():
		return errors.New("contradiction resolution state is not terminal")
	case resolvedBy == "":
		return errors.New("a contradiction resolution must name who or what resolved it")
	}
	return repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		return repositories.resolveMemoryContradictionWithin(ctx, transaction, id, state, resolvedBy)
	})
}

// resolveMemoryContradictionWithin is the resolution INSIDE a caller's
// transaction (MEM-057), so settling a question and applying whatever settled
// it commit together.
func (repositories *Repositories) resolveMemoryContradictionWithin(
	ctx context.Context,
	transaction *Transaction,
	id string,
	state MemoryContradictionState,
	resolvedBy string,
) error {
	_, micros := repositories.timestamp()
	return func() error {
		result, err := transaction.sql.ExecContext(
			ctx,
			`UPDATE memory_contradictions
			 SET state = ?, resolved_by = ?, resolved_at_unix_micros = ?
			 WHERE id = ? AND state = 'open'`,
			string(state), resolvedBy, micros, id,
		)
		if err != nil {
			return repositoryWriteError("resolve memory contradiction", err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return repositoryWriteError("resolve memory contradiction", err)
		}
		if affected == 0 {
			// Either it does not exist or it is already resolved. Both are the
			// caller believing something false about the queue.
			return typedError(ErrConflict, "resolve memory contradiction",
				errors.New("no open contradiction with that ID"))
		}
		return nil
	}()
}

// HasOpenContradiction reports whether artifactID has an unresolved question
// against it.
//
// This is the predicate the retirement sweep consults: a memory with an open
// contradiction never auto-fails, because auto-retiring it would answer the
// question by deletion.
func (repositories *Repositories) HasOpenContradiction(
	ctx context.Context,
	artifactID domain.MemoryArtifactID,
) (bool, error) {
	if artifactID.IsZero() {
		return false, errors.New("memory artifact ID must not be empty")
	}
	var count int
	if err := repositories.database.sql.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM memory_contradictions WHERE subject_artifact_id = ? AND state = 'open'`,
		artifactID,
	).Scan(&count); err != nil {
		return false, classify("check open memory contradiction", err)
	}
	return count > 0, nil
}

// CountOpenContradictions is the curation trigger's query (MEM-062): how much
// work is waiting for a person in this project.
func (repositories *Repositories) CountOpenContradictions(
	ctx context.Context,
	projectID domain.ProjectID,
) (int, error) {
	if projectID.IsZero() {
		return 0, errors.New("project ID must not be empty")
	}
	var count int
	if err := repositories.database.sql.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM memory_contradictions WHERE project_id = ? AND state = 'open'`,
		projectID,
	).Scan(&count); err != nil {
		return 0, classify("count open memory contradictions", err)
	}
	return count, nil
}

// GetMemoryContradiction reads one contradiction by ID.
func (repositories *Repositories) GetMemoryContradiction(
	ctx context.Context,
	id string,
) (MemoryContradiction, bool, error) {
	if id == "" {
		return MemoryContradiction{}, false, errors.New("contradiction ID must not be empty")
	}
	return repositories.scanOneContradiction(ctx, contradictionSelect+` WHERE id = ?`, id)
}

func (repositories *Repositories) findContradictionByIdempotency(
	ctx context.Context,
	subject domain.MemoryArtifactID,
	key string,
) (MemoryContradiction, bool, error) {
	return repositories.scanOneContradiction(
		ctx, contradictionSelect+` WHERE subject_artifact_id = ? AND idempotency_key = ?`, subject, key,
	)
}

const contradictionSelect = `SELECT
	id, project_id, kind, subject_artifact_id, counterpart_artifact_id, evidence_id,
	detail_redacted, state, resolved_by, opened_at_unix_micros, resolved_at_unix_micros, idempotency_key
 FROM memory_contradictions`

func (repositories *Repositories) scanOneContradiction(
	ctx context.Context,
	query string,
	args ...any,
) (MemoryContradiction, bool, error) {
	var (
		record      MemoryContradiction
		kind, state string
	)
	var (
		counterpartRaw *string
		evidenceRaw    *string
		resolvedByRaw  *string
		resolvedAtRaw  *int64
	)
	err := repositories.database.sql.QueryRowContext(ctx, query, args...).Scan(
		&record.ID, &record.ProjectID, &kind, &record.SubjectArtifactID,
		&counterpartRaw, &evidenceRaw, &record.DetailRedacted, &state,
		&resolvedByRaw, &record.OpenedAtMicros, &resolvedAtRaw, &record.IdempotencyKey,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return MemoryContradiction{}, false, nil
		}
		return MemoryContradiction{}, false, classify("get memory contradiction", err)
	}
	record.Kind = MemoryContradictionKind(kind)
	record.State = MemoryContradictionState(state)
	if counterpartRaw != nil {
		id, parseErr := domain.ParseMemoryArtifactID(*counterpartRaw)
		if parseErr != nil {
			return MemoryContradiction{}, false, classify("get memory contradiction", parseErr)
		}
		record.CounterpartArtifactID = &id
	}
	if evidenceRaw != nil {
		id, parseErr := domain.ParseEvidenceID(*evidenceRaw)
		if parseErr != nil {
			return MemoryContradiction{}, false, classify("get memory contradiction", parseErr)
		}
		record.EvidenceID = &id
	}
	record.ResolvedBy = resolvedByRaw
	record.ResolvedAtMicros = resolvedAtRaw
	return record, true, nil
}

func nullableMemoryArtifactID(value *domain.MemoryArtifactID) any {
	if value == nil {
		return nil
	}
	return *value
}

// -----------------------------------------------------------------------
// Tombstones (MEM-047)
// -----------------------------------------------------------------------

// MemoryTombstoneReason names why an identity was retired, and it is the
// column the mint-time check switches on.
type MemoryTombstoneReason string

const (
	// TombstoneNeverUsed: presented and never acted on. A re-mint is allowed,
	// ranked down: it failed to earn a slot once.
	TombstoneNeverUsed MemoryTombstoneReason = "never-used"
	// TombstoneNeverEligible: retrieved repeatedly and gate-rejected every
	// time. A re-mint is refused unless the fingerprint class differs.
	TombstoneNeverEligible MemoryTombstoneReason = "never-eligible"
	// TombstoneNeverPresented: eligible but always ranked out.
	TombstoneNeverPresented MemoryTombstoneReason = "never-presented"
	// TombstoneInvalidatedWithCounterexample: refuted. A re-mint from the same
	// evidence is the repair-in-place §31 forbids, so it is refused outright.
	TombstoneInvalidatedWithCounterexample MemoryTombstoneReason = "invalidated-with-counterexample"
	// TombstoneExpiredHypothesis: all four promotion routes were tried and
	// none applied.
	TombstoneExpiredHypothesis MemoryTombstoneReason = "expired-hypothesis"
)

// IsValid reports whether the reason is declared.
func (value MemoryTombstoneReason) IsValid() bool {
	switch value {
	case TombstoneNeverUsed, TombstoneNeverEligible, TombstoneNeverPresented,
		TombstoneInvalidatedWithCounterexample, TombstoneExpiredHypothesis:
		return true
	default:
		return false
	}
}

// RefusesReMint reports whether this tombstone forbids minting the same
// normalised identity again.
//
// Only a counterexample does. §31: a successor needs a new identity AND fresh
// admission requirements, and it carries the original counterexample -- so
// re-minting from the same evidence is the repair-in-place that section
// forbids. The other reasons say a memory failed to earn its slot, which is a
// reason to rank it down on a retry, not to forbid the retry.
func (value MemoryTombstoneReason) RefusesReMint() bool {
	return value == TombstoneInvalidatedWithCounterexample
}

// RecordMemoryTombstone declares one retirement to remember.
type RecordMemoryTombstone struct {
	ProjectID                domain.ProjectID
	NormalisedIdentity       string
	Kind                     domain.MemoryArtifactKind
	RetiredArtifactID        domain.MemoryArtifactID
	Reason                   MemoryTombstoneReason
	CounterexampleEvidenceID *domain.EvidenceID
	ExposuresAtRetirement    int
}

// MemoryTombstone is one stored retirement record.
type MemoryTombstone struct {
	ProjectID                domain.ProjectID
	NormalisedIdentity       string
	Kind                     domain.MemoryArtifactKind
	RetiredArtifactID        domain.MemoryArtifactID
	Reason                   MemoryTombstoneReason
	CounterexampleEvidenceID *domain.EvidenceID
	ExposuresAtRetirement    int
	RetiredAtMicros          int64
}

// RecordMemoryTombstone remembers that an identity was retired.
func (repositories *Repositories) RecordMemoryTombstone(
	ctx context.Context,
	input RecordMemoryTombstone,
) error {
	switch {
	case input.ProjectID.IsZero():
		return errors.New("project ID must not be empty")
	case input.NormalisedIdentity == "":
		return errors.New("tombstone normalised identity must not be empty")
	case input.RetiredArtifactID.IsZero():
		return errors.New("tombstone retired artifact ID must not be empty")
	case !input.Reason.IsValid():
		return errors.New("tombstone reason is not declared")
	case input.ExposuresAtRetirement < 0:
		return errors.New("tombstone exposure count must not be negative")
	}
	if input.Reason.RefusesReMint() != (input.CounterexampleEvidenceID != nil) {
		return errors.New("a counterexample retirement names its counterexample and no other reason may")
	}
	if err := validateBounded("tombstone normalised identity", input.NormalisedIdentity, 2048); err != nil {
		return err
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		_, err := transaction.sql.ExecContext(
			ctx,
			`INSERT OR IGNORE INTO memory_tombstones
			 (project_id, normalised_identity, kind, retired_artifact_id, reason,
			  counterexample_evidence_id, exposures_at_retirement, retired_at_unix_micros)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			input.ProjectID, input.NormalisedIdentity, string(input.Kind), input.RetiredArtifactID,
			string(input.Reason), nullableEvidenceID(input.CounterexampleEvidenceID),
			input.ExposuresAtRetirement, micros,
		)
		return repositoryWriteError("record memory tombstone", err)
	})
}

// ListMemoryTombstones reads every retirement recorded for one normalised
// identity, newest first.
//
// Plural because an identity can be retired more than once -- a re-mint that
// failed to earn its slot again is a different, later fact, and the mint-time
// check wants to see that history rather than only the most recent verdict.
func (repositories *Repositories) ListMemoryTombstones(
	ctx context.Context,
	projectID domain.ProjectID,
	normalisedIdentity string,
) ([]MemoryTombstone, error) {
	switch {
	case projectID.IsZero():
		return nil, errors.New("project ID must not be empty")
	case normalisedIdentity == "":
		return nil, errors.New("normalised identity must not be empty")
	}
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT project_id, normalised_identity, kind, retired_artifact_id, reason,
		        counterexample_evidence_id, exposures_at_retirement, retired_at_unix_micros
		 FROM memory_tombstones
		 WHERE project_id = ? AND normalised_identity = ?
		 ORDER BY retired_at_unix_micros DESC`,
		projectID, normalisedIdentity,
	)
	if err != nil {
		return nil, classify("list memory tombstones", err)
	}
	defer rows.Close()
	var tombstones []MemoryTombstone
	for rows.Next() {
		var (
			record         MemoryTombstone
			kind, reason   string
			counterexample *string
		)
		if err := rows.Scan(
			&record.ProjectID, &record.NormalisedIdentity, &kind, &record.RetiredArtifactID,
			&reason, &counterexample, &record.ExposuresAtRetirement, &record.RetiredAtMicros,
		); err != nil {
			return nil, classify("scan memory tombstone", err)
		}
		record.Kind = domain.MemoryArtifactKind(kind)
		record.Reason = MemoryTombstoneReason(reason)
		if counterexample != nil {
			id, parseErr := domain.ParseEvidenceID(*counterexample)
			if parseErr != nil {
				return nil, classify("scan memory tombstone", parseErr)
			}
			record.CounterexampleEvidenceID = &id
		}
		tombstones = append(tombstones, record)
	}
	if err := rows.Err(); err != nil {
		return nil, classify("list memory tombstones", err)
	}
	return tombstones, nil
}

// MintIsRefusedByTombstone reports whether any recorded retirement of this
// identity forbids minting it again, and which reason did (MEM-047, §4.13).
//
// Checked BEFORE dedupe in the mint pipeline: a retired identity must be caught
// before the dedupe path reconfirms it back into life.
func (repositories *Repositories) MintIsRefusedByTombstone(
	ctx context.Context,
	projectID domain.ProjectID,
	normalisedIdentity string,
) (MemoryTombstoneReason, bool, error) {
	tombstones, err := repositories.ListMemoryTombstones(ctx, projectID, normalisedIdentity)
	if err != nil {
		return "", false, err
	}
	for _, tombstone := range tombstones {
		if tombstone.Reason.RefusesReMint() {
			return tombstone.Reason, true, nil
		}
	}
	return "", false, nil
}

// ResolveContradictionByQuarantine settles one contradiction by quarantining
// its subject and cascading, in that order (MEM-049).
//
// This is the caller CascadeMemoryArtifactInvalidationTransitively never had.
// The cascade has been complete and tested since M21-G04 and unreachable: it
// needed a graph, which MEM-045 and MEM-046 now write, and a trigger, which the
// falsification watch and the rejection-pattern check now file.
//
// Order matters and is not interchangeable. The subject is quarantined first,
// so a cascade that fails partway still leaves the refuted claim itself
// stripped of authority -- the opposite order could leave the origin
// authority-bearing while its descendants were already quarantined, which is
// the most confusing possible half-state.
//
// The contradiction is resolved LAST, so a failure anywhere leaves the question
// open. A contradiction marked resolved by a cascade that did not finish would
// remove the only record that anyone still needs to look.
func (repositories *Repositories) ResolveContradictionByQuarantine(
	ctx context.Context,
	contradictionID string,
	resolvedBy string,
) (MemoryArtifactCascadeOutcome, error) {
	contradiction, found, err := repositories.GetMemoryContradiction(ctx, contradictionID)
	if err != nil {
		return MemoryArtifactCascadeOutcome{}, err
	}
	if !found {
		return MemoryArtifactCascadeOutcome{}, typedError(ErrNotFound,
			"resolve contradiction by quarantine", errors.New("no such contradiction"))
	}
	if contradiction.State != ContradictionOpen {
		return MemoryArtifactCascadeOutcome{}, typedError(ErrConflict,
			"resolve contradiction by quarantine", errors.New("contradiction is already resolved"))
	}

	// MEM-057: quarantine, cascade and resolution are ONE transaction.
	//
	// They were three calls ordered so a partial failure was safe -- quarantine
	// first, cascade second, resolve last, so a failure anywhere left the
	// question open and never left the refuted claim itself authority-bearing.
	// Safe ordering narrows the window; it does not close it. A failure between
	// the cascade's first and last quarantine still left authority-bearing
	// descendants of a refuted claim standing, which is the exact state the
	// cascade exists to prevent.
	var outcome MemoryArtifactCascadeOutcome
	err = repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		revision, err := latestMemoryArtifactRevisionWithin(
			ctx, transaction.sql, contradiction.SubjectArtifactID)
		if err != nil {
			return err
		}
		if revision.Maturity.CanReachAuthority() {
			if _, err := repositories.transitionMemoryArtifactMaturityWithin(ctx, transaction,
				TransitionMemoryArtifactMaturity{
					RevisionID: revision.RevisionID, From: revision.Maturity,
					To:             domain.MaturityStateQuarantined,
					ReasonKind:     MemoryArtifactInvalidationReasonOther,
					DetailRedacted: contradiction.DetailRedacted,
					// The counterexample travels with the quarantine when there
					// is one: §31 requires a successor to carry the original
					// counterexample, and it can only do that if the quarantine
					// recorded it.
					CounterexampleEvidenceID: contradiction.EvidenceID,
					IdempotencyKey:           "contradiction-quarantine:" + contradictionID,
				}); err != nil {
				return err
			}
		}
		cascaded, err := repositories.cascadeMemoryArtifactInvalidationWithin(ctx, transaction,
			CascadeMemoryArtifactInvalidation{
				ProjectID:            contradiction.ProjectID,
				OriginArtifactID:     contradiction.SubjectArtifactID,
				ReasonKind:           MemoryArtifactInvalidationReasonOther,
				DetailRedacted:       "cascaded from contradiction " + contradictionID,
				IdempotencyKeyPrefix: "contradiction-cascade:" + contradictionID,
			}, maximumMemoryArtifactLineageDeletionTraversal)
		if err != nil {
			return err
		}
		outcome = cascaded
		return repositories.resolveMemoryContradictionWithin(
			ctx, transaction, contradictionID, ContradictionResolvedQuarantined, resolvedBy)
	})
	if err != nil {
		return MemoryArtifactCascadeOutcome{}, err
	}
	return outcome, nil
}
