// Package storage: read path for atom-documentation embeddings (PIPE-048a).
//
// RecordAtomDocumentationEmbedding (atom_documentation_repository.go,
// M21-105) writes one vector row bound to an exact documentation revision
// and embedding configuration; nothing in this package previously read one
// back with staleness in mind. TestGateEvidenceG06_ActiveAtomVectorIsTraceableToAllFiveFacts
// documents a real, deliberate gap: invalidating a documentation revision
// does not cascade to the embeddings recorded from it, so an embedding row
// can sit `valid = 1` in storage while the revision it describes has since
// been superseded or withdrawn. That is the correct write-side behavior --
// M21-135 requires the vector retained as historical lineage rather than
// rewritten or deleted -- but it means every *reader* must apply the
// staleness check itself, or risk serving a vector nobody meant to keep
// active. GetActiveAtomDocumentationEmbedding is that one read path, so the
// check is enforced once rather than by every caller remembering it.
package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"codeflux.dev/codeflux/internal/atomdoc"
)

// GetActiveAtomDocumentationEmbedding returns the one servable vector for an
// exact (documentation revision, embedding configuration) pair.
//
// "Servable" is refused, not merely flagged, along every axis docs/plan.md
// §7 binds a derived vector to:
//
//   - the exact documentation revision: only a row recorded against
//     revisionID is ever considered, and only when that revision is still
//     `admitted` -- an invalidated revision refuses to serve any embedding
//     bound to it, even though the embedding row itself is left untouched;
//   - the contract hash and repository revision the revision row carries:
//     both are immutable on that row (atom_documentation_revisions_immutable_content),
//     so tracing through revisionID always reaches the exact values the
//     vector was produced under, never a value that could have drifted;
//   - the embedding configuration: embeddingSpaceID is matched exactly, so a
//     superseded embedding model, dimensions, normalization rule, or
//     embedding-input schema version can never be silently substituted for
//     the configuration the caller actually asked for -- there is no
//     "nearest" or "latest" fallback here.
//
// A caller that reads only through this function can never be served a
// vector recorded under a stale documentation revision or a stale embedding
// configuration; it always gets that vector or a typed ErrNotFound refusal.
func (repositories *Repositories) GetActiveAtomDocumentationEmbedding(
	ctx context.Context,
	revisionID atomdoc.DocumentationRevisionID,
	embeddingSpaceID string,
) (AtomDocumentationEmbedding, error) {
	const operation = "get active atom documentation embedding"
	if revisionID.IsZero() {
		return AtomDocumentationEmbedding{}, errors.New("atom documentation embedding revision ID must not be empty")
	}
	if embeddingSpaceID == "" {
		return AtomDocumentationEmbedding{}, errors.New("atom documentation embedding space ID must not be empty")
	}

	revision, err := repositories.GetAtomDocumentationRevision(ctx, revisionID)
	if err != nil {
		return AtomDocumentationEmbedding{}, err
	}
	if revision.ValidationStatus != AtomDocumentationValidationStatusAdmitted {
		return AtomDocumentationEmbedding{}, typedError(ErrNotFound, operation, fmt.Errorf(
			"documentation revision %s is %s, not admitted: a vector bound to a non-admitted revision is never served",
			revisionID, revision.ValidationStatus,
		))
	}

	var (
		idRaw, revisionIDRaw, spaceIDRaw, sourceHash string
		vector                                       []byte
		valid                                        bool
		createdMicros                                int64
		invalidatedMicros                            sql.NullInt64
	)
	err = repositories.database.sql.QueryRowContext(
		ctx,
		`SELECT id, revision_id, embedding_space_id, source_content_sha256, vector, valid,
		        created_at_unix_micros, invalidated_at_unix_micros
		 FROM atom_documentation_embeddings WHERE revision_id = ? AND embedding_space_id = ?`,
		revisionID.String(), embeddingSpaceID,
	).Scan(&idRaw, &revisionIDRaw, &spaceIDRaw, &sourceHash, &vector, &valid, &createdMicros, &invalidatedMicros)
	if errors.Is(err, sql.ErrNoRows) {
		return AtomDocumentationEmbedding{}, typedError(ErrNotFound, operation,
			errors.New("no embedding recorded for this documentation revision and embedding configuration"))
	}
	if err != nil {
		return AtomDocumentationEmbedding{}, classify(operation, err)
	}
	if !valid {
		return AtomDocumentationEmbedding{}, typedError(ErrNotFound, operation,
			errors.New("embedding has been explicitly invalidated and must not be served"))
	}

	parsedRevisionID, err := atomdoc.ParseDocumentationRevisionID(revisionIDRaw)
	if err != nil {
		return AtomDocumentationEmbedding{}, typedError(ErrCorrupt, operation, err)
	}
	embedding := AtomDocumentationEmbedding{
		ID: idRaw, RevisionID: parsedRevisionID, EmbeddingSpaceID: spaceIDRaw,
		SourceContentSHA256: sourceHash, Vector: vector, Valid: valid,
		CreatedAt: repositoryTime(createdMicros),
	}
	if invalidatedMicros.Valid {
		at := repositoryTime(invalidatedMicros.Int64)
		embedding.InvalidatedAt = &at
	}
	return embedding, nil
}
