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

	"codeflux.dev/codeflux/internal/domain"
)

// ArtifactStorageClass is how long one artifact is worth keeping.
//
// The classes are a closed set because retention is a policy decision rather
// than a per-caller preference: evidence for a review outlives scratch output
// from a failed attempt, and something has to be able to sweep the difference.
type ArtifactStorageClass string

const (
	// ArtifactPermanentSemantic is content that carries meaning about the
	// project — the source a run produced, kept because it is the answer to
	// "what did it actually write".
	ArtifactPermanentSemantic ArtifactStorageClass = "permanent-semantic"
	// ArtifactPermanentEvidence supports a review decision.
	ArtifactPermanentEvidence ArtifactStorageClass = "permanent-evidence"
	// ArtifactBoundedFailure is failure output, kept briefly to diagnose.
	ArtifactBoundedFailure ArtifactStorageClass = "bounded-failure"
)

func (value ArtifactStorageClass) valid() bool {
	switch value {
	case ArtifactPermanentSemantic, ArtifactPermanentEvidence,
		ArtifactBoundedFailure:
		return true
	default:
		return false
	}
}

// RecordArtifact stores one piece of content a run produced.
type RecordArtifact struct {
	ProjectID    domain.ProjectID
	RepositoryID *domain.RepositoryID
	TaskID       *domain.TaskID
	// Type says what this content is, in the product's own words rather than a
	// file extension: "generated-source" is a different thing from "diff" even
	// when both are text.
	Type string
	// Path is where the content lives in the repository, kept so an artifact
	// can be matched back to the file it is a version of.
	//
	// It is repository-relative. An empty path is accepted and stored as NULL:
	// not every artifact is a file, and refusing the record would lose content
	// over a label.
	Path string
	// Content is already redacted. The column is named sanitized_content
	// because storing raw model or repository output would put whatever
	// happened to be in the worktree into the database unfiltered.
	Content      []byte
	MediaType    string
	StorageClass ArtifactStorageClass
}

// Artifact is one stored piece of produced content.
type Artifact struct {
	ID          domain.ArtifactID
	ProjectID   domain.ProjectID
	Type        string
	ContentHash string
	Version     uint64
	MediaType   string
	Content     []byte
	// Path is the repository-relative file this content was written to, and is
	// empty for an artifact that is not a file and for every row recorded
	// before migration 000038 stored it. A reader must distinguish "no path
	// recorded" from a path it can display rather than rendering both as
	// blank.
	Path string
	// StorageClass, SizeBytes, and CreatedAt carry the same descriptive fields
	// ListTaskArtifactMetadataPage reports, so a single-artifact read can fill
	// a transport response that embeds a summary alongside content without a
	// second round trip. Only GetTaskArtifactContent populates them today;
	// GetArtifactContent, ListTaskArtifacts, and findArtifactByContent leave
	// them zero because none of their callers need them yet, not because the
	// values do not exist on the row.
	StorageClass ArtifactStorageClass
	SizeBytes    int64
	CreatedAt    time.Time
}

// RecordProducedArtifact stores what a run wrote, so the work survives the
// worktree.
//
// A run's output lived only as files in a temporary worktree: correct while
// the run was happening and gone afterwards, which left the database able to
// say a file was written and unable to say what was in it. Content is stored
// once per project and hash — the same file written twice is one artifact, not
// two — and the row is immutable, so a later version never overwrites the
// evidence of an earlier one.
func (repositories *Repositories) RecordProducedArtifact(
	ctx context.Context,
	input RecordArtifact,
) (Artifact, error) {
	if repositories == nil || repositories.database == nil {
		return Artifact{}, errors.New("repositories are unavailable")
	}
	if err := validateRecordArtifact(input); err != nil {
		return Artifact{}, err
	}
	digest := sha256.Sum256(input.Content)
	contentHash := hex.EncodeToString(digest[:])

	var stored Artifact
	err := repositories.database.RunInTransaction(
		ctx,
		func(transaction *Transaction) error {
			artifact, err := recordArtifactWithinTransaction(
				ctx, repositories, transaction, input, contentHash)
			if err != nil {
				return err
			}
			stored = artifact
			return nil
		},
	)
	if err != nil {
		return Artifact{}, err
	}
	return stored, nil
}

