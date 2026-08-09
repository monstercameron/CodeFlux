package coordinator

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
)

// taskArtifactCursorLabel binds a sealed cursor to this listing.
//
// It is the AEAD's associated data, so a cursor issued for a thread page
// cannot be replayed as an artifact page even though both are opaque base64
// to a caller. The thread pages already work this way; reusing the label
// would be the one way to break that property.
const taskArtifactCursorLabel = "task-artifact-page-v1"

// taskArtifactApplication answers what a task's runs produced.
//
// It exists because the transport package may not import storage, so the two
// describe an artifact with their own types and this composition root converts
// between them -- the same arrangement workspaceApplication uses.
type taskArtifactApplication struct {
	repositories *storage.Repositories
	cursors      cipher.AEAD
	random       io.Reader
}

// newTaskArtifactApplication seals page cursors with a key derived from the
// coordinator's secret, so a cursor cannot be forged into a read of a task the
// caller was never given.
func newTaskArtifactApplication(
	repositories *storage.Repositories,
	cursorSecret string,
) (*taskArtifactApplication, error) {
	if repositories == nil || len(cursorSecret) < 32 {
		return nil, errors.New("artifact repositories and cursor secret are required")
	}
	key := sha256.Sum256([]byte("codeflux-task-artifact-cursor-v1\x00" + cursorSecret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	sealer, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &taskArtifactApplication{
		repositories: repositories, cursors: sealer, random: rand.Reader,
	}, nil
}

// ListTaskArtifacts returns one bounded page of what a task produced.
func (application *taskArtifactApplication) ListTaskArtifacts(
	ctx context.Context,
	query transport.ListTaskArtifactsQuery,
) (transport.TaskArtifactPage, error) {
	if query.TaskID.IsZero() {
		return transport.TaskArtifactPage{}, &transport.RequestValidationError{
			Field: "task_id", Reason: "is required",
		}
	}
	input := storage.ListTaskArtifactMetadata{
		TaskID: query.TaskID, Limit: int(query.Limit),
	}
	if query.Cursor != "" {
		payload, err := application.decodeArtifactCursor(query.Cursor)
		// The scope check is what stops a cursor issued for one task being
		// replayed against another: the task is inside the sealed payload, so
		// it cannot be edited, and a mismatch means the caller is holding
		// somebody else's page rather than a stale one.
		if err != nil || payload.Kind != "task-artifacts" ||
			payload.Scope != query.TaskID.String() {
			return transport.TaskArtifactPage{}, transport.ErrTaskArtifactInvalidCursor
		}
		artifactID, parseErr := domain.ParseArtifactID(payload.Identity)
		if parseErr != nil || payload.Position < 0 {
			return transport.TaskArtifactPage{}, transport.ErrTaskArtifactInvalidCursor
		}
		input.Before = &storage.ArtifactMetadataCursor{
			CreatedAt: time.UnixMicro(payload.Position).UTC(), ID: artifactID,
		}
	}
	page, err := application.repositories.ListTaskArtifactMetadataPage(ctx, input)
	if err != nil {
		return transport.TaskArtifactPage{}, mapTaskArtifactStorageError(err)
	}
	result := transport.TaskArtifactPage{
		Artifacts: make([]transport.TaskArtifactSummaryRecord, 0, len(page.Artifacts)),
		HasMore:   page.Next != nil,
	}
	for _, record := range page.Artifacts {
		result.Artifacts = append(result.Artifacts, transport.TaskArtifactSummaryRecord{
			ArtifactID:   record.ID,
			Type:         record.Type,
			MediaType:    record.MediaType,
			StorageClass: string(record.StorageClass),
			SizeBytes:    record.SizeBytes,
			ContentHash:  record.ContentHash,
			Path:         record.Path,
			CreatedAt:    record.CreatedAt,
		})
	}
	if page.Next != nil {
		result.NextCursor, err = application.encodeArtifactCursor(cursorPayload{
			Kind: "task-artifacts", Scope: query.TaskID.String(),
			Position: page.Next.CreatedAt.UnixMicro(), Identity: page.Next.ID.String(),
		})
		if err != nil {
			return transport.TaskArtifactPage{}, err
		}
	}
	return result, nil
}

// GetTaskArtifact reads one artifact belonging to one task.
func (application *taskArtifactApplication) GetTaskArtifact(
	ctx context.Context,
	taskID domain.TaskID,
	artifactID domain.ArtifactID,
) (transport.TaskArtifactContent, error) {
	if taskID.IsZero() || artifactID.IsZero() {
		return transport.TaskArtifactContent{}, &transport.RequestValidationError{
			Field: "artifact_id", Reason: "task and artifact identities are both required",
		}
	}
	artifact, err := application.repositories.GetTaskArtifactContent(ctx, taskID, artifactID)
	if err != nil {
		return transport.TaskArtifactContent{}, mapTaskArtifactStorageError(err)
	}
	return transport.TaskArtifactContent{
		Summary: transport.TaskArtifactSummaryRecord{
			ArtifactID:   artifact.ID,
			Type:         artifact.Type,
			MediaType:    artifact.MediaType,
			StorageClass: string(artifact.StorageClass),
			SizeBytes:    artifact.SizeBytes,
			ContentHash:  artifact.ContentHash,
			Path:         artifact.Path,
			CreatedAt:    artifact.CreatedAt,
		},
		Content: artifact.Content,
	}, nil
}

// mapTaskArtifactStorageError converts a store failure into transport's
// vocabulary.
//
// The store already refuses a cross-task read with the same not-found it
// returns for a missing row, and that collapse is preserved rather than
// undone here: recovering the distinction would hand a caller the fact that
// another task's artifact exists.
func mapTaskArtifactStorageError(err error) error {
	if errors.Is(err, storage.ErrNotFound) {
		return transport.ErrTaskArtifactNotFound
	}
	var validation *transport.RequestValidationError
	if errors.As(err, &validation) {
		return validation
	}
	return err
}

func (application *taskArtifactApplication) encodeArtifactCursor(
	payload cursorPayload,
) (string, error) {
	payload.Version = 1
	plain, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, application.cursors.NonceSize())
	if _, err := io.ReadFull(application.random, nonce); err != nil {
		return "", err
	}
	sealed := application.cursors.Seal(nil, nonce, plain, []byte(taskArtifactCursorLabel))
	return base64.RawURLEncoding.EncodeToString(append(nonce, sealed...)), nil
}

func (application *taskArtifactApplication) decodeArtifactCursor(
	raw string,
) (cursorPayload, error) {
	if len(raw) == 0 || len(raw) > 1024 {
		return cursorPayload{}, transport.ErrTaskArtifactInvalidCursor
	}
	encoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil || len(encoded) <= application.cursors.NonceSize() {
		return cursorPayload{}, transport.ErrTaskArtifactInvalidCursor
	}
	nonce, sealed := encoded[:application.cursors.NonceSize()], encoded[application.cursors.NonceSize():]
	plain, err := application.cursors.Open(nil, nonce, sealed, []byte(taskArtifactCursorLabel))
	if err != nil {
		return cursorPayload{}, transport.ErrTaskArtifactInvalidCursor
	}
	var payload cursorPayload
	if err := json.Unmarshal(plain, &payload); err != nil ||
		payload.Version != 1 || payload.Scope == "" {
		return cursorPayload{}, transport.ErrTaskArtifactInvalidCursor
	}
	return payload, nil
}

var _ transport.TaskArtifactApplication = (*taskArtifactApplication)(nil)
