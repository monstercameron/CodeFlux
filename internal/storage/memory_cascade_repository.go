// Package storage: transitive invalidation cascade for memory artifacts
// (M21-G04, "changed support invalidates dependent facts and vectors
// transitively"). Single-artifact invalidation lives in
// memory_maturity_repository.go; this file walks the derived_from closure
// so a failed claim cannot leave authority-bearing descendants standing.
//
// docs/plan.md §31 "Descendant Contamination" fixes the semantics:
//
//	depends_on(artifact)    = semantic dependency on the failed claim
//	influenced_by(artifact) = contextual exposure without a mechanical dependency
//
// "Direct semantic dependents are quarantined automatically. Contextually
// influenced descendants are flagged, excluded from independent
// confirmation, and required to verify their own claims, but are not
// automatically invalidated." The same section caps automatic bulk action:
// past five percent of active artifacts, "permanent bulk invalidation
// requires assurance-owner review".
package storage

import (
	"context"
	"errors"
	"fmt"

	"codeflux.dev/codeflux/internal/domain"
)

// memoryArtifactCascadeReviewThresholdPercent is §31's five-percent bound.
// Reaching it does not stop the quarantine — quarantine and assurance
// downgrade "still occur" — it records that permanent bulk invalidation
// needs an assurance owner to review before going further.
const memoryArtifactCascadeReviewThresholdPercent = 5

// CascadeMemoryArtifactInvalidation requests the transitive quarantine of
// every derived_from descendant of an artifact whose support just changed.
type CascadeMemoryArtifactInvalidation struct {
	ProjectID            domain.ProjectID
	OriginArtifactID     domain.MemoryArtifactID
	ReasonKind           MemoryArtifactInvalidationReasonKind
	DetailRedacted       string
	IdempotencyKeyPrefix string
}

// MemoryArtifactCascadeOutcome reports what the cascade actually did.
// FlaggedInfluenced is deliberately separate from QuarantinedRevisions:
// contextual exposure is recorded, never auto-invalidated.
type MemoryArtifactCascadeOutcome struct {
	QuarantinedRevisions         []domain.MemoryArtifactRevisionID
	QuarantinedArtifacts         []domain.MemoryArtifactID
	AlreadyTerminal              []domain.MemoryArtifactID
	FlaggedInfluenced            []domain.MemoryArtifactID
	ActiveArtifactCount          int
	RequiresAssuranceOwnerReview bool
}

// CascadeMemoryArtifactInvalidationTransitively quarantines every
// transitive derived_from descendant of OriginArtifactID that can still
// reach authority, and reports (without touching) the influenced_by
// descendants of the affected set.
//
// The origin artifact itself is not transitioned here; callers invalidate
// it through TransitionMemoryArtifactMaturity and then cascade, so the
// origin's own reason and evidence stay under the caller's control.
//
// Traversal reuses memoryArtifactDerivedFromDescendantsCTE and the same
// bound as deletion, so a runaway lineage fails loudly with
// ErrMemoryArtifactLineageTooLarge rather than silently truncating.
func (repositories *Repositories) CascadeMemoryArtifactInvalidationTransitively(
	ctx context.Context,
	input CascadeMemoryArtifactInvalidation,
) (MemoryArtifactCascadeOutcome, error) {
	return repositories.cascadeMemoryArtifactInvalidationBounded(
		ctx, input, maximumMemoryArtifactLineageDeletionTraversal,
	)
}

// cascadeMemoryArtifactInvalidationBounded is the cascade with an explicit
// cap so tests can exercise the exceeded-bound path without building
// thousands of artifacts.
func (repositories *Repositories) cascadeMemoryArtifactInvalidationBounded(
	ctx context.Context,
	input CascadeMemoryArtifactInvalidation,
	bound int,
) (MemoryArtifactCascadeOutcome, error) {
	var outcome MemoryArtifactCascadeOutcome
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		cascaded, err := repositories.cascadeMemoryArtifactInvalidationWithin(ctx, transaction, input, bound)
		if err != nil {
			return err
		}
		outcome = cascaded
		return nil
	})
	if err != nil {
		return MemoryArtifactCascadeOutcome{}, err
	}
	return outcome, nil
}

