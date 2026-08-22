package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Mutation kinds a planning frontier revision origin may declare
// (PIPE-139dq). These are the exact ways a frontier revision may be
// authored: the trusted seed constructor, an accepted phase turn, a trusted
// requirement-screening mutation, a sealed independent review, a trusted
// verification-oracle promotion, or a deterministic final-plan compilation.
const (
	PlanningFrontierMutationSeed                  = "seed"
	PlanningFrontierMutationPhaseAcceptance       = "phase-acceptance"
	PlanningFrontierMutationTrustedScreening      = "trusted-screening"
	PlanningFrontierMutationReviewSeal            = "review-seal"
	PlanningFrontierMutationVerificationPromotion = "verification-promotion"
	PlanningFrontierMutationCompilation           = "compilation"
)

// Actor authority classes a planning frontier revision origin may declare.
// These mirror internal/planning's AuthorityClass vocabulary exactly so the
// two never drift into incompatible enums for the same concept.
const (
	PlanningOriginAuthorityUser          = "user"
	PlanningOriginAuthorityRepository    = "repository"
	PlanningOriginAuthorityCoordinator   = "coordinator"
	PlanningOriginAuthorityModelProposal = "model-proposal"
)

// PlanningFrontierRevisionOrigin is the immutable typed provenance of one
// adaptive planning frontier revision: what kind of mutation produced it,
// which actor/authority performed it, and the exact source turn, review, or
// evidence identity behind it (PIPE-139dq).
type PlanningFrontierRevisionOrigin struct {
	GraphID                string
	Revision               uint64
	MutationKind           string
	ActorIdentifier        string
	ActorAuthority         string
	SourceTurnID           string
	SourceReviewID         string
	SourceEvidenceRedacted string
	RecordedAt             time.Time
}

// RecordPlanningFrontierRevisionOrigin declares one immutable typed origin
// for an already-persisted frontier revision.
type RecordPlanningFrontierRevisionOrigin struct {
	GraphID                string
	Revision               uint64
	MutationKind           string
	ActorIdentifier        string
	ActorAuthority         string
	SourceTurnID           string
	SourceReviewID         string
	SourceEvidenceRedacted string
}

func validPlanningFrontierMutationKind(kind string) bool {
	switch kind {
	case PlanningFrontierMutationSeed, PlanningFrontierMutationPhaseAcceptance,
		PlanningFrontierMutationTrustedScreening, PlanningFrontierMutationReviewSeal,
		PlanningFrontierMutationVerificationPromotion, PlanningFrontierMutationCompilation:
		return true
	}
	return false
}

func validPlanningOriginActorAuthority(authority string) bool {
	switch authority {
	case PlanningOriginAuthorityUser, PlanningOriginAuthorityRepository,
		PlanningOriginAuthorityCoordinator, PlanningOriginAuthorityModelProposal:
		return true
	}
	return false
}

func validatePlanningFrontierRevisionOrigin(input RecordPlanningFrontierRevisionOrigin) error {
	if strings.TrimSpace(input.GraphID) == "" || len(input.GraphID) > 255 {
		return errors.New("planning frontier revision origin graph ID is invalid")
	}
	if input.Revision < 1 {
		return errors.New("planning frontier revision origin revision must be at least 1")
	}
	if !validPlanningFrontierMutationKind(input.MutationKind) {
		return fmt.Errorf("planning frontier revision origin mutation kind %q is not declared", input.MutationKind)
	}
	if strings.TrimSpace(input.ActorIdentifier) == "" || len(input.ActorIdentifier) > 255 {
		return errors.New("planning frontier revision origin actor identifier is invalid")
	}
	if !validPlanningOriginActorAuthority(input.ActorAuthority) {
		return fmt.Errorf("planning frontier revision origin actor authority %q is not declared", input.ActorAuthority)
	}
	// The mutation-shape trigger is the authority for what each kind
	// requires; this mirrors it so a caller gets a typed Go error instead of
	// a bare SQLite constraint failure on the common misuse.
	switch input.MutationKind {
	case PlanningFrontierMutationSeed:
		if input.SourceTurnID != "" || input.SourceReviewID != "" || input.SourceEvidenceRedacted == "" {
			return errors.New("a seed origin cites no prior turn or review and must carry its evidence")
		}
	case PlanningFrontierMutationPhaseAcceptance:
		if input.SourceTurnID == "" {
			return errors.New("a phase-acceptance origin must name the exact accepted turn")
		}
	case PlanningFrontierMutationTrustedScreening:
		if input.SourceTurnID != "" || input.SourceEvidenceRedacted == "" {
			return errors.New("a trusted-screening origin cites no model turn and must carry its evidence")
		}
	case PlanningFrontierMutationReviewSeal:
		if input.SourceReviewID == "" || input.SourceTurnID == "" {
			return errors.New("a review-seal origin must name both the review and the turn it reviewed")
		}
	case PlanningFrontierMutationVerificationPromotion:
		if input.SourceEvidenceRedacted == "" {
			return errors.New("a verification-promotion origin must carry its evidence identity")
		}
	case PlanningFrontierMutationCompilation:
		if input.SourceReviewID == "" {
			return errors.New("a compilation origin must name the exact clearing review")
		}
	}
	return nil
}

