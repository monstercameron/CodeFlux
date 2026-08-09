package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/atomdoc"
	"codeflux.dev/codeflux/internal/domain"
)

const AtomSemanticDerivationAlgorithmVersion uint32 = 1

type AtomSemanticContractRecord struct {
	DocumentationRevisionID    atomdoc.DocumentationRevisionID
	ProjectID                  domain.ProjectID
	SourceArtifactID           domain.ArtifactID
	ImplementationHash         string
	Contract                   atomdoc.SemanticContract
	DerivationAlgorithmVersion uint32
	CreatedAt                  time.Time
}

type RecordAtomSemanticContract struct {
	DocumentationRevisionID atomdoc.DocumentationRevisionID
	ProjectID               domain.ProjectID
	SourceArtifactID        domain.ArtifactID
	ImplementationHash      string
	Facts                   atomdoc.SemanticFacts
}

// RecordAtomSemanticContract validates primitive facts, recomputes every
// derived property and both hashes, and persists that evaluated result. A
// caller cannot supply or forge purity/parallel/retry metadata independently.
func (repositories *Repositories) RecordAtomSemanticContract(
	ctx context.Context, input RecordAtomSemanticContract,
) (AtomSemanticContractRecord, error) {
	if input.DocumentationRevisionID.IsZero() || input.ProjectID.IsZero() ||
		input.SourceArtifactID.IsZero() {
		return AtomSemanticContractRecord{}, errors.New("atom semantic contract identities must not be empty")
	}
	if !validSemanticHash(input.ImplementationHash) {
		return AtomSemanticContractRecord{}, errors.New("atom semantic implementation hash must be lowercase SHA-256")
	}
	contract, err := atomdoc.EvaluateSemanticContract(input.Facts)
	if err != nil {
		return AtomSemanticContractRecord{}, err
	}
	factsJSON, err := json.Marshal(contract.Facts)
	if err != nil {
		return AtomSemanticContractRecord{}, fmt.Errorf("marshal atom semantic facts: %w", err)
	}
	derivedJSON, err := json.Marshal(contract.Derived)
	if err != nil {
		return AtomSemanticContractRecord{}, fmt.Errorf("marshal atom semantic derived properties: %w", err)
	}
	now, micros := repositories.timestamp()
	var record AtomSemanticContractRecord
	err = repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		existing, found, err := findAtomSemanticContract(ctx, transaction.sql, input.DocumentationRevisionID)
		if err != nil {
			return err
		}
		if found {
			if existing.ProjectID != input.ProjectID || existing.SourceArtifactID != input.SourceArtifactID ||
				existing.ImplementationHash != input.ImplementationHash ||
				existing.Contract.FactsHash != contract.FactsHash ||
				existing.Contract.DerivedHash != contract.DerivedHash {
				return typedError(ErrConflict, "record atom semantic contract", fmt.Errorf(
					"documentation revision already has different semantic facts (stored facts %s, proposed facts %s; stored derived %s, proposed derived %s)",
					existing.Contract.FactsHash, contract.FactsHash,
					existing.Contract.DerivedHash, contract.DerivedHash))
			}
			record = existing
			return nil
		}
		if _, err := transaction.sql.ExecContext(ctx, `INSERT INTO atom_semantic_contracts (
			documentation_revision_id, project_id, source_artifact_id, implementation_hash,
			schema_version, facts_json, facts_hash, derived_properties_json,
			derived_properties_hash, derivation_algorithm_version, created_at_unix_micros
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			input.DocumentationRevisionID.String(), input.ProjectID.String(), input.SourceArtifactID.String(),
			input.ImplementationHash, contract.SchemaVersion, string(factsJSON), contract.FactsHash,
			string(derivedJSON), contract.DerivedHash, AtomSemanticDerivationAlgorithmVersion, micros,
		); err != nil {
			return repositoryWriteError("record atom semantic contract", err)
		}
		record = AtomSemanticContractRecord{
			DocumentationRevisionID: input.DocumentationRevisionID, ProjectID: input.ProjectID,
			SourceArtifactID: input.SourceArtifactID, ImplementationHash: input.ImplementationHash,
			Contract: contract, DerivationAlgorithmVersion: AtomSemanticDerivationAlgorithmVersion,
			CreatedAt: now,
		}
		return nil
	})
	return record, err
}

func validSemanticHash(value string) bool {
	if len(value) != 64 || value != strings.ToLower(value) {
		return false
	}
	for _, character := range value {
		if (character < '0' || character > '9') && (character < 'a' || character > 'f') {
			return false
		}
	}
	return true
}

func (repositories *Repositories) GetAtomSemanticContract(
	ctx context.Context, revisionID atomdoc.DocumentationRevisionID,
) (AtomSemanticContractRecord, bool, error) {
	if revisionID.IsZero() {
		return AtomSemanticContractRecord{}, false, errors.New("atom semantic documentation revision ID must not be empty")
	}
	return findAtomSemanticContract(ctx, repositories.database.sql, revisionID)
}

func (repositories *Repositories) ListAtomSemanticContractsByProject(
	ctx context.Context, projectID domain.ProjectID,
) ([]AtomSemanticContractRecord, error) {
	if projectID.IsZero() {
		return nil, errors.New("atom semantic project ID must not be empty")
	}
	rows, err := repositories.database.sql.QueryContext(ctx,
		atomSemanticContractSelect+` WHERE project_id = ? ORDER BY created_at_unix_micros, documentation_revision_id`, projectID.String())
	if err != nil {
		return nil, classify("list atom semantic contracts", err)
	}
	defer rows.Close()
	var records []AtomSemanticContractRecord
	for rows.Next() {
		record, err := scanAtomSemanticContract(rows)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, rows.Err()
}

const atomSemanticContractSelect = `SELECT
	documentation_revision_id, project_id, source_artifact_id, implementation_hash,
	schema_version, facts_json, facts_hash, derived_properties_json,
	derived_properties_hash, derivation_algorithm_version, created_at_unix_micros
 FROM atom_semantic_contracts`

type atomSemanticScanner interface{ Scan(...any) error }

func findAtomSemanticContract(ctx context.Context, queries queryRower,
	revisionID atomdoc.DocumentationRevisionID,
) (AtomSemanticContractRecord, bool, error) {
	record, err := scanAtomSemanticContract(queries.QueryRowContext(ctx,
		atomSemanticContractSelect+` WHERE documentation_revision_id = ?`, revisionID.String()))
	if errors.Is(err, sql.ErrNoRows) {
		return AtomSemanticContractRecord{}, false, nil
	}
	return record, err == nil, err
}

func scanAtomSemanticContract(row atomSemanticScanner) (AtomSemanticContractRecord, error) {
	var record AtomSemanticContractRecord
	var revisionRaw, projectRaw, artifactRaw, factsJSON, derivedJSON string
	var schemaVersion, algorithmVersion int64
	var createdMicros int64
	if err := row.Scan(&revisionRaw, &projectRaw, &artifactRaw, &record.ImplementationHash,
		&schemaVersion, &factsJSON, &record.Contract.FactsHash, &derivedJSON,
		&record.Contract.DerivedHash, &algorithmVersion, &createdMicros); err != nil {
		return AtomSemanticContractRecord{}, err
	}
	var err error
	if record.DocumentationRevisionID, err = atomdoc.ParseDocumentationRevisionID(revisionRaw); err != nil {
		return AtomSemanticContractRecord{}, typedError(ErrCorrupt, "scan atom semantic contract", err)
	}
	if record.ProjectID, err = domain.ParseProjectID(projectRaw); err != nil {
		return AtomSemanticContractRecord{}, typedError(ErrCorrupt, "scan atom semantic contract", err)
	}
	if record.SourceArtifactID, err = domain.ParseArtifactID(artifactRaw); err != nil {
		return AtomSemanticContractRecord{}, typedError(ErrCorrupt, "scan atom semantic contract", err)
	}
	if err := json.Unmarshal([]byte(factsJSON), &record.Contract.Facts); err != nil {
		return AtomSemanticContractRecord{}, typedError(ErrCorrupt, "scan atom semantic facts", err)
	}
	if err := json.Unmarshal([]byte(derivedJSON), &record.Contract.Derived); err != nil {
		return AtomSemanticContractRecord{}, typedError(ErrCorrupt, "scan atom semantic derived properties", err)
	}
	record.Contract.SchemaVersion = uint32(schemaVersion)
	record.Contract.Kind = "atom"
	record.DerivationAlgorithmVersion = uint32(algorithmVersion)
	record.CreatedAt = repositoryTime(createdMicros)
	recomputed, err := atomdoc.EvaluateSemanticContract(record.Contract.Facts)
	if err != nil || recomputed.FactsHash != record.Contract.FactsHash ||
		recomputed.DerivedHash != record.Contract.DerivedHash ||
		!reflect.DeepEqual(recomputed.Derived, record.Contract.Derived) {
		return AtomSemanticContractRecord{}, typedError(ErrCorrupt, "scan atom semantic contract", errors.New("stored derived properties do not match primitive facts"))
	}
	return record, nil
}