// recordArtifactWithinTransaction is RecordProducedArtifact's body, factored
// out so a caller that already owns a transaction -- the queued writer's batch
// (PIPE-169a) -- records an artifact the same way rather than through a second
// copy of this logic that could drift from it.
//
// It takes the already-computed content hash because the caller may need it
// before the write, and recomputing a SHA-256 of the same bytes twice is work
// nobody needs done.
func recordArtifactWithinTransaction(
	ctx context.Context,
	repositories *Repositories,
	transaction *Transaction,
	input RecordArtifact,
	contentHash string,
) (Artifact, error) {
	// Content addressing makes the content row idempotent for free:
	// recording the same bytes for the same project twice reuses the
	// first content row rather than accumulating a row per attempt.
	existing, found, err := findArtifactByContent(
		ctx, transaction, input.ProjectID, contentHash)
	if err != nil {
		return Artifact{}, err
	}
	var artifact Artifact
	if found {
		artifact = existing
	} else {
		id, err := domain.NewArtifactID()
		if err != nil {
			return Artifact{}, err
		}
		_, micros := repositories.timestamp()
		if _, err := transaction.sql.ExecContext(
			ctx,
			`INSERT INTO artifacts (
				id, project_id, repository_id, task_id, artifact_type,
				immutable_version, content_hash, media_type, storage_class,
				sanitized_content, created_at_unix_micros,
				repository_relative_path
			) VALUES (?, ?, ?, ?, ?, 1, ?, ?, ?, ?, ?, ?)`,
			id, input.ProjectID, nullableRepositoryID(input.RepositoryID),
			nullableTaskID(input.TaskID), input.Type,
			contentHash, input.MediaType, string(input.StorageClass),
			input.Content, micros, nullableArtifactPath(input.Path),
		); err != nil {
			return Artifact{}, repositoryWriteError("record artifact", err)
		}
		artifact = Artifact{
			ID: id, ProjectID: input.ProjectID, Type: input.Type,
			ContentHash: contentHash, Version: 1,
			MediaType: input.MediaType, Content: input.Content,
			Path: input.Path,
		}
	}
	// Per-task attribution is recorded independent of whether the
	// content row above is new or was deduplicated from an earlier
	// task's identical bytes (FE-006e). Two tasks producing the same
	// bytes now each get their own row naming their own path; a task
	// recorded with no TaskID (not every artifact belongs to one)
	// leaves the content row's own first-recorded path as the answer,
	// since there is no task to attribute it to.
	if input.TaskID != nil {
		attributedPath, err := recordArtifactTaskAttribution(
			ctx, repositories, transaction, artifact.ID, *input.TaskID,
			input.Path)
		if err != nil {
			return Artifact{}, err
		}
		artifact.Path = attributedPath
	}
	return artifact, nil
}

// recordArtifactTaskAttribution records that one task produced one piece of
// content at one path, separately from the content row itself.
//
// The insert is idempotent per (task, artifact): a caller that records the
// same content for the same task a second time — a retry, or a task that
// legitimately writes the same file twice — keeps the path first attributed
// to that pair rather than overwriting it, mirroring the immutability the
// content row already has. It returns the path now on record for this task,
// which is what a caller must report back rather than assuming its own input
// won a race it did not know it was in.
func recordArtifactTaskAttribution(
	ctx context.Context,
	repositories *Repositories,
	transaction *Transaction,
	artifactID domain.ArtifactID,
	taskID domain.TaskID,
	path string,
) (string, error) {
	_, micros := repositories.timestamp()
	if _, err := transaction.sql.ExecContext(
		ctx,
		`INSERT INTO artifact_task_attributions (
			artifact_id, task_id, repository_relative_path, created_at_unix_micros
		) VALUES (?, ?, ?, ?)
		ON CONFLICT (task_id, artifact_id) DO NOTHING`,
		artifactID, taskID, nullableArtifactPath(path), micros,
	); err != nil {
		return "", repositoryWriteError("record artifact task attribution", err)
	}
	var recordedPath sql.NullString
	if err := transaction.sql.QueryRowContext(
		ctx,
		`SELECT repository_relative_path FROM artifact_task_attributions
		 WHERE task_id = ? AND artifact_id = ?`,
		taskID, artifactID,
	).Scan(&recordedPath); err != nil {
		return "", classify("read artifact task attribution", err)
	}
	return recordedPath.String, nil
}