// cascadeMemoryArtifactInvalidationWithin is the cascade INSIDE a caller's
// transaction (MEM-057).
//
// Every quarantine the walk performs commits with every other one or none does.
// The alternative -- one transaction per descendant, which is what this was --
// leaves a partial cascade on any mid-walk failure, and a partial cascade is
// authority-bearing descendants of a refuted claim still standing.
func (repositories *Repositories) cascadeMemoryArtifactInvalidationWithin(
	ctx context.Context,
	transaction *Transaction,
	input CascadeMemoryArtifactInvalidation,
	bound int,
) (MemoryArtifactCascadeOutcome, error) {
	if input.ProjectID.IsZero() {
		return MemoryArtifactCascadeOutcome{}, errors.New("project ID must not be empty")
	}
	if input.OriginArtifactID.IsZero() {
		return MemoryArtifactCascadeOutcome{}, errors.New("origin memory artifact ID must not be empty")
	}
	if !isValidMemoryArtifactInvalidationReason(input.ReasonKind) {
		return MemoryArtifactCascadeOutcome{}, errors.New("memory artifact invalidation reason kind is not declared")
	}
	// Both fields are optional: an empty detail takes the derived default
	// below, and an empty prefix takes the "cascade:" default. Only a
	// supplied value is bounds-checked.
	if input.DetailRedacted != "" {
		if err := validateBounded("memory artifact cascade detail", input.DetailRedacted, 8192); err != nil {
			return MemoryArtifactCascadeOutcome{}, err
		}
	}
	if input.IdempotencyKeyPrefix != "" {
		if err := validateBounded("memory artifact cascade idempotency key prefix", input.IdempotencyKeyPrefix, 200); err != nil {
			return MemoryArtifactCascadeOutcome{}, err
		}
	}

	descendants, err := loadMemoryArtifactDerivedFromDescendants(
		ctx, transaction.sql, input.OriginArtifactID, bound,
	)
	if err != nil {
		return MemoryArtifactCascadeOutcome{}, err
	}

	outcome := MemoryArtifactCascadeOutcome{}
	outcome.ActiveArtifactCount, err = countActiveMemoryArtifacts(ctx, transaction.sql, input.ProjectID)
	if err != nil {
		return MemoryArtifactCascadeOutcome{}, err
	}

	affected := make([]domain.MemoryArtifactID, 0, len(descendants)+1)
	affected = append(affected, input.OriginArtifactID)

	for _, descendant := range descendants {
		if descendant == input.OriginArtifactID {
			continue
		}
		affected = append(affected, descendant)

		deleted, err := memoryArtifactIsDeletedWithin(ctx, transaction.sql, descendant)
		if err != nil {
			return MemoryArtifactCascadeOutcome{}, err
		}
		if deleted {
			continue
		}

		revision, err := latestMemoryArtifactRevisionWithin(ctx, transaction.sql, descendant)
		if err != nil {
			return MemoryArtifactCascadeOutcome{}, err
		}
		if !revision.Maturity.CanReachAuthority() {
			// Already quarantined, invalidated, or retired. §31 makes
			// quarantine terminal, so re-transitioning would be both
			// invalid and misleading.
			outcome.AlreadyTerminal = append(outcome.AlreadyTerminal, descendant)
			continue
		}

		// MEM-049: derived_from is a LIFETIME UNION, not a live dependency set.
		//
		// The edge table is insert-only (migrations/000025:371-382) and keyed
		// artifact-to-artifact, so an artifact's edges accumulate every ancestor
		// any revision of it ever cited. Revision 1 citing {A, B} and revision 2
		// citing {A, C} leaves derived_from = {A, B, C} permanently, and
		// quarantining this descendant when B fails would be a false positive
		// propagating transitively.
		//
		// So the edge decides EXPOSURE and the current citations decide
		// DEPENDENCY, which is precisely §31's existing distinction: "Direct
		// semantic dependents are quarantined automatically. Contextually
		// influenced descendants are flagged, excluded from independent
		// confirmation, and required to verify their own claims, but are not
		// automatically invalidated."
		dependsNow, err := repositories.currentRevisionStillCitesWithin(ctx, transaction.sql, revision.RevisionID, input.OriginArtifactID)
		if err != nil {
			return MemoryArtifactCascadeOutcome{}, err
		}
		if !dependsNow {
			outcome.FlaggedInfluenced = append(outcome.FlaggedInfluenced, descendant)
			continue
		}

		detail := input.DetailRedacted
		if detail == "" {
			detail = fmt.Sprintf(
				"Quarantined by transitive derived_from cascade from origin artifact %s.",
				input.OriginArtifactID,
			)
		}
		if _, err := repositories.transitionMemoryArtifactMaturityWithin(ctx, transaction, TransitionMemoryArtifactMaturity{
			RevisionID:     revision.RevisionID,
			From:           revision.Maturity,
			To:             domain.MaturityStateQuarantined,
			ReasonKind:     input.ReasonKind,
			DetailRedacted: detail,
			IdempotencyKey: cascadeIdempotencyKey(input.IdempotencyKeyPrefix, descendant),
		}); err != nil {
			return MemoryArtifactCascadeOutcome{}, err
		}
		outcome.QuarantinedRevisions = append(outcome.QuarantinedRevisions, revision.RevisionID)
		outcome.QuarantinedArtifacts = append(outcome.QuarantinedArtifacts, descendant)
	}

	// APPENDED, not assigned. The loop above may already have flagged
	// descendants whose current revision no longer cites the origin (MEM-049),
	// and overwriting the slice here would silently discard exactly the
	// distinction that pass exists to draw.
	influenced, err := listMemoryArtifactInfluencedDependents(
		ctx, transaction.sql, affected,
	)
	if err != nil {
		return MemoryArtifactCascadeOutcome{}, err
	}
	// Deduplicated: an artifact can reach the origin through a stale
	// derived_from edge AND an influenced_by edge, and reporting it twice would
	// make the flagged count wrong for anything that reads it.
	alreadyFlagged := make(map[domain.MemoryArtifactID]bool, len(outcome.FlaggedInfluenced))
	for _, id := range outcome.FlaggedInfluenced {
		alreadyFlagged[id] = true
	}
	for _, id := range influenced {
		if !alreadyFlagged[id] {
			outcome.FlaggedInfluenced = append(outcome.FlaggedInfluenced, id)
			alreadyFlagged[id] = true
		}
	}

	outcome.RequiresAssuranceOwnerReview = cascadeExceedsReviewThreshold(
		len(outcome.QuarantinedArtifacts), outcome.ActiveArtifactCount,
	)
	return outcome, nil
}