func nullablePlanningOriginText(value string) any {
	if value == "" {
		return nil
	}
	return value
}

// recordPlanningFrontierRevisionOriginTx inserts one origin row inside an
// already-open transaction. It is exported at the package level (not the Go
// export boundary) so the same-package function that persists a frontier
// revision can call it in the SAME transaction, giving "the origin and the
// frontier revision commit atomically or neither does" for free. Until that
// call site is wired in, RecordPlanningFrontierRevisionOrigin below is the
// only caller, and it commits an origin row in isolation from whatever
// process persisted the revision it names.
func recordPlanningFrontierRevisionOriginTx(
	ctx context.Context,
	transaction *Transaction,
	input RecordPlanningFrontierRevisionOrigin,
	micros int64,
) error {
	if err := validatePlanningFrontierRevisionOrigin(input); err != nil {
		return err
	}
	if _, err := transaction.sql.ExecContext(ctx,
		`INSERT INTO planning_frontier_revision_origins (
			graph_id, revision, mutation_kind, actor_identifier, actor_authority,
			source_turn_id, source_review_id, source_evidence_redacted,
			recorded_at_unix_micros
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		input.GraphID, input.Revision, input.MutationKind, input.ActorIdentifier,
		input.ActorAuthority, nullablePlanningOriginText(input.SourceTurnID),
		nullablePlanningOriginText(input.SourceReviewID),
		nullablePlanningOriginText(input.SourceEvidenceRedacted), micros,
	); err != nil {
		return repositoryWriteError("record planning frontier revision origin", err)
	}
	return nil
}

// RecordPlanningFrontierRevisionOrigin persists one immutable typed origin
// for an already-persisted frontier revision, in its own transaction.
//
// This does NOT make the origin write atomic with whatever process
// persisted the frontier revision itself -- that requires calling
// recordPlanningFrontierRevisionOriginTx from inside the SAME transaction
// that inserts the planning_frontier_revisions row, which lives in
// internal/storage/planning_graph_repository.go. That file is out of scope
// for this change; wiring one call to recordPlanningFrontierRevisionOriginTx
// into each of its revision-minting transactions (seed construction, phase
// acceptance, trusted screening, review sealing, verification promotion,
// and compilation) is the integration this type exists to receive.
func (repositories *Repositories) RecordPlanningFrontierRevisionOrigin(
	ctx context.Context,
	input RecordPlanningFrontierRevisionOrigin,
) error {
	if err := validatePlanningFrontierRevisionOrigin(input); err != nil {
		return err
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		return recordPlanningFrontierRevisionOriginTx(ctx, transaction, input, micros)
	})
}

// PlanningFrontierRevisionOrigin returns the recorded origin for one
// frontier revision. A revision with no matching row -- one minted before
// this table existed, or one whose minting call site has not yet been wired
// to record into it -- returns (zero value, false, nil): no error, and
// specifically no attempt to infer an origin by diffing the revision's own
// graph JSON against its predecessor. That is the entire point of this
// function: a revision with no recorded origin reads as unrecorded, never
// as a guess.
func (repositories *Repositories) PlanningFrontierRevisionOrigin(
	ctx context.Context,
	graphID string,
	revision uint64,
) (PlanningFrontierRevisionOrigin, bool, error) {
	if strings.TrimSpace(graphID) == "" || revision < 1 {
		return PlanningFrontierRevisionOrigin{}, false, errors.New("planning frontier revision origin lookup requires a graph ID and revision")
	}
	row := repositories.database.sql.QueryRowContext(ctx,
		`SELECT mutation_kind, actor_identifier, actor_authority, source_turn_id,
		        source_review_id, source_evidence_redacted, recorded_at_unix_micros
		 FROM planning_frontier_revision_origins WHERE graph_id = ? AND revision = ?`,
		graphID, revision)
	var origin PlanningFrontierRevisionOrigin
	var sourceTurn, sourceReview, sourceEvidence sql.NullString
	var micros int64
	err := row.Scan(&origin.MutationKind, &origin.ActorIdentifier, &origin.ActorAuthority,
		&sourceTurn, &sourceReview, &sourceEvidence, &micros)
	if errors.Is(err, sql.ErrNoRows) {
		return PlanningFrontierRevisionOrigin{}, false, nil
	}
	if err != nil {
		return PlanningFrontierRevisionOrigin{}, false, classify("get planning frontier revision origin", err)
	}
	origin.GraphID, origin.Revision = graphID, revision
	origin.SourceTurnID, origin.SourceReviewID, origin.SourceEvidenceRedacted =
		sourceTurn.String, sourceReview.String, sourceEvidence.String
	origin.RecordedAt = repositoryTime(micros)
	return origin, true, nil
}