// GetArtifactContent reads back what a run produced.
func (repositories *Repositories) GetArtifactContent(
	ctx context.Context,
	id domain.ArtifactID,
) (Artifact, error) {
	var (
		artifact Artifact
		content  []byte
		path     sql.NullString
	)
	err := repositories.database.sql.QueryRowContext(
		ctx,
		`SELECT id, project_id, artifact_type, content_hash, immutable_version,
			media_type, sanitized_content, repository_relative_path
		 FROM artifacts WHERE id = ? AND deleted_at_unix_micros IS NULL`,
		id,
	).Scan(&artifact.ID, &artifact.ProjectID, &artifact.Type,
		&artifact.ContentHash, &artifact.Version, &artifact.MediaType, &content,
		&path)
	if errors.Is(err, sql.ErrNoRows) {
		return Artifact{}, typedError(ErrNotFound, "read artifact", err)
	}
	if err != nil {
		return Artifact{}, classify("read artifact", err)
	}
	artifact.Content = content
	artifact.Path = path.String
	return artifact, nil
}

// ListTaskArtifacts returns everything one task produced, newest first.
//
// This reads through artifact_task_attributions rather than artifacts.task_id
// directly (FE-006e), so a task that produced content byte-identical to an
// earlier task's still appears here with its own path, rather than being
// omitted because the content row's task_id names whichever task recorded
// those bytes first. A row recorded before migration 000041 has exactly one
// attribution, backfilled from its own task_id and path, so single-task data
// predating the join reads identically through it.
func (repositories *Repositories) ListTaskArtifacts(
	ctx context.Context,
	taskID domain.TaskID,
) ([]Artifact, error) {
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT a.id, a.project_id, a.artifact_type, a.content_hash,
			a.immutable_version, a.media_type, a.sanitized_content,
			t.repository_relative_path
		 FROM artifact_task_attributions t
		 JOIN artifacts a ON a.id = t.artifact_id
		 WHERE t.task_id = ? AND a.deleted_at_unix_micros IS NULL
		 ORDER BY t.created_at_unix_micros DESC, t.artifact_id`,
		taskID,
	)
	if err != nil {
		return nil, classify("list task artifacts", err)
	}
	defer func() { _ = rows.Close() }()
	var artifacts []Artifact
	for rows.Next() {
		var (
			artifact Artifact
			content  []byte
			path     sql.NullString
		)
		if err := rows.Scan(&artifact.ID, &artifact.ProjectID, &artifact.Type,
			&artifact.ContentHash, &artifact.Version, &artifact.MediaType,
			&content, &path); err != nil {
			return nil, classify("scan task artifact", err)
		}
		artifact.Content = content
		artifact.Path = path.String
		artifacts = append(artifacts, artifact)
	}
	return artifacts, rows.Err()
}

// ArtifactMetadataCursor is an exclusive stable cursor over descending
// creation order.
type ArtifactMetadataCursor struct {
	CreatedAt time.Time
	ID        domain.ArtifactID
}

// ListTaskArtifactMetadata declares bounded task-scoped artifact metadata
// pagination.
type ListTaskArtifactMetadata struct {
	TaskID domain.TaskID
	Before *ArtifactMetadataCursor
	Limit  int
}

// ArtifactMetadata is one produced artifact's descriptive row without its
// content, sized from the stored bytes rather than by reading them.
type ArtifactMetadata struct {
	ID           domain.ArtifactID
	ProjectID    domain.ProjectID
	Type         string
	MediaType    string
	StorageClass ArtifactStorageClass
	// SizeBytes is measured with SQLite's length() over the stored blob rather
	// than by loading the blob into Go, which is the whole point of this read:
	// a listing that has to fetch every row's content to report its size has
	// not actually avoided the unbounded read it exists to replace.
	SizeBytes   int64
	ContentHash string
	Version     uint64
	Path        string
	CreatedAt   time.Time
}

// ArtifactMetadataPage carries one stable page and an optional exclusive next
// cursor.
type ArtifactMetadataPage struct {
	Artifacts []ArtifactMetadata
	Next      *ArtifactMetadataCursor
}

// ListTaskArtifactMetadataPage returns a bounded, cursor-paged, newest-first
// page of one task's artifact metadata, without their content.
//
// This exists alongside the unbounded ListTaskArtifacts rather than replacing
// it: ListTaskArtifacts has one production caller
// (internal/coordinator/agent_stage_delivery.go) outside this package's
// ownership, so its signature is left alone here and the unbounded read is a
// follow-up migration, not this change. A caller about to expose task
// artifacts over RPC — FE-006c — should call this one instead.
func (repositories *Repositories) ListTaskArtifactMetadataPage(
	ctx context.Context,
	input ListTaskArtifactMetadata,
) (ArtifactMetadataPage, error) {
	if input.TaskID.IsZero() {
		return ArtifactMetadataPage{}, errors.New("task ID must not be empty")
	}
	if input.Limit == 0 {
		input.Limit = 50
	}
	if input.Limit < 1 || input.Limit > 100 {
		return ArtifactMetadataPage{}, errors.New(
			"artifact metadata page limit must be between 1 and 100")
	}
	// Reads through artifact_task_attributions rather than artifacts.task_id
	// directly, for the same reason ListTaskArtifacts does (FE-006e): content
	// deduplicated from an earlier task must still page for this task, under
	// this task's own path and this task's own attribution ordering.
	query := `SELECT a.id, a.project_id, a.artifact_type, a.media_type,
			a.storage_class, length(a.sanitized_content), a.content_hash,
			a.immutable_version, t.repository_relative_path,
			t.created_at_unix_micros
		 FROM artifact_task_attributions t
		 JOIN artifacts a ON a.id = t.artifact_id
		 WHERE t.task_id = ? AND a.deleted_at_unix_micros IS NULL`
	arguments := []any{input.TaskID}
	if input.Before != nil {
		if input.Before.ID.IsZero() || input.Before.CreatedAt.IsZero() {
			return ArtifactMetadataPage{}, errors.New(
				"artifact metadata cursor must be complete")
		}
		micros := input.Before.CreatedAt.UTC().UnixMicro()
		query += ` AND (
			t.created_at_unix_micros < ?
			OR (t.created_at_unix_micros = ? AND t.artifact_id < ?)
		)`
		arguments = append(arguments, micros, micros, input.Before.ID)
	}
	query += ` ORDER BY t.created_at_unix_micros DESC, t.artifact_id DESC LIMIT ?`
	arguments = append(arguments, input.Limit+1)
	rows, err := repositories.database.sql.QueryContext(ctx, query, arguments...)
	if err != nil {
		return ArtifactMetadataPage{}, classify("list task artifact metadata", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]ArtifactMetadata, 0, input.Limit+1)
	for rows.Next() {
		var (
			item          ArtifactMetadata
			storageClass  string
			path          sql.NullString
			createdMicros int64
		)
		if err := rows.Scan(&item.ID, &item.ProjectID, &item.Type, &item.MediaType,
			&storageClass, &item.SizeBytes, &item.ContentHash, &item.Version,
			&path, &createdMicros); err != nil {
			return ArtifactMetadataPage{}, classify("scan task artifact metadata", err)
		}
		item.StorageClass = ArtifactStorageClass(storageClass)
		item.Path = path.String
		item.CreatedAt = repositoryTime(createdMicros)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return ArtifactMetadataPage{}, classify("iterate task artifact metadata", err)
	}
	page := ArtifactMetadataPage{Artifacts: items}
	if len(items) > input.Limit {
		page.Artifacts = items[:input.Limit]
		last := page.Artifacts[len(page.Artifacts)-1]
		page.Next = &ArtifactMetadataCursor{CreatedAt: last.CreatedAt, ID: last.ID}
	}
	return page, nil
}

// GetTaskArtifactContent reads back one artifact with its content, scoped to
// the task that must own it.
//
// The task ID is part of the WHERE clause rather than checked after the read:
// answering by artifact identity alone would let a caller holding any
// artifact ID read another task's output by guessing or enumerating IDs, so a
// mismatch has to look identical to "no such artifact" rather than revealing
// that the row exists under a different owner. Since migration 000041 the
// scope check is against artifact_task_attributions rather than
// artifacts.task_id, so this also refuses correctly for content two tasks
// both produced: a stranger task still gets no attribution row to join
// against, and the owning task's own path comes back rather than whichever
// task's path was recorded first.
func (repositories *Repositories) GetTaskArtifactContent(
	ctx context.Context,
	taskID domain.TaskID,
	artifactID domain.ArtifactID,
) (Artifact, error) {
	if taskID.IsZero() {
		return Artifact{}, errors.New("task ID must not be empty")
	}
	if artifactID.IsZero() {
		return Artifact{}, errors.New("artifact ID must not be empty")
	}
	var (
		artifact      Artifact
		content       []byte
		path          sql.NullString
		storageClass  string
		createdMicros int64
	)
	err := repositories.database.sql.QueryRowContext(
		ctx,
		`SELECT a.id, a.project_id, a.artifact_type, a.content_hash,
			a.immutable_version, a.media_type, a.storage_class,
			length(a.sanitized_content), t.created_at_unix_micros,
			a.sanitized_content, t.repository_relative_path
		 FROM artifact_task_attributions t
		 JOIN artifacts a ON a.id = t.artifact_id
		 WHERE t.artifact_id = ? AND t.task_id = ?
			AND a.deleted_at_unix_micros IS NULL`,
		artifactID, taskID,
	).Scan(&artifact.ID, &artifact.ProjectID, &artifact.Type,
		&artifact.ContentHash, &artifact.Version, &artifact.MediaType,
		&storageClass, &artifact.SizeBytes, &createdMicros, &content,
		&path)
	if errors.Is(err, sql.ErrNoRows) {
		return Artifact{}, typedError(ErrNotFound, "read task artifact", err)
	}
	if err != nil {
		return Artifact{}, classify("read task artifact", err)
	}
	artifact.Content = content
	artifact.Path = path.String
	artifact.StorageClass = ArtifactStorageClass(storageClass)
	artifact.CreatedAt = repositoryTime(createdMicros)
	return artifact, nil
}

// findArtifactByContent looks for content this project already stored.
func findArtifactByContent(
	ctx context.Context,
	transaction *Transaction,
	projectID domain.ProjectID,
	contentHash string,
) (Artifact, bool, error) {
	var (
		artifact Artifact
		content  []byte
		path     sql.NullString
	)
	err := transaction.sql.QueryRowContext(
		ctx,
		`SELECT id, project_id, artifact_type, content_hash, immutable_version,
			media_type, sanitized_content, repository_relative_path
		 FROM artifacts
		 WHERE project_id = ? AND content_hash = ?
		 ORDER BY immutable_version DESC LIMIT 1`,
		projectID, contentHash,
	).Scan(&artifact.ID, &artifact.ProjectID, &artifact.Type,
		&artifact.ContentHash, &artifact.Version, &artifact.MediaType, &content,
		&path)
	if errors.Is(err, sql.ErrNoRows) {
		return Artifact{}, false, nil
	}
	if err != nil {
		return Artifact{}, false, classify("find artifact by content", err)
	}
	artifact.Content = content
	// The path returned is the one recorded first for this content, which is
	// not necessarily the path the current caller asked to record. That is the
	// deduplication limitation FE-006e owns; reporting the stored path is the
	// honest answer, and inventing the caller's path here would make the
	// return value disagree with the row.
	artifact.Path = path.String
	return artifact, true, nil
}

// validateRecordArtifact refuses content nobody could interpret later.
func validateRecordArtifact(input RecordArtifact) error {
	switch {
	case input.ProjectID.IsZero():
		return errors.New("an artifact must belong to a project")
	case len(input.Content) == 0:
		return errors.New("an empty artifact records nothing")
	case !input.StorageClass.valid():
		return fmt.Errorf("artifact storage class %q is not one this store keeps",
			input.StorageClass)
	}
	if err := validateBounded("artifact type", input.Type, 255); err != nil {
		return err
	}
	// The path is bounded rather than required. A caller that has no path has
	// content worth keeping anyway, and the column accepts NULL for exactly
	// that case; a caller with an unusable path is a different matter, because
	// storing it would put a value past the column's own CHECK and fail the
	// write at the driver with a message about a constraint rather than about
	// the field.
	if input.Path != "" {
		if err := validateBounded("artifact path", input.Path, 4096); err != nil {
			return err
		}
	}
	return validateBounded("artifact media type", input.MediaType, 255)
}

// nullableArtifactPath stores an absent path as NULL rather than as an empty
// string.
//
// The distinction is load-bearing for a reader: NULL means this artifact never
// recorded a path -- either it is not a file, or it predates migration 000038 --
// and an empty string would make that indistinguishable from a path somebody
// stored badly.
func nullableArtifactPath(value string) any {
	if value == "" {
		return nil
	}
	return value
}

// ArtifactMediaType names what one produced file holds.
//
// It is derived from the path rather than sniffed, because the path is what
// the run declared it was writing and a wrong guess here would mislabel
// evidence rather than merely displaying it oddly.
func ArtifactMediaType(path string) string {
	switch {
	case strings.HasSuffix(path, ".go"):
		return "text/x-go"
	case strings.HasSuffix(path, ".md"):
		return "text/markdown"
	case strings.HasSuffix(path, ".json"):
		return "application/json"
	case strings.HasSuffix(path, ".sql"):
		return "application/sql"
	case strings.HasSuffix(path, ".yaml"), strings.HasSuffix(path, ".yml"):
		return "application/yaml"
	default:
		return "text/plain"
	}
}

// maximumProducedFileScan bounds one sweep over a project's produced files.
//
// A 250-rung ladder had produced 2,180 Go artifacts by its thirty-sixth rung,
// so the ceiling must sit well above that to be useful, and must exist so it
// cannot grow without limit. A sweep that hits it reports truncation rather
// than presenting a prefix as the whole.
const maximumProducedFileScan = 20000

// ListProducedFiles returns every file a PROJECT has produced, newest first.
//
// It is scoped by project and not by repository on purpose: artifacts are
// recorded against the project, a repository belongs to one, and a listing
// keyed on anything looser would show one project's work on another's page.
//
// It exists because the checkout answers a different question. /code used to
// render the canonical path at git HEAD, which for an agent-run project is the
// seed fixture and nothing else -- `carryOut` never accepts a task change, so
// no generated file is ever committed to any branch. The produced files are in
// SQLite, which docs/plan.md makes the authoritative store, and this reads them.
func (repositories *Repositories) ListProducedFiles(
	ctx context.Context,
	projectID domain.ProjectID,
	limit int,
) ([]Artifact, error) {
	if limit < 1 || limit > maximumProducedFileScan {
		limit = maximumProducedFileScan
	}
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT id, project_id, artifact_type, content_hash, immutable_version,
			media_type, sanitized_content, repository_relative_path
		 FROM artifacts
		 WHERE project_id = ?
		   AND deleted_at_unix_micros IS NULL
		   AND repository_relative_path IS NOT NULL
		   AND sanitized_content IS NOT NULL
		 ORDER BY created_at_unix_micros DESC, id
		 LIMIT ?`,
		projectID, limit,
	)
	if err != nil {
		return nil, classify("list produced files", err)
	}
	defer func() { _ = rows.Close() }()
	var artifacts []Artifact
	for rows.Next() {
		var (
			artifact Artifact
			content  []byte
			path     sql.NullString
		)
		if err := rows.Scan(&artifact.ID, &artifact.ProjectID, &artifact.Type,
			&artifact.ContentHash, &artifact.Version, &artifact.MediaType,
			&content, &path); err != nil {
			return nil, classify("scan produced file", err)
		}
		artifact.Content = content
		artifact.Path = path.String
		artifacts = append(artifacts, artifact)
	}
	return artifacts, rows.Err()
}

