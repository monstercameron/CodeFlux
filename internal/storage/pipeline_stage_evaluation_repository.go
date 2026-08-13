package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

const maximumPipelineStageEvaluationJSON = 1 << 20

// PipelineStageEvaluation is one immutable verifier answer for one exact
// run/stage/tree/verifier/input/dependency identity.
type PipelineStageEvaluation struct {
	ID                      string
	RunID                   domain.RunID
	Stage                   pipeline.Number
	ProducedTreeSHA256      string
	VerifierID              string
	VerifierVersion         string
	InputManifestJSON       string
	InputManifestSHA256     string
	DependencyResultsJSON   string
	DependencyResultsSHA256 string
	BodyJSON                string
	BodySHA256              string
	CreatedAt               time.Time
}

type RecordPipelineStageEvaluation struct {
	RunID                 domain.RunID
	Stage                 pipeline.Number
	ProducedTreeSHA256    string
	VerifierID            string
	VerifierVersion       string
	InputManifestJSON     json.RawMessage
	DependencyResultsJSON json.RawMessage
	BodyJSON              json.RawMessage
}

// FindPipelineStageEvaluation returns the immutable cached answer for an
// exact evaluation identity before a verifier is run. BodyJSON is ignored;
// callers do not know the answer yet. A miss is ErrNotFound, never a weaker
// lookup by stage or tree alone.
func (repositories *Repositories) FindPipelineStageEvaluation(
	ctx context.Context,
	input RecordPipelineStageEvaluation,
) (PipelineStageEvaluation, error) {
	if repositories == nil || repositories.database == nil {
		return PipelineStageEvaluation{}, errors.New("repositories are unavailable")
	}
	if input.RunID.IsZero() {
		return PipelineStageEvaluation{}, errors.New("pipeline evaluation run ID is required")
	}
	if _, ok := pipeline.StageByNumber(input.Stage); !ok {
		return PipelineStageEvaluation{}, errors.New("pipeline evaluation stage is invalid")
	}
	if err := validateSHA256("produced tree hash", input.ProducedTreeSHA256); err != nil {
		return PipelineStageEvaluation{}, err
	}
	if err := validateBounded("verifier ID", strings.TrimSpace(input.VerifierID), 160); err != nil {
		return PipelineStageEvaluation{}, err
	}
	if err := validateBounded("verifier version", strings.TrimSpace(input.VerifierVersion), 160); err != nil {
		return PipelineStageEvaluation{}, err
	}
	if strings.ContainsRune(input.VerifierID, 0) || strings.ContainsRune(input.VerifierVersion, 0) {
		return PipelineStageEvaluation{}, errors.New("verifier ID and version must not contain NUL")
	}
	_, manifestHash, err := canonicalEvaluationJSON("input manifest", input.InputManifestJSON, '{')
	if err != nil {
		return PipelineStageEvaluation{}, err
	}
	_, dependencyHash, err := canonicalEvaluationJSON("dependency results", input.DependencyResultsJSON, '[')
	if err != nil {
		return PipelineStageEvaluation{}, err
	}
	id := evaluationIdentityHash(input, manifestHash, dependencyHash)
	return repositories.GetPipelineStageEvaluation(ctx, id)
}

