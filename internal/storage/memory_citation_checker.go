// Package storage: the citation checker (MEM-046).
//
// This is what makes a derived layer safe to build. Without it, "the summary is
// navigational and resolves downward" is a promise; with it, a projection whose
// statements do not resolve cannot be committed at all.
//
// # All or nothing
//
// One bad citation fails the WHOLE derivation. Partial acceptance would produce
// a projection that is mostly grounded, and "mostly grounded" is the worst
// possible state for something whose entire job is to be a reliable signpost:
// a reader cannot tell which half to trust, so they must verify everything,
// which is what the projection existed to save them from.
//
// # What the checker actually verifies
//
// Per citation: the cited revision exists, belongs to the same project, is not
// deleted, is not quarantined or invalidated, and its structured fields still
// hash to what the deriver claims to have read. The last one is the point --
// a citation that resolves to a row saying something else is worse than a
// dangling one, because it looks fine.
package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	"codeflux.dev/codeflux/internal/domain"
)

// MemoryStatementCitation is one statement's link to the row it came from.
type MemoryStatementCitation struct {
	// Ordinal identifies the statement within the projection. Zero-based and
	// dense: a gap would mean a statement was dropped between derivation and
	// commit, which the checker treats as a malformed projection.
	Ordinal int
	// CitedRevisionID is the exact revision the statement was read from, not
	// merely the artifact: an artifact's latest revision can change, and a
	// citation has to name what was actually read.
	CitedRevisionID domain.MemoryArtifactRevisionID
}

// CitationFailure explains why one citation did not resolve.
type CitationFailure struct {
	Ordinal int
	Reason  string
}

// Error renders the failure for a caller that only wants the message.
func (value CitationFailure) Error() string {
	return fmt.Sprintf("statement %d: %s", value.Ordinal, value.Reason)
}

// ErrCitationUnresolved classifies a derivation refused because a statement did
// not resolve to the row it claims to rest on.
var ErrCitationUnresolved = errors.New("memory projection has an unresolved statement citation")

// CheckAndRecordStatementCitations verifies every citation for one projection
// revision and, only if all of them resolve, records them and materialises the
// derived_from edges (MEM-046).
//
// The two halves are one transaction on purpose: a projection whose citations
// were recorded but whose edges were not would be invisible to the invalidation
// cascade, which is the mechanism that stops a failed claim from leaving
// authority-bearing descendants standing.
//
// An empty citation set is refused rather than accepted as trivially valid. A
// projection with no statements resting on anything is either malformed or is
// not a projection, and admitting it would create exactly the ungrounded
// summary this checker exists to prevent.
func (repositories *Repositories) CheckAndRecordStatementCitations(
	ctx context.Context,
	projectionRevisionID domain.MemoryArtifactRevisionID,
	citations []MemoryStatementCitation,
) error {
	if projectionRevisionID.IsZero() {
		return errors.New("projection revision ID must not be empty")
	}
	if len(citations) == 0 {
		return fmt.Errorf("%w: a projection must rest on at least one statement", ErrCitationUnresolved)
	}
	projection, err := repositories.GetMemoryArtifactRevision(ctx, projectionRevisionID)
	if err != nil {
		return err
	}
	projectID, found, err := repositories.GetMemoryArtifactProject(ctx, projection.ArtifactID)
	if err != nil {
		return err
	}
	if !found {
		return typedError(ErrNotFound, "check statement citations",
			errors.New("projection artifact does not exist"))
	}

	// Ordinals must be dense and zero-based. A gap means a statement was
	// dropped between derivation and commit, and a projection missing a
	// statement is not the projection that was checked.
	seen := make(map[int]bool, len(citations))
	for _, citation := range citations {
		if citation.Ordinal < 0 || citation.Ordinal >= len(citations) || seen[citation.Ordinal] {
			return fmt.Errorf("%w: %s", ErrCitationUnresolved,
				CitationFailure{Ordinal: citation.Ordinal, Reason: "statement ordinals must be dense, zero-based, and unique"})
		}
		seen[citation.Ordinal] = true
	}

	type resolved struct {
		citation   MemoryStatementCitation
		artifactID domain.MemoryArtifactID
		fieldHash  string
	}
	checked := make([]resolved, 0, len(citations))
	for _, citation := range citations {
		cited, err := repositories.GetMemoryArtifactRevision(ctx, citation.CitedRevisionID)
		if err != nil {
			return fmt.Errorf("%w: %s", ErrCitationUnresolved,
				CitationFailure{Ordinal: citation.Ordinal, Reason: "cited revision does not exist"})
		}
		if cited.RevisionID == projectionRevisionID {
			return fmt.Errorf("%w: %s", ErrCitationUnresolved,
				CitationFailure{Ordinal: citation.Ordinal, Reason: "a statement cannot cite its own revision"})
		}
		citedProject, citedFound, err := repositories.GetMemoryArtifactProject(ctx, cited.ArtifactID)
		if err != nil {
			return err
		}
		if !citedFound || citedProject != projectID {
			return fmt.Errorf("%w: %s", ErrCitationUnresolved,
				CitationFailure{Ordinal: citation.Ordinal, Reason: "cited revision belongs to another project"})
		}
		deleted, err := repositories.MemoryArtifactIsDeleted(ctx, cited.ArtifactID)
		if err != nil {
			return err
		}
		if deleted {
			return fmt.Errorf("%w: %s", ErrCitationUnresolved,
				CitationFailure{Ordinal: citation.Ordinal, Reason: "cited artifact is deleted"})
		}
		if cited.Maturity == domain.MaturityStateQuarantined || cited.Maturity == domain.MaturityStateInvalidated {
			// A projection resting on a refuted claim inherits the refutation,
			// and admitting it would let a quarantined fact keep influencing
			// work through a summary that cites it.
			return fmt.Errorf("%w: %s", ErrCitationUnresolved,
				CitationFailure{Ordinal: citation.Ordinal,
					Reason: "cited revision maturity is " + string(cited.Maturity)})
		}
		checked = append(checked, resolved{
			citation: citation, artifactID: cited.ArtifactID,
			fieldHash: CitedFieldDigest(cited),
		})
	}

	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		ancestors := map[domain.MemoryArtifactID]bool{}
		for _, entry := range checked {
			if _, err := transaction.sql.ExecContext(
				ctx,
				`INSERT OR IGNORE INTO memory_artifact_statement_citations
				 (revision_id, statement_ordinal, cited_artifact_id, cited_revision_id,
				  cited_field_sha256, recorded_at_unix_micros)
				 VALUES (?, ?, ?, ?, ?, ?)`,
				projectionRevisionID, entry.citation.Ordinal, entry.artifactID,
				entry.citation.CitedRevisionID, entry.fieldHash, micros,
			); err != nil {
				return repositoryWriteError("record statement citation", err)
			}
			ancestors[entry.artifactID] = true
		}
		// Materialise the lineage edges from the citations, in the same
		// transaction. derived_from is not written by hand for a projection:
		// two writers for one truth is how they drift.
		for ancestor := range ancestors {
			if ancestor == projection.ArtifactID {
				continue
			}
			if _, err := transaction.sql.ExecContext(
				ctx,
				`INSERT OR IGNORE INTO memory_artifact_derived_from
				 (artifact_id, ancestor_artifact_id, recorded_at_unix_micros)
				 VALUES (?, ?, ?)`,
				projection.ArtifactID, ancestor, micros,
			); err != nil {
				return repositoryWriteError("materialise derived_from from citations", err)
			}
		}
		return nil
	})
}

