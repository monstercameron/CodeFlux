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

// projectCursorLabel binds a sealed project cursor to this listing.
//
// It is the AEAD's associated data, distinct from the thread and task-artifact
// labels, so a cursor issued for one listing cannot be replayed against
// another even though all three are opaque base64 to a caller.
const projectCursorLabel = "project-page-v1"

// projectCursorScope is the constant scope a project cursor carries.
//
// The thread and artifact cursors bind to a thread or a task, because those
// listings are scoped to one. A project listing is scoped to the database, so
// there is no narrower thing to bind to; the field is kept and filled with a
// constant rather than left empty, because decodeCursor refuses an empty scope
// and a cursor with no scope at all would be one field short of the shape
// every other sealed cursor here has.
const projectCursorScope = "projects"

// projectApplication answers what projects exist and what they hold (FE-004).
//
// It exists because the transport package may not import storage, so the two
// describe a project with their own types and this composition root converts
// between them -- the same arrangement workspaceApplication and
// taskArtifactApplication already use.
type projectApplication struct {
	repositories *storage.Repositories
	cursors      cipher.AEAD
	random       io.Reader
}

// newProjectApplication seals page cursors with a key derived from the
// coordinator's secret, so a cursor cannot be forged into an offset a caller
// was never issued.
func newProjectApplication(
	repositories *storage.Repositories,
	cursorSecret string,
) (*projectApplication, error) {
	if repositories == nil || len(cursorSecret) < 32 {
		return nil, errors.New("project repositories and cursor secret are required")
	}
	key := sha256.Sum256([]byte("codeflux-project-cursor-v1\x00" + cursorSecret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	sealer, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &projectApplication{
		repositories: repositories, cursors: sealer, random: rand.Reader,
	}, nil
}

// ListProjects returns one bounded page of projects with their counts.
func (application *projectApplication) ListProjects(
	ctx context.Context,
	query transport.ListProjectsQuery,
) (transport.ProjectPage, error) {
	input := storage.ListProjects{Limit: int(query.Limit)}
	if query.Cursor != "" {
		payload, err := application.decodeProjectCursor(query.Cursor)
		if err != nil || payload.Kind != "projects" ||
			payload.Scope != projectCursorScope {
			return transport.ProjectPage{}, transport.ErrProjectInvalidCursor
		}
		projectID, parseErr := domain.ParseProjectID(payload.Identity)
		if parseErr != nil || payload.Position < 0 {
			return transport.ProjectPage{}, transport.ErrProjectInvalidCursor
		}
		input.Before = &storage.ProjectCursor{
			CreatedAt: time.UnixMicro(payload.Position).UTC(), ID: projectID,
		}
	}
	page, err := application.repositories.ListProjectSummaries(ctx, input)
	if err != nil {
		return transport.ProjectPage{}, mapProjectStorageError(err)
	}
	result := transport.ProjectPage{
		Projects: make([]transport.ProjectSummaryRecord, 0, len(page.Projects)),
		HasMore:  page.Next != nil,
	}
	for _, summary := range page.Projects {
		result.Projects = append(result.Projects, projectSummaryRecord(summary))
	}
	if page.Next != nil {
		result.NextCursor, err = application.encodeProjectCursor(cursorPayload{
			Kind: "projects", Scope: projectCursorScope,
			Position: page.Next.CreatedAt.UnixMicro(), Identity: page.Next.ID.String(),
		})
		if err != nil {
			return transport.ProjectPage{}, err
		}
	}
	return result, nil
}

// GetProject reads one project and its counts.
//
// It reuses the listing read rather than adding a second query with its own
// count expressions, so the numbers a detail view shows and the numbers a
// listing row shows cannot drift apart.
func (application *projectApplication) GetProject(
	ctx context.Context,
	projectID domain.ProjectID,
) (transport.ProjectSummaryRecord, error) {
	if projectID.IsZero() {
		return transport.ProjectSummaryRecord{}, &transport.RequestValidationError{
			Field: "project_id", Reason: "is required",
		}
	}
	summary, err := application.repositories.GetProjectSummary(ctx, projectID)
	if err != nil {
		return transport.ProjectSummaryRecord{}, mapProjectStorageError(err)
	}
	return projectSummaryRecord(summary), nil
}

// SetProjectDescription writes the description, refusing a stale expected
// revision rather than overwriting a change the caller never read.
func (application *projectApplication) SetProjectDescription(
	ctx context.Context,
	command transport.SetProjectDescriptionCommand,
) (transport.ProjectSummaryRecord, error) {
	if command.ProjectID.IsZero() {
		return transport.ProjectSummaryRecord{}, &transport.RequestValidationError{
			Field: "project_id", Reason: "is required",
		}
	}
	if err := application.repositories.UpdateProjectDescriptionAtRevision(
		ctx, command.ProjectID, command.ExpectedRevision, command.Description,
	); err != nil {
		return transport.ProjectSummaryRecord{}, mapProjectStorageError(err)
	}
	summary, err := application.repositories.GetProjectSummary(ctx, command.ProjectID)
	if err != nil {
		return transport.ProjectSummaryRecord{}, mapProjectStorageError(err)
	}
	return projectSummaryRecord(summary), nil
}

// projectSummaryRecord converts one stored summary into transport's word for
// the same row.
func projectSummaryRecord(summary storage.ProjectSummary) transport.ProjectSummaryRecord {
	return transport.ProjectSummaryRecord{
		ProjectID:    summary.Project.ID,
		Name:         summary.Project.Name,
		Description:  summary.Project.Description,
		MetadataJSON: summary.Project.MetadataJSON,
		Counts: transport.ProjectCountsRecord{
			Repositories:    summary.Counts.Repositories,
			Threads:         summary.Counts.Threads,
			Tasks:           summary.Counts.Tasks,
			Artifacts:       summary.Counts.Artifacts,
			RegisteredAtoms: summary.Counts.RegisteredAtoms,
			MemoryArtifacts: summary.Counts.MemoryArtifacts,
		},
		Revision:  summary.Project.Revision,
		CreatedAt: summary.Project.CreatedAt,
		UpdatedAt: summary.Project.UpdatedAt,
	}
}

// mapProjectStorageError converts a store failure into transport's vocabulary.
func mapProjectStorageError(err error) error {
	switch {
	case errors.Is(err, storage.ErrNotFound):
		return transport.ErrProjectNotFound
	case errors.Is(err, storage.ErrConflict):
		return transport.ErrProjectRevisionConflict
	}
	var validation *transport.RequestValidationError
	if errors.As(err, &validation) {
		return validation
	}
	return err
}

func (application *projectApplication) encodeProjectCursor(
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
	sealed := application.cursors.Seal(nil, nonce, plain, []byte(projectCursorLabel))
	return base64.RawURLEncoding.EncodeToString(append(nonce, sealed...)), nil
}

func (application *projectApplication) decodeProjectCursor(
	raw string,
) (cursorPayload, error) {
	if len(raw) == 0 || len(raw) > 1024 {
		return cursorPayload{}, transport.ErrProjectInvalidCursor
	}
	encoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil || len(encoded) <= application.cursors.NonceSize() {
		return cursorPayload{}, transport.ErrProjectInvalidCursor
	}
	nonce, sealed := encoded[:application.cursors.NonceSize()], encoded[application.cursors.NonceSize():]
	plain, err := application.cursors.Open(nil, nonce, sealed, []byte(projectCursorLabel))
	if err != nil {
		return cursorPayload{}, transport.ErrProjectInvalidCursor
	}
	var payload cursorPayload
	if err := json.Unmarshal(plain, &payload); err != nil ||
		payload.Version != 1 || payload.Scope == "" {
		return cursorPayload{}, transport.ErrProjectInvalidCursor
	}
	return payload, nil
}

var _ transport.ProjectApplication = (*projectApplication)(nil)