// ListProjectSourceArtifacts returns the source a project has produced before.
//
// It is the registry a later run searches before rebuilding something the
// project already owns. The bound is a caller's, because a search over every
// artifact a long-lived project ever produced would cost more than the rebuild
// it is trying to avoid.
func (repositories *Repositories) ListProjectSourceArtifactsExcludingTask(
	ctx context.Context,
	projectID domain.ProjectID,
	exclude domain.TaskID,
	limit int,
) ([]Artifact, error) {
	if limit < 1 || limit > 1000 {
		limit = 200
	}
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT id, project_id, artifact_type, content_hash, immutable_version,
			media_type, sanitized_content, repository_relative_path
		 FROM artifacts
		 WHERE project_id = ? AND media_type = 'text/x-go'
		   AND deleted_at_unix_micros IS NULL
		   AND (task_id IS NULL OR task_id != ?)
		 ORDER BY created_at_unix_micros DESC, id
		 LIMIT ?`,
		projectID, exclude, limit,
	)
	if err != nil {
		return nil, classify("list project source artifacts", err)
	}
	defer func() { _ = rows.Close() }()
	var artifacts []Artifact
	for rows.Next() {
		var (
			artifact Artifact
			content  []byte
			path     sql.NullString
		)
		if err := rows.Scan(&artifact.ID, &artifact.ProjectID, &artifact.Type,
			&artifact.ContentHash, &artifact.Version, &artifact.MediaType,
			&content, &path); err != nil {
			return nil, classify("scan project source artifact", err)
		}
		artifact.Content = content
		artifact.Path = path.String
		artifacts = append(artifacts, artifact)
	}
	return artifacts, rows.Err()
}