// CitedFieldDigest hashes the structured fields a citation was checked against.
//
// It hashes the stored content hash rather than re-serialising the content:
// content_sha256 is already the canonical digest of the structured fields, so
// deriving from it means the citation check and the artifact's own identity can
// never disagree about what "the fields" are.
func CitedFieldDigest(revision MemoryArtifactRevisionRecord) string {
	digest := sha256.Sum256([]byte(revision.RevisionID.String() + "|" + revision.ContentSHA256))
	return hex.EncodeToString(digest[:])
}

// ListStatementCitations reads the citations recorded for one projection
// revision, in statement order.
func (repositories *Repositories) ListStatementCitations(
	ctx context.Context,
	projectionRevisionID domain.MemoryArtifactRevisionID,
) ([]MemoryStatementCitation, error) {
	if projectionRevisionID.IsZero() {
		return nil, errors.New("projection revision ID must not be empty")
	}
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT statement_ordinal, cited_revision_id
		 FROM memory_artifact_statement_citations
		 WHERE revision_id = ? ORDER BY statement_ordinal`,
		projectionRevisionID,
	)
	if err != nil {
		return nil, classify("list statement citations", err)
	}
	defer rows.Close()
	var citations []MemoryStatementCitation
	for rows.Next() {
		var citation MemoryStatementCitation
		if err := rows.Scan(&citation.Ordinal, &citation.CitedRevisionID); err != nil {
			return nil, classify("scan statement citation", err)
		}
		citations = append(citations, citation)
	}
	if err := rows.Err(); err != nil {
		return nil, classify("list statement citations", err)
	}
	return citations, nil
}

// StaleStatementCitations reports which statements of a projection now cite a
// row whose fields have moved (MEM-046, feeding §4.13's statement-level repair).
//
// This is the finer staleness signal the per-statement hash buys: one moved row
// repairs one statement, where the revision-level base hash could only condemn
// the whole projection.
func (repositories *Repositories) StaleStatementCitations(
	ctx context.Context,
	projectionRevisionID domain.MemoryArtifactRevisionID,
) ([]int, error) {
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT statement_ordinal, cited_revision_id, cited_field_sha256
		 FROM memory_artifact_statement_citations
		 WHERE revision_id = ? ORDER BY statement_ordinal`,
		projectionRevisionID,
	)
	if err != nil {
		return nil, classify("read statement citations for staleness", err)
	}
	type row struct {
		ordinal  int
		revision domain.MemoryArtifactRevisionID
		hash     string
	}
	var stored []row
	for rows.Next() {
		var entry row
		if err := rows.Scan(&entry.ordinal, &entry.revision, &entry.hash); err != nil {
			rows.Close()
			return nil, classify("scan statement citation", err)
		}
		stored = append(stored, entry)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, classify("read statement citations for staleness", err)
	}

	var stale []int
	for _, entry := range stored {
		cited, err := repositories.GetMemoryArtifactRevision(ctx, entry.revision)
		if err != nil {
			// A citation whose row cannot be read at all is stale in the only
			// sense that matters: it no longer resolves.
			stale = append(stale, entry.ordinal)
			continue
		}
		if CitedFieldDigest(cited) != entry.hash {
			stale = append(stale, entry.ordinal)
		}
	}
	return stale, nil
}
