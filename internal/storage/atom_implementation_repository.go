package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/atomdoc"
	"codeflux.dev/codeflux/internal/domain"
)

// AtomImplementation is the exact sanitized implementation admitted with one
// atom-documentation revision. Documentation and implementation are separate
// immutable records because changing either produces different evidence.
type AtomImplementation struct {
	ID                      string
	ProjectID               domain.ProjectID
	DocumentationRevisionID atomdoc.DocumentationRevisionID
	AtomID                  domain.AtomID
	AtomVersion             atomdoc.AtomVersionID
	SourceArtifactID        domain.ArtifactID
	DeclarationName         string
	Language                string
	ImplementationHash      string
	Implementation          string
	CreatedAt               time.Time
}

type RecordAtomImplementation struct {
	ProjectID               domain.ProjectID
	DocumentationRevisionID atomdoc.DocumentationRevisionID
	SourceArtifactID        domain.ArtifactID
	DeclarationName         string
	Language                string
	Implementation          string
}

// RecordAtomImplementation stores the code itself, not merely a path or a
// documentation promise. The source-artifact link keeps its provenance
// inspectable while the immutable text makes the atom usable after a worktree
// disappears.
func (repositories *Repositories) RecordAtomImplementation(
	ctx context.Context,
	input RecordAtomImplementation,
) (AtomImplementation, error) {
	switch {
	case input.ProjectID.IsZero():
		return AtomImplementation{}, errors.New("atom implementation project ID must not be empty")
	case input.DocumentationRevisionID.IsZero():
		return AtomImplementation{}, errors.New("atom implementation documentation revision ID must not be empty")
	case input.SourceArtifactID.IsZero():
		return AtomImplementation{}, errors.New("atom implementation source artifact ID must not be empty")
	case strings.TrimSpace(input.DeclarationName) == "":
		return AtomImplementation{}, errors.New("atom implementation declaration name must not be empty")
	case input.Language != "go":
		return AtomImplementation{}, errors.New("atom implementation language is not supported")
	case strings.TrimSpace(input.Implementation) == "":
		return AtomImplementation{}, errors.New("atom implementation text must not be empty")
	case len(input.Implementation) > 1<<20:
		return AtomImplementation{}, errors.New("atom implementation text exceeds the one-megabyte bound")
	}
	if err := validateBounded("atom implementation declaration name", input.DeclarationName, 255); err != nil {
		return AtomImplementation{}, err
	}
	digest := sha256.Sum256([]byte(input.Implementation))
	implementationHash := hex.EncodeToString(digest[:])
	identityDigest := sha256.Sum256([]byte(
		input.DocumentationRevisionID.String() + "\x00" + implementationHash))
	id := "aim_" + hex.EncodeToString(identityDigest[:])

	var result AtomImplementation
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		existing, found, err := findAtomImplementationByRevision(
			ctx, transaction.sql, input.DocumentationRevisionID)
		if err != nil {
			return err
		}
		if found {
			if existing.ID != id || existing.ProjectID != input.ProjectID ||
				existing.SourceArtifactID != input.SourceArtifactID ||
				existing.DeclarationName != input.DeclarationName ||
				existing.Implementation != input.Implementation {
				return typedError(ErrConflict, "record atom implementation",
					errors.New("documentation revision already has a different implementation"))
			}
			result = existing
			return nil
		}
		documentation, found, err := findAtomDocumentationRevision(
			ctx, transaction.sql, input.DocumentationRevisionID)
		if err != nil {
			return err
		}
		if !found {
			return typedError(ErrNotFound, "record atom implementation",
				errors.New("documentation revision does not exist"))
		}
		now, micros := repositories.timestamp()
		if _, err := transaction.sql.ExecContext(ctx, `INSERT INTO atom_implementations (
			id, project_id, documentation_revision_id, atom_id,
			atom_version_number, source_artifact_id, declaration_name, language,
			implementation_hash, implementation_text, created_at_unix_micros
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, input.ProjectID.String(), input.DocumentationRevisionID.String(),
			documentation.AtomID.String(), documentation.AtomVersion.Number(),
			input.SourceArtifactID.String(), input.DeclarationName, input.Language,
			implementationHash, input.Implementation, micros); err != nil {
			return repositoryWriteError("record atom implementation", err)
		}
		result = AtomImplementation{
			ID: id, ProjectID: input.ProjectID,
			DocumentationRevisionID: input.DocumentationRevisionID,
			AtomID:                  documentation.AtomID, AtomVersion: documentation.AtomVersion,
			SourceArtifactID: input.SourceArtifactID,
			DeclarationName:  input.DeclarationName, Language: input.Language,
			ImplementationHash: implementationHash,
			Implementation:     input.Implementation, CreatedAt: now,
		}
		return nil
	})
	if err != nil {
		return AtomImplementation{}, err
	}
	return result, nil
}

func (repositories *Repositories) GetAtomImplementationByDocumentationRevision(
	ctx context.Context,
	revisionID atomdoc.DocumentationRevisionID,
) (AtomImplementation, error) {
	if revisionID.IsZero() {
		return AtomImplementation{}, errors.New("atom implementation documentation revision ID must not be empty")
	}
	record, found, err := findAtomImplementationByRevision(ctx, repositories.database.sql, revisionID)
	if err != nil {
		return AtomImplementation{}, err
	}
	if !found {
		return AtomImplementation{}, typedError(ErrNotFound, "get atom implementation",
			errors.New("atom implementation does not exist"))
	}
	return record, nil
}

func (repositories *Repositories) ListAtomImplementationsByProject(
	ctx context.Context,
	projectID domain.ProjectID,
) ([]AtomImplementation, error) {
	if projectID.IsZero() {
		return nil, errors.New("atom implementation project ID must not be empty")
	}
	rows, err := repositories.database.sql.QueryContext(ctx,
		atomImplementationSelect+` WHERE project_id = ? ORDER BY created_at_unix_micros DESC, id`,
		projectID.String())
	if err != nil {
		return nil, classify("list atom implementations", err)
	}
	defer rows.Close()
	var result []AtomImplementation
	for rows.Next() {
		record, err := scanAtomImplementation(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, record)
	}
	return result, classify("list atom implementations", rows.Err())
}

const atomImplementationSelect = `SELECT id, project_id,
	documentation_revision_id, atom_id, atom_version_number,
	source_artifact_id, declaration_name, language, implementation_hash,
	implementation_text, created_at_unix_micros FROM atom_implementations`

func findAtomImplementationByRevision(
	ctx context.Context,
	queries queryRower,
	revisionID atomdoc.DocumentationRevisionID,
) (AtomImplementation, bool, error) {
	record, err := scanAtomImplementation(queries.QueryRowContext(ctx,
		atomImplementationSelect+` WHERE documentation_revision_id = ?`, revisionID.String()))
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound) {
		return AtomImplementation{}, false, nil
	}
	if err != nil {
		return AtomImplementation{}, false, err
	}
	return record, true, nil
}

func scanAtomImplementation(row rowScanner) (AtomImplementation, error) {
	var (
		record           AtomImplementation
		projectRaw       string
		documentationRaw string
		atomRaw          string
		artifactRaw      string
		versionNumber    uint32
		micros           int64
	)
	err := row.Scan(&record.ID, &projectRaw, &documentationRaw,
		&atomRaw, &versionNumber, &artifactRaw,
		&record.DeclarationName, &record.Language, &record.ImplementationHash,
		&record.Implementation, &micros)
	if errors.Is(err, sql.ErrNoRows) {
		return AtomImplementation{}, typedError(ErrNotFound, "scan atom implementation", err)
	}
	if err != nil {
		return AtomImplementation{}, classify("scan atom implementation", err)
	}
	projectID, err := domain.ParseProjectID(projectRaw)
	if err != nil {
		return AtomImplementation{}, typedError(ErrCorrupt, "scan atom implementation", err)
	}
	documentationID, err := atomdoc.ParseDocumentationRevisionID(documentationRaw)
	if err != nil {
		return AtomImplementation{}, typedError(ErrCorrupt, "scan atom implementation", err)
	}
	atomID, err := domain.ParseAtomID(atomRaw)
	if err != nil {
		return AtomImplementation{}, typedError(ErrCorrupt, "scan atom implementation", err)
	}
	artifactID, err := domain.ParseArtifactID(artifactRaw)
	if err != nil {
		return AtomImplementation{}, typedError(ErrCorrupt, "scan atom implementation", err)
	}
	record.ProjectID = projectID
	record.DocumentationRevisionID = documentationID
	record.AtomID = atomID
	record.SourceArtifactID = artifactID
	version, err := atomdoc.NewAtomVersionID(record.AtomID, versionNumber)
	if err != nil {
		return AtomImplementation{}, typedError(ErrCorrupt,
			"scan atom implementation", fmt.Errorf("invalid atom version: %w", err))
	}
	record.AtomVersion = version
	record.CreatedAt = time.UnixMicro(micros).UTC()
	return record, nil
}
