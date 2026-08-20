// Package storage: narrowing (MEM-060, §4.13).
//
// The only response to "this memory was wrong here" used to be quarantine,
// which is terminal. But a recipe that works for internal/storage and fails for
// web/frontend is not false -- it is TRUE WITH A MISSING PREDICATE, and
// quarantining it destroys a memory that is correct everywhere it applies.
//
// NARROWING IS SAFER THAN QUARANTINE, and the reason is testable rather than
// rhetorical: a proposed narrowing is replayed against the artifact's own
// history and refused if it would have excluded a case the memory demonstrably
// helped. Quarantine has no equivalent check -- nothing replays a quarantine
// against the runs the memory helped, so a wrong quarantine is silent and a
// wrong narrowing is caught.
package storage

import (
	"context"
	"errors"
	"fmt"

	"codeflux.dev/codeflux/internal/domain"
)

// MemoryRevisionOrigin says what produced a revision.
//
// Distinct from created_from_correction, which the schema's CHECK ties to
// supersedes_revision_id and which therefore means "not revision 1" rather than
// "a person corrected this".
type MemoryRevisionOrigin string

const (
	// MemoryRevisionFromExtraction: minted by the capture path.
	MemoryRevisionFromExtraction MemoryRevisionOrigin = "extraction"
	// MemoryRevisionFromUserCorrection: a person changed what it says.
	MemoryRevisionFromUserCorrection MemoryRevisionOrigin = "user-correction"
	// MemoryRevisionFromNarrowing: the same claim, with a predicate it was
	// missing. Nobody changed what it says; the system learned where it
	// applies.
	MemoryRevisionFromNarrowing MemoryRevisionOrigin = "narrowing"
)

// OrDefault fills an unset origin with extraction.
func (origin MemoryRevisionOrigin) OrDefault() MemoryRevisionOrigin {
	if origin == "" {
		return MemoryRevisionFromExtraction
	}
	return origin
}

// IsValid reports whether the origin is declared.
func (origin MemoryRevisionOrigin) IsValid() bool {
	switch origin {
	case MemoryRevisionFromExtraction, MemoryRevisionFromUserCorrection, MemoryRevisionFromNarrowing:
		return true
	default:
		return false
	}
}

// NarrowMemoryArtifactToRepository confines a memory to one repository.
//
// REPOSITORY-MATCH ONLY, and the limit is not arbitrary. The replay guard needs
// to check a proposed predicate against the episodes where the memory helped,
// and an episode records its repository. It does NOT record the fingerprint
// FIELDS -- task_exact_fingerprint_bindings stores the schema version and the
// hash, and AffectedPaths/Packages/Symbols are never persisted -- so a
// path-scope narrowing has nothing to replay against and cannot be guarded.
// Shipping it unguarded would remove the property that makes narrowing safer
// than quarantine.
func (repositories *Repositories) NarrowMemoryArtifactToRepository(
	ctx context.Context,
	artifactID domain.MemoryArtifactID,
	keepRepositoryID domain.RepositoryID,
	newRevisionID domain.MemoryArtifactRevisionID,
	reasonRedacted string,
) (MemoryArtifactRevisionRecord, error) {
	switch {
	case artifactID.IsZero():
		return MemoryArtifactRevisionRecord{}, errors.New("memory artifact ID must not be empty")
	case keepRepositoryID.IsZero():
		return MemoryArtifactRevisionRecord{}, errors.New("a narrowing names the repository it keeps")
	case newRevisionID.IsZero():
		return MemoryArtifactRevisionRecord{}, errors.New("new revision ID must not be empty")
	case reasonRedacted == "":
		return MemoryArtifactRevisionRecord{}, errors.New("a narrowing must record why it was applied")
	}
	excluded, err := repositories.NarrowingWouldExcludeAHelpedEpisode(ctx, artifactID, keepRepositoryID)
	if err != nil {
		return MemoryArtifactRevisionRecord{}, err
	}
	if excluded != nil {
		return MemoryArtifactRevisionRecord{}, typedError(ErrConstraint, "narrow memory artifact",
			fmt.Errorf("this narrowing would exclude episode %s, where the memory was used", *excluded))
	}
	prior, err := repositories.GetLatestMemoryArtifactRevision(ctx, artifactID)
	if err != nil {
		return MemoryArtifactRevisionRecord{}, err
	}
	// A new revision rather than a maturity walk-back. The lattice has no edge
	// into `candidate` -- authority is monotone by construction -- and a
	// narrowed claim is a different claim about where it applies, so it starts
	// where every new revision starts and re-earns what it had.
	return repositories.createNarrowedRevision(ctx, prior, newRevisionID, keepRepositoryID)
}