// cascadeExceedsReviewThreshold reports §31's five-percent bulk bound.
func cascadeExceedsReviewThreshold(quarantined int, active int) bool {
	if quarantined == 0 || active <= 0 {
		return false
	}
	return quarantined*100 > active*memoryArtifactCascadeReviewThresholdPercent
}

// cascadeIdempotencyKey derives a per-descendant key so a retried cascade
// re-uses each descendant's original transition instead of failing.
func cascadeIdempotencyKey(prefix string, descendant domain.MemoryArtifactID) string {
	if prefix == "" {
		return "cascade:" + descendant.String()
	}
	return prefix + ":" + descendant.String()
}

// loadMemoryArtifactDerivedFromDescendants returns the bounded transitive
// derived_from closure of target, including target itself.
func loadMemoryArtifactDerivedFromDescendants(
	ctx context.Context,
	queries memoryLineageQueryer,
	target domain.MemoryArtifactID,
	bound int,
) ([]domain.MemoryArtifactID, error) {
	rows, err := queries.QueryContext(
		ctx,
		memoryArtifactDerivedFromDescendantsCTE+` SELECT id FROM descendants LIMIT ?`,
		target, bound+1,
	)
	if err != nil {
		return nil, classify("load memory artifact cascade descendants", err)
	}
	var descendants []domain.MemoryArtifactID
	for rows.Next() {
		var id domain.MemoryArtifactID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, classify("scan memory artifact cascade descendants", err)
		}
		descendants = append(descendants, id)
	}
	rowsErr := rows.Err()
	closeErr := rows.Close()
	if rowsErr != nil {
		return nil, classify("load memory artifact cascade descendants", rowsErr)
	}
	if closeErr != nil {
		return nil, classify("load memory artifact cascade descendants", closeErr)
	}
	if len(descendants) > bound {
		return nil, fmt.Errorf(
			"%w: origin %s's derived_from descendant closure reaches at least %d artifacts (bound %d)",
			ErrMemoryArtifactLineageTooLarge, target, len(descendants), bound,
		)
	}
	return descendants, nil
}