// RecordPipelineStageEvaluation records or idempotently returns one exact
// evaluation. Reusing the identity with a different body is evidence drift and
// is refused rather than overwritten.
func (repositories *Repositories) RecordPipelineStageEvaluation(
	ctx context.Context,
	input RecordPipelineStageEvaluation,
) (PipelineStageEvaluation, error) {
	if repositories == nil || repositories.database == nil {
		return PipelineStageEvaluation{}, errors.New("repositories are unavailable")
	}
	if input.RunID.IsZero() {
		return PipelineStageEvaluation{}, errors.New("pipeline evaluation run ID is required")
	}
	if _, ok := pipeline.StageByNumber(input.Stage); !ok {
		return PipelineStageEvaluation{}, errors.New("pipeline evaluation stage is invalid")
	}
	if err := validateSHA256("produced tree hash", input.ProducedTreeSHA256); err != nil {
		return PipelineStageEvaluation{}, err
	}
	if err := validateBounded("verifier ID", strings.TrimSpace(input.VerifierID), 160); err != nil {
		return PipelineStageEvaluation{}, err
	}
	if err := validateBounded("verifier version", strings.TrimSpace(input.VerifierVersion), 160); err != nil {
		return PipelineStageEvaluation{}, err
	}
	if strings.ContainsRune(input.VerifierID, 0) || strings.ContainsRune(input.VerifierVersion, 0) {
		return PipelineStageEvaluation{}, errors.New("verifier ID and version must not contain NUL")
	}
	manifest, manifestHash, err := canonicalEvaluationJSON("input manifest", input.InputManifestJSON, '{')
	if err != nil {
		return PipelineStageEvaluation{}, err
	}
	dependencies, dependencyHash, err := canonicalEvaluationJSON("dependency results", input.DependencyResultsJSON, '[')
	if err != nil {
		return PipelineStageEvaluation{}, err
	}
	body, bodyHash, err := canonicalEvaluationJSON("evaluation body", input.BodyJSON, '{')
	if err != nil {
		return PipelineStageEvaluation{}, err
	}
	identityHash := evaluationIdentityHash(input, manifestHash, dependencyHash)
	now, micros := repositories.timestamp()
	record := PipelineStageEvaluation{
		ID: identityHash, RunID: input.RunID, Stage: input.Stage,
		ProducedTreeSHA256: input.ProducedTreeSHA256,
		VerifierID:         strings.TrimSpace(input.VerifierID),
		VerifierVersion:    strings.TrimSpace(input.VerifierVersion),
		InputManifestJSON:  manifest, InputManifestSHA256: manifestHash,
		DependencyResultsJSON: dependencies, DependencyResultsSHA256: dependencyHash,
		BodyJSON: body, BodySHA256: bodyHash, CreatedAt: now,
	}
	err = repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		_, insertErr := transaction.sql.ExecContext(ctx, `INSERT OR IGNORE INTO pipeline_stage_evaluations (
			id, run_id, stage_number, produced_tree_sha256, verifier_id,
			verifier_version, input_manifest_json, input_manifest_sha256,
			dependency_results_json, dependency_results_sha256, body_json,
			body_sha256, created_at_unix_micros
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			record.ID, record.RunID, record.Stage, record.ProducedTreeSHA256,
			record.VerifierID, record.VerifierVersion, record.InputManifestJSON,
			record.InputManifestSHA256, record.DependencyResultsJSON,
			record.DependencyResultsSHA256, record.BodyJSON, record.BodySHA256, micros)
		if insertErr != nil {
			return repositoryWriteError("record pipeline stage evaluation", insertErr)
		}
		existing, found, getErr := getPipelineStageEvaluation(ctx, transaction.sql, identityHash)
		if getErr != nil {
			return getErr
		}
		if !found {
			return typedError(ErrConflict, "record pipeline stage evaluation",
				errors.New("pipeline stage evaluation identity conflicted with another exact key"))
		}
		if !pipelineStageEvaluationEqual(existing, record) {
			return typedError(ErrConflict, "record pipeline stage evaluation",
				errors.New("pipeline stage evaluation identity was reused with different evidence"))
		}
		record = existing
		return nil
	})
	return record, err
}

func (repositories *Repositories) GetPipelineStageEvaluation(
	ctx context.Context,
	id string,
) (PipelineStageEvaluation, error) {
	if err := validateSHA256("pipeline stage evaluation ID", id); err != nil {
		return PipelineStageEvaluation{}, err
	}
	record, found, err := getPipelineStageEvaluation(ctx, repositories.database.sql, id)
	if err != nil {
		return PipelineStageEvaluation{}, err
	}
	if !found {
		return PipelineStageEvaluation{}, typedError(ErrNotFound, "get pipeline stage evaluation", sql.ErrNoRows)
	}
	return record, nil
}

type pipelineStageEvaluationQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func getPipelineStageEvaluation(ctx context.Context, query pipelineStageEvaluationQuerier, id string) (PipelineStageEvaluation, bool, error) {
	var record PipelineStageEvaluation
	var createdMicros int64
	err := query.QueryRowContext(ctx, `SELECT id, run_id, stage_number,
		produced_tree_sha256, verifier_id, verifier_version, input_manifest_json,
		input_manifest_sha256, dependency_results_json, dependency_results_sha256,
		body_json, body_sha256, created_at_unix_micros
		FROM pipeline_stage_evaluations WHERE id = ?`, id).Scan(
		&record.ID, &record.RunID, &record.Stage, &record.ProducedTreeSHA256,
		&record.VerifierID, &record.VerifierVersion, &record.InputManifestJSON,
		&record.InputManifestSHA256, &record.DependencyResultsJSON,
		&record.DependencyResultsSHA256, &record.BodyJSON, &record.BodySHA256,
		&createdMicros)
	if errors.Is(err, sql.ErrNoRows) {
		return PipelineStageEvaluation{}, false, nil
	}
	if err != nil {
		return PipelineStageEvaluation{}, false, classify("get pipeline stage evaluation", err)
	}
	record.CreatedAt = repositoryTime(createdMicros)
	if authErr := authenticatePipelineStageEvaluation(record); authErr != nil {
		return PipelineStageEvaluation{}, false, typedError(
			ErrConflict, "authenticate pipeline stage evaluation", authErr)
	}
	return record, true, nil
}

func canonicalEvaluationJSON(label string, raw json.RawMessage, required byte) (string, string, error) {
	if len(raw) < 2 || len(raw) > maximumPipelineStageEvaluationJSON {
		return "", "", errors.New(label + " is outside supported bounds")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	value, err := decodeUniqueJSONValue(decoder)
	if err != nil {
		return "", "", fmt.Errorf("%s: %w", label, err)
	}
	if token, trailingErr := decoder.Token(); trailingErr != io.EOF {
		if trailingErr == nil {
			return "", "", fmt.Errorf("%s contains trailing JSON token %v", label, token)
		}
		return "", "", fmt.Errorf("%s trailing data: %w", label, trailingErr)
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", "", fmt.Errorf("canonicalize %s: %w", label, err)
	}
	if len(encoded) == 0 || encoded[0] != required {
		return "", "", fmt.Errorf("%s has the wrong top-level JSON type", label)
	}
	sum := sha256.Sum256(encoded)
	return string(encoded), hex.EncodeToString(sum[:]), nil
}

func decodeUniqueJSONValue(decoder *json.Decoder) (any, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	delimiter, composite := token.(json.Delim)
	if !composite {
		return token, nil
	}
	switch delimiter {
	case '{':
		object := map[string]any{}
		for decoder.More() {
			keyToken, keyErr := decoder.Token()
			if keyErr != nil {
				return nil, keyErr
			}
			key, ok := keyToken.(string)
			if !ok {
				return nil, errors.New("object key is not a string")
			}
			if _, duplicate := object[key]; duplicate {
				return nil, fmt.Errorf("duplicate object key %q", key)
			}
			value, valueErr := decodeUniqueJSONValue(decoder)
			if valueErr != nil {
				return nil, valueErr
			}
			object[key] = value
		}
		end, endErr := decoder.Token()
		if endErr != nil || end != json.Delim('}') {
			return nil, errors.New("object is not terminated")
		}
		return object, nil
	case '[':
		array := []any{}
		for decoder.More() {
			value, valueErr := decodeUniqueJSONValue(decoder)
			if valueErr != nil {
				return nil, valueErr
			}
			array = append(array, value)
		}
		end, endErr := decoder.Token()
		if endErr != nil || end != json.Delim(']') {
			return nil, errors.New("array is not terminated")
		}
		return array, nil
	default:
		return nil, errors.New("unexpected JSON delimiter")
	}
}

func evaluationIdentityHash(input RecordPipelineStageEvaluation, manifestHash, dependencyHash string) string {
	fields := []string{
		input.RunID.String(), fmt.Sprint(input.Stage), input.ProducedTreeSHA256,
		strings.TrimSpace(input.VerifierID), strings.TrimSpace(input.VerifierVersion),
		manifestHash, dependencyHash,
	}
	var framed bytes.Buffer
	for _, field := range fields {
		_ = binary.Write(&framed, binary.BigEndian, uint64(len(field)))
		_, _ = framed.WriteString(field)
	}
	sum := sha256.Sum256(framed.Bytes())
	return hex.EncodeToString(sum[:])
}

func authenticatePipelineStageEvaluation(record PipelineStageEvaluation) error {
	if record.RunID.IsZero() {
		return errors.New("stored run ID is empty")
	}
	if _, ok := pipeline.StageByNumber(record.Stage); !ok {
		return errors.New("stored stage is invalid")
	}
	if err := validateSHA256("stored produced tree hash", record.ProducedTreeSHA256); err != nil {
		return err
	}
	if err := validateBounded("stored verifier ID", record.VerifierID, 160); err != nil {
		return err
	}
	if err := validateBounded("stored verifier version", record.VerifierVersion, 160); err != nil {
		return err
	}
	if strings.ContainsRune(record.VerifierID, 0) || strings.ContainsRune(record.VerifierVersion, 0) {
		return errors.New("stored verifier identity contains NUL")
	}
	manifest, manifestHash, err := canonicalEvaluationJSON(
		"stored input manifest", []byte(record.InputManifestJSON), '{')
	if err != nil {
		return err
	}
	dependencies, dependencyHash, err := canonicalEvaluationJSON(
		"stored dependency results", []byte(record.DependencyResultsJSON), '[')
	if err != nil {
		return err
	}
	body, bodyHash, err := canonicalEvaluationJSON(
		"stored evaluation body", []byte(record.BodyJSON), '{')
	if err != nil {
		return err
	}
	if manifest != record.InputManifestJSON || manifestHash != record.InputManifestSHA256 {
		return errors.New("stored input manifest canonical body or hash disagrees")
	}
	if dependencies != record.DependencyResultsJSON || dependencyHash != record.DependencyResultsSHA256 {
		return errors.New("stored dependency results canonical body or hash disagrees")
	}
	if body != record.BodyJSON || bodyHash != record.BodySHA256 {
		return errors.New("stored evaluation canonical body or hash disagrees")
	}
	input := RecordPipelineStageEvaluation{
		RunID: record.RunID, Stage: record.Stage,
		ProducedTreeSHA256: record.ProducedTreeSHA256,
		VerifierID:         record.VerifierID, VerifierVersion: record.VerifierVersion,
	}
	if evaluationIdentityHash(input, manifestHash, dependencyHash) != record.ID {
		return errors.New("stored evaluation ID disagrees with its exact identity")
	}
	return nil
}

func pipelineStageEvaluationEqual(first, second PipelineStageEvaluation) bool {
	return first.ID == second.ID && first.RunID == second.RunID &&
		first.Stage == second.Stage && first.ProducedTreeSHA256 == second.ProducedTreeSHA256 &&
		first.VerifierID == second.VerifierID && first.VerifierVersion == second.VerifierVersion &&
		first.InputManifestJSON == second.InputManifestJSON &&
		first.InputManifestSHA256 == second.InputManifestSHA256 &&
		first.DependencyResultsJSON == second.DependencyResultsJSON &&
		first.DependencyResultsSHA256 == second.DependencyResultsSHA256 &&
		first.BodyJSON == second.BodyJSON && first.BodySHA256 == second.BodySHA256
}