// NarrowingWouldExcludeAHelpedEpisode is the replay guard.
//
// Returns the first episode the narrowing would have excluded and where the
// memory was recorded as USED or ADAPTED, or nil when the narrowing is safe.
// Rejections are deliberately not counted: a run that declined the memory is
// not evidence that the memory applied there.
func (repositories *Repositories) NarrowingWouldExcludeAHelpedEpisode(
	ctx context.Context,
	artifactID domain.MemoryArtifactID,
	keepRepositoryID domain.RepositoryID,
) (*domain.EpisodeID, error) {
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT DISTINCT episodes.id
		 FROM episode_memory_influence_events AS events
		 JOIN memory_retrieval_candidates AS candidates ON candidates.id = events.candidate_id
		 JOIN memory_artifact_revisions AS revisions ON revisions.id = candidates.revision_id
		 JOIN episodes ON episodes.id = events.episode_id
		 WHERE revisions.artifact_id = ?
		   AND events.action IN ('used', 'adapted')
		   AND episodes.repository_id != ?
		 ORDER BY episodes.id
		 LIMIT 1`,
		artifactID, keepRepositoryID,
	)
	if err != nil {
		return nil, classify("replay narrowing against helped episodes", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, classify("replay narrowing against helped episodes", rows.Err())
	}
	var episodeID domain.EpisodeID
	if err := rows.Scan(&episodeID); err != nil {
		return nil, classify("scan helped episode", err)
	}
	return &episodeID, nil
}

// createNarrowedRevision writes the successor: same content, new revision,
// origin `narrowing`, plus the predicate that says where it now applies.
//
// The predicate is attached to the NEW revision rather than the prior one,
// because applicability predicates are revision-scoped: attaching it to the
// prior revision would narrow a revision whose maturity was earned without it.
func (repositories *Repositories) createNarrowedRevision(
	ctx context.Context,
	prior MemoryArtifactRevisionRecord,
	newRevisionID domain.MemoryArtifactRevisionID,
	keepRepositoryID domain.RepositoryID,
) (MemoryArtifactRevisionRecord, error) {
	contentJSON, contentSHA256, err := canonicalMemoryArtifactContent(prior.Content)
	if err != nil {
		return MemoryArtifactRevisionRecord{}, err
	}
	_, binding, err := memoryArtifactContentBinding(prior.Content)
	if err != nil {
		return MemoryArtifactRevisionRecord{}, err
	}
	now, micros := repositories.timestamp()
	var record MemoryArtifactRevisionRecord
	err = repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		if err := insertMemoryArtifactRevision(ctx, transaction, memoryArtifactRevisionInsert{
			RevisionID: newRevisionID, ArtifactID: prior.ArtifactID,
			RevisionNumber: prior.RevisionNumber + 1, Kind: prior.Kind,
			ScopeRepositoryID:   prior.ScopeRepositoryID,
			ContentRepositoryID: prior.ContentRepositoryID,
			ContentJSON:         contentJSON, ContentSHA256: contentSHA256,
			Binding: binding, SupersedesRevisionID: &prior.RevisionID,
			// The boolean still says "not revision 1", which is what the CHECK
			// requires; the ORIGIN says a narrowing produced it, so the
			// inspector does not report a person's correction that never
			// happened.
			CreatedFromCorrection: true,
			Origin:                MemoryRevisionFromNarrowing,
			IdempotencyKey:        "narrow:" + newRevisionID.String(),
			CreatedAtMicros:       micros,
		}); err != nil {
			return err
		}
		supersedes := prior.RevisionID
		record = MemoryArtifactRevisionRecord{
			ArtifactID: prior.ArtifactID, RevisionID: newRevisionID,
			RevisionNumber: prior.RevisionNumber + 1, Kind: prior.Kind,
			ScopeRepositoryID:   prior.ScopeRepositoryID,
			ContentRepositoryID: prior.ContentRepositoryID,
			Content:             prior.Content, ContentSHA256: contentSHA256,
			Binding:              memoryRevisionBindingFromDomain(binding),
			Maturity:             domain.MaturityStateCandidate,
			SupersedesRevisionID: &supersedes, CreatedFromCorrection: true,
			IdempotencyKey: "narrow:" + newRevisionID.String(), CreatedAt: now,
		}
		return nil
	})
	if err != nil {
		return MemoryArtifactRevisionRecord{}, err
	}
	if _, err := repositories.CreateMemoryArtifactApplicabilityPredicate(ctx,
		CreateMemoryArtifactApplicabilityPredicate{
			RevisionID: newRevisionID, FingerprintSchemaVersion: 1,
			PredicateKind:  ApplicabilityPredicateRepositoryMatch,
			Predicate:      map[string]string{"repository": keepRepositoryID.String()},
			RequiredFields: []string{"repository"},
			// Reject rather than skip: a narrowed memory whose predicate cannot
			// be evaluated must not apply. Skipping would make the narrowing
			// vanish for exactly the tasks whose shape nobody recorded.
			UnknownFieldBehavior: ApplicabilityUnknownFieldReject,
		}); err != nil {
		return MemoryArtifactRevisionRecord{}, err
	}
	return record, nil
}

// MemoryRevisionOriginFor reads what produced one revision.
//
// A separate read rather than a field on the revision record: every existing
// caller of that record has been compiled against its shape, and origin is
// needed by two places -- the inspector and this file -- rather than by
// everything that reads a revision.
func (repositories *Repositories) MemoryRevisionOriginFor(
	ctx context.Context,
	revisionID domain.MemoryArtifactRevisionID,
) (MemoryRevisionOrigin, error) {
	if revisionID.IsZero() {
		return "", errors.New("memory artifact revision ID must not be empty")
	}
	var origin string
	if err := repositories.database.sql.QueryRowContext(
		ctx,
		`SELECT revision_origin FROM memory_artifact_revisions WHERE id = ?`,
		revisionID,
	).Scan(&origin); err != nil {
		return "", classify("read memory revision origin", err)
	}
	return MemoryRevisionOrigin(origin), nil
}