// countActiveMemoryArtifacts counts non-deleted artifacts in one project,
// the denominator for §31's five-percent bulk-invalidation bound.
func countActiveMemoryArtifacts(
	ctx context.Context,
	queries memoryLineageQueryer,
	projectID domain.ProjectID,
) (int, error) {
	rows, err := queries.QueryContext(
		ctx,
		`SELECT COUNT(*) FROM memory_artifacts WHERE project_id = ? AND deleted_at_unix_micros IS NULL`,
		projectID,
	)
	if err != nil {
		return 0, classify("count active memory artifacts", err)
	}
	defer rows.Close()
	count := 0
	if rows.Next() {
		if err := rows.Scan(&count); err != nil {
			return 0, classify("scan active memory artifact count", err)
		}
	}
	if err := rows.Err(); err != nil {
		return 0, classify("count active memory artifacts", err)
	}
	return count, nil
}

// listMemoryArtifactInfluencedDependents returns artifacts contextually
// exposed to any affected artifact. Per §31 these are flagged and excluded
// from independent confirmation; they are never auto-invalidated here.
func listMemoryArtifactInfluencedDependents(
	ctx context.Context,
	queries memoryLineageQueryer,
	affected []domain.MemoryArtifactID,
) ([]domain.MemoryArtifactID, error) {
	seen := map[domain.MemoryArtifactID]bool{}
	for _, ancestor := range affected {
		seen[ancestor] = true
	}
	var flagged []domain.MemoryArtifactID
	for _, ancestor := range affected {
		rows, err := queries.QueryContext(
			ctx,
			`SELECT artifact_id FROM memory_artifact_influenced_by WHERE ancestor_artifact_id = ?`,
			ancestor,
		)
		if err != nil {
			return nil, classify("list influenced memory artifact dependents", err)
		}
		for rows.Next() {
			var id domain.MemoryArtifactID
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, classify("scan influenced memory artifact dependents", err)
			}
			if !seen[id] {
				seen[id] = true
				flagged = append(flagged, id)
			}
		}
		rowsErr := rows.Err()
		closeErr := rows.Close()
		if rowsErr != nil {
			return nil, classify("list influenced memory artifact dependents", rowsErr)
		}
		if closeErr != nil {
			return nil, classify("list influenced memory artifact dependents", closeErr)
		}
	}
	return flagged, nil
}

// currentRevisionStillCitesWithin is the same read against a caller's
// transaction, so the cascade's decisions and its writes see one snapshot.
func (repositories *Repositories) currentRevisionStillCitesWithin(
	ctx context.Context,
	queries queryRower,
	revisionID domain.MemoryArtifactRevisionID,
	ancestorID domain.MemoryArtifactID,
) (bool, error) {
	var total, matching int
	if err := queries.QueryRowContext(
		ctx,
		`SELECT COUNT(*), COALESCE(SUM(CASE WHEN cited_artifact_id = ? THEN 1 ELSE 0 END), 0)
		 FROM memory_artifact_statement_citations WHERE revision_id = ?`,
		ancestorID, revisionID,
	).Scan(&total, &matching); err != nil {
		return false, classify("check current citation dependency", err)
	}
	if total == 0 {
		return true, nil
	}
	return matching > 0, nil
}

// memoryArtifactIsDeletedWithin and latestMemoryArtifactRevisionWithin are the
// transaction-scoped forms of the two reads the cascade walk performs.
//
// Inside the transaction rather than through the repository methods, because a
// cascade that DECIDES from one snapshot and WRITES into another can quarantine
// an artifact a concurrent curator just deleted -- and the decision would look
// correct in the log.
func memoryArtifactIsDeletedWithin(
	ctx context.Context,
	queries queryRower,
	artifactID domain.MemoryArtifactID,
) (bool, error) {
	var deletedAt *int64
	if err := queries.QueryRowContext(
		ctx,
		`SELECT deleted_at_unix_micros FROM memory_artifacts WHERE id = ?`,
		artifactID,
	).Scan(&deletedAt); err != nil {
		return false, classify("check memory artifact deletion", err)
	}
	return deletedAt != nil, nil
}

func latestMemoryArtifactRevisionWithin(
	ctx context.Context,
	queries queryRower,
	artifactID domain.MemoryArtifactID,
) (MemoryArtifactRevisionRecord, error) {
	return scanMemoryArtifactRevision(
		queries.QueryRowContext(
			ctx,
			memoryArtifactRevisionSelect+` WHERE artifact_id = ? ORDER BY revision_number DESC LIMIT 1`,
			artifactID,
		),
		"scan latest memory artifact revision",
	)
}
