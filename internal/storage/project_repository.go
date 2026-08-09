package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"codeflux.dev/codeflux/internal/domain"
)

func (repositories *Repositories) CreateProject(
	ctx context.Context,
	input CreateProject,
) (Project, error) {
	if input.ID.IsZero() {
		return Project{}, errors.New("project ID must not be empty")
	}
	if err := validateBounded("project name", input.Name, 255); err != nil {
		return Project{}, err
	}
	now, micros := repositories.timestamp()
	project := Project{
		ID:           input.ID,
		Name:         input.Name,
		MetadataJSON: "{}",
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		_, err := transaction.sql.ExecContext(
			ctx,
			`INSERT INTO projects (
				id, name, created_at_unix_micros, updated_at_unix_micros, revision
			) VALUES (?, ?, ?, ?, 0)`,
			input.ID,
			input.Name,
			micros,
			micros,
		)
		return err
	})
	if err != nil {
		return Project{}, repositoryWriteError("create project", err)
	}
	return project, nil
}

func (repositories *Repositories) GetProject(
	ctx context.Context,
	id domain.ProjectID,
) (Project, error) {
	if id.IsZero() {
		return Project{}, errors.New("project ID must not be empty")
	}
	var (
		project       Project
		description   sql.NullString
		createdMicros int64
		updatedMicros int64
	)
	err := repositories.database.sql.QueryRowContext(
		ctx,
		`SELECT id, name, description, metadata_json,
		        created_at_unix_micros, updated_at_unix_micros, revision
		 FROM projects
		 WHERE id = ? AND deleted_at_unix_micros IS NULL`,
		id,
	).Scan(
		&project.ID,
		&project.Name,
		&description,
		&project.MetadataJSON,
		&createdMicros,
		&updatedMicros,
		&project.Revision,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, typedError(ErrNotFound, "get project", err)
	}
	if err != nil {
		return Project{}, classify("get project", err)
	}
	if description.Valid {
		project.Description = &description.String
	}
	project.CreatedAt = repositoryTime(createdMicros)
	project.UpdatedAt = repositoryTime(updatedMicros)
	return project, nil
}

// RenameProject sets a project's display name after creation (FE-005).
//
// EnsureLocalBootstrap seeds the name once, at bootstrap, from
// filepath.Base of the repository path unless a caller passes one, and
// nothing before this could change it afterwards -- so a project a person
// never got to name stayed that way forever. The name keeps its original
// bound and non-empty requirement; a project with no name is not a
// documented state anywhere else in this store and this call does not
// introduce one.
func (repositories *Repositories) RenameProject(
	ctx context.Context,
	id domain.ProjectID,
	name string,
) error {
	if id.IsZero() {
		return errors.New("project ID must not be empty")
	}
	if err := validateBounded("project name", name, 255); err != nil {
		return err
	}
	_, micros := repositories.timestamp()
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		result, err := transaction.sql.ExecContext(ctx,
			`UPDATE projects
			 SET name = ?, updated_at_unix_micros = ?, revision = revision + 1
			 WHERE id = ? AND deleted_at_unix_micros IS NULL`,
			name, micros, id,
		)
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected != 1 {
			return sql.ErrNoRows
		}
		return nil
	})
	if errors.Is(err, sql.ErrNoRows) {
		return typedError(ErrNotFound, "rename project", err)
	}
	if err != nil {
		return repositoryWriteError("rename project", err)
	}
	return nil
}

// UpdateProjectDescriptionAtRevision is UpdateProjectDescription with an
// expected revision, for the API path (FE-004, FE-005).
//
// `AGENTS.md` requires every mutating application function to define an
// expected revision, and the reason is visible here: two browser tabs open on
// the same project would otherwise last-write-wins each other's description
// silently. A caller that read revision 3 and writes against revision 3 is
// writing over what it actually saw; one holding revision 2 is overwriting a
// change it never read, and is refused with ErrConflict so it can re-read.
//
// It is a separate entry point rather than a parameter on the existing call
// because the in-process bootstrap path has no revision to hold and must not
// be forced to invent one.
func (repositories *Repositories) UpdateProjectDescriptionAtRevision(
	ctx context.Context,
	id domain.ProjectID,
	expectedRevision uint64,
	description *string,
) error {
	if id.IsZero() {
		return errors.New("project ID must not be empty")
	}
	// Zero is deliberately NOT rejected as "no revision supplied": CreateProject
	// inserts revision 0, so a project nobody has written to yet legitimately
	// has that revision and refusing it would make a fresh project's
	// description unwritable. Whether the caller supplied a revision at all is
	// the boundary's question, and the proto's optional field answers it there.
	var value any
	if description != nil {
		if len(*description) > 4000 {
			return errors.New("project description exceeds maximum length")
		}
		value = *description
	}
	_, micros := repositories.timestamp()
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		result, err := transaction.sql.ExecContext(ctx,
			`UPDATE projects
			 SET description = ?, updated_at_unix_micros = ?, revision = revision + 1
			 WHERE id = ? AND revision = ? AND deleted_at_unix_micros IS NULL`,
			value, micros, id, expectedRevision,
		)
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 1 {
			return nil
		}
		// Nothing was updated, and the two reasons are different answers a
		// caller acts on differently: the project is gone, or it moved. They
		// are told apart by a second read rather than reported as one, because
		// "retry after re-reading" and "stop, it does not exist" are not
		// interchangeable advice.
		var present int
		if err := transaction.sql.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM projects
			 WHERE id = ? AND deleted_at_unix_micros IS NULL`, id,
		).Scan(&present); err != nil {
			return err
		}
		if present == 0 {
			return sql.ErrNoRows
		}
		return typedError(ErrConflict, "update project description",
			errors.New("the project changed since it was read"))
	})
	if errors.Is(err, sql.ErrNoRows) {
		return typedError(ErrNotFound, "update project description", err)
	}
	if err != nil {
		if errors.Is(err, ErrConflict) {
			return err
		}
		return repositoryWriteError("update project description", err)
	}
	return nil
}

// UpdateProjectDescription sets or clears a project's description (FE-005).
//
// description is a pointer so the caller can express both directions
// explicitly: nil clears the description back to "nobody has said what
// this project is" (NULL), and a non-nil pointer -- including one pointing
// at an empty string -- records that a description was set, even if it is
// empty. Collapsing those into one write path (say, treating "" as "clear
// it") would make a person who deliberately saved an empty description
// indistinguishable from one who never opened the field, which is the
// exact ambiguity this column exists to remove.
func (repositories *Repositories) UpdateProjectDescription(
	ctx context.Context,
	id domain.ProjectID,
	description *string,
) error {
	if id.IsZero() {
		return errors.New("project ID must not be empty")
	}
	var value any
	if description != nil {
		if len(*description) > 4000 {
			return errors.New("project description exceeds maximum length")
		}
		value = *description
	}
	_, micros := repositories.timestamp()
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		result, err := transaction.sql.ExecContext(ctx,
			`UPDATE projects
			 SET description = ?, updated_at_unix_micros = ?, revision = revision + 1
			 WHERE id = ? AND deleted_at_unix_micros IS NULL`,
			value, micros, id,
		)
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected != 1 {
			return sql.ErrNoRows
		}
		return nil
	})
	if errors.Is(err, sql.ErrNoRows) {
		return typedError(ErrNotFound, "update project description", err)
	}
	if err != nil {
		return repositoryWriteError("update project description", err)
	}
	return nil
}

// UpdateProjectMetadata replaces a project's structured metadata record.
//
// The value is opaque JSON: this store validates that it parses and stays
// under the column's bound, and assigns no meaning to any key inside it.
// FE-005 names what eventually lives here -- validation profile,
// correctness policy, budget, provider -- and explicitly says not to build
// that yet; this call is the generic read/write path the shape needs so a
// later milestone can start writing real keys into it without another
// migration or another storage method.
func (repositories *Repositories) UpdateProjectMetadata(
	ctx context.Context,
	id domain.ProjectID,
	metadataJSON string,
) error {
	if id.IsZero() {
		return errors.New("project ID must not be empty")
	}
	if !json.Valid([]byte(metadataJSON)) {
		return errors.New("project metadata must be valid JSON")
	}
	if len(metadataJSON) > 16384 {
		return errors.New("project metadata exceeds maximum length")
	}
	_, micros := repositories.timestamp()
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		result, err := transaction.sql.ExecContext(ctx,
			`UPDATE projects
			 SET metadata_json = ?, updated_at_unix_micros = ?, revision = revision + 1
			 WHERE id = ? AND deleted_at_unix_micros IS NULL`,
			metadataJSON, micros, id,
		)
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected != 1 {
			return sql.ErrNoRows
		}
		return nil
	})
	if errors.Is(err, sql.ErrNoRows) {
		return typedError(ErrNotFound, "update project metadata", err)
	}
	if err != nil {
		return repositoryWriteError("update project metadata", err)
	}
	return nil
}

func (repositories *Repositories) CreateRepository(
	ctx context.Context,
	input CreateRepository,
) (Repository, error) {
	switch {
	case input.ID.IsZero():
		return Repository{}, errors.New("repository ID must not be empty")
	case input.ProjectID.IsZero():
		return Repository{}, errors.New("project ID must not be empty")
	}
	if err := validateBounded("canonical repository path", input.CanonicalPath, 4096); err != nil {
		return Repository{}, err
	}
	if err := validateBounded("Git identity", input.GitIdentity, 512); err != nil {
		return Repository{}, err
	}
	now, micros := repositories.timestamp()
	repository := Repository{
		ID:            input.ID,
		ProjectID:     input.ProjectID,
		CanonicalPath: input.CanonicalPath,
		GitIdentity:   input.GitIdentity,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		_, err := transaction.sql.ExecContext(
			ctx,
			`INSERT INTO repositories (
				id, project_id, canonical_path, git_identity,
				created_at_unix_micros, updated_at_unix_micros, revision
			) VALUES (?, ?, ?, ?, ?, ?, 0)`,
			input.ID,
			input.ProjectID,
			input.CanonicalPath,
			input.GitIdentity,
			micros,
			micros,
		)
		return err
	})
	if err != nil {
		return Repository{}, repositoryWriteError("create repository", err)
	}
	return repository, nil
}

func (repositories *Repositories) GetRepository(
	ctx context.Context,
	id domain.RepositoryID,
) (Repository, error) {
	if id.IsZero() {
		return Repository{}, errors.New("repository ID must not be empty")
	}
	var (
		repository    Repository
		createdMicros int64
		updatedMicros int64
	)
	err := repositories.database.sql.QueryRowContext(
		ctx,
		`SELECT id, project_id, canonical_path, git_identity,
		        created_at_unix_micros, updated_at_unix_micros, revision
		 FROM repositories
		 WHERE id = ? AND deleted_at_unix_micros IS NULL`,
		id,
	).Scan(
		&repository.ID,
		&repository.ProjectID,
		&repository.CanonicalPath,
		&repository.GitIdentity,
		&createdMicros,
		&updatedMicros,
		&repository.Revision,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Repository{}, typedError(ErrNotFound, "get repository", err)
	}
	if err != nil {
		return Repository{}, classify("get repository", err)
	}
	repository.CreatedAt = repositoryTime(createdMicros)
	repository.UpdatedAt = repositoryTime(updatedMicros)
	return repository, nil
}

// UpdateRepositoryGitIdentity resynchronises the stored Git identity to a
// revision actually observed for this repository (AUDIT-011b).
//
// EnsureLocalBootstrap binds git_identity once, at first open, and nothing
// updated it after that: a task's worktree is created from whatever HEAD is
// current at launch time, which drifts from the bootstrap-time value the
// moment the canonical repository gains a single commit. Context selection
// later insists the two match exactly, so every launch after the first
// degraded to the worktree-listing fallback. The caller that actually
// resolves a live revision — task_run_launcher.go's resolveWorktree — is
// expected to call this immediately after, so the column reflects the
// revision the run's own worktree was created from rather than a value from
// whenever the repository happened to be opened.
func (repositories *Repositories) UpdateRepositoryGitIdentity(
	ctx context.Context,
	id domain.RepositoryID,
	gitIdentity string,
) error {
	if id.IsZero() {
		return errors.New("repository ID must not be empty")
	}
	if err := validateBounded("Git identity", gitIdentity, 512); err != nil {
		return err
	}
	_, micros := repositories.timestamp()
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		result, err := transaction.sql.ExecContext(ctx,
			`UPDATE repositories
			 SET git_identity = ?, updated_at_unix_micros = ?, revision = revision + 1
			 WHERE id = ? AND deleted_at_unix_micros IS NULL`,
			gitIdentity, micros, id,
		)
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected != 1 {
			return sql.ErrNoRows
		}
		return nil
	})
	if errors.Is(err, sql.ErrNoRows) {
		return typedError(ErrNotFound, "update repository git identity", err)
	}
	if err != nil {
		return repositoryWriteError("update repository git identity", err)
	}
	return nil
}

func repositoryWriteError(operation string, err error) error {
	switch repositoryConstraintKind(err) {
	case ErrConflict:
		return typedError(ErrConflict, operation, err)
	case ErrConstraint:
		return typedError(ErrConstraint, operation, err)
	}
	return classify(operation, err)
}

// MaximumRepositoryPage bounds one page of repositories.
//
// A list with no bound is a list that eventually returns everything at once,
// which for a workspace picker means a page that takes longer to render the
// longer somebody has used the product.
//
// This is the sole declaration of the bound. It used to be declared a second
// time, independently, in internal/transport/workspace_service.go, on the
// theory that the store's copy protects the database and the transport
// layer's copy decides whether a page told the caller everything -- two
// different questions that happened to share a number. They are not
// different questions: whatever this store will hand back in one page *is*
// whether a page told the caller everything, so a second declaration could
// only ever drift from this one, never legitimately disagree with it.
// Per AGENTS.md's transport rule -- handlers are limited to authentication,
// validation, conversion, application-service delegation, and safe error
// mapping, not domain arithmetic -- the bound belongs at the innermost layer
// that enforces it, and the transport layer now takes HasMore from
// RepositoryPage below instead of recomputing it from a constant of its own.
const MaximumRepositoryPage = 200

// RepositoryPage is one page of repositories together with the facts a
// caller needs to know whether the page is trustworthy.
//
// Without these facts a caller cannot tell an exhaustive list from a
// truncated one: a limit silently rewritten to MaximumRepositoryPage looks
// identical to a limit the caller actually asked for, and a full page looks
// identical whether or not another repository exists beyond it.
type RepositoryPage struct {
	Repositories []Repository
	// RequestedLimit is the limit the caller passed in, unmodified.
	RequestedLimit int
	// AppliedLimit is the limit actually used to build this page, after
	// clamping a non-positive or over-bound request to MaximumRepositoryPage.
	AppliedLimit int
	// Clamped reports whether RequestedLimit exceeded MaximumRepositoryPage
	// and was silently rewritten down to it. A non-positive RequestedLimit is
	// not "clamped" in this sense -- the caller asked for nothing specific,
	// rather than asking for more than it was given.
	Clamped bool
	// HasMore reports whether at least one repository beyond this page
	// exists. It is established by requesting one row past AppliedLimit and
	// checking whether it came back, not inferred from the page happening to
	// be full -- a database holding exactly AppliedLimit repositories fills
	// the page without there being anything more.
	HasMore bool
}

// ListRepositories returns the repositories a workspace picker can offer.
//
// Ordering is by canonical path rather than by creation time: a person
// choosing a repository is looking for a name they know, not for the one they
// added most recently.
func (repositories *Repositories) ListRepositories(
	ctx context.Context,
	limit int,
) (RepositoryPage, error) {
	requested := limit
	applied := limit
	clamped := false
	if applied <= 0 {
		applied = MaximumRepositoryPage
	} else if applied > MaximumRepositoryPage {
		applied = MaximumRepositoryPage
		clamped = true
	}
	// One extra row is requested beyond the applied limit so HasMore is
	// known rather than guessed: a page that comes back full because the
	// database holds exactly one more row than that would otherwise be
	// indistinguishable from a page that came back full because the
	// database holds thousands more.
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT id, project_id, canonical_path, git_identity,
		        created_at_unix_micros, updated_at_unix_micros, revision
		 FROM repositories
		 WHERE deleted_at_unix_micros IS NULL
		 ORDER BY canonical_path, id
		 LIMIT ?`,
		applied+1,
	)
	if err != nil {
		return RepositoryPage{}, classify("list repositories", err)
	}
	defer rows.Close()

	listed := make([]Repository, 0, applied+1)
	for rows.Next() {
		var (
			repository    Repository
			createdMicros int64
			updatedMicros int64
		)
		if err := rows.Scan(
			&repository.ID, &repository.ProjectID, &repository.CanonicalPath,
			&repository.GitIdentity, &createdMicros, &updatedMicros, &repository.Revision,
		); err != nil {
			return RepositoryPage{}, classify("list repositories", err)
		}
		repository.CreatedAt = repositoryTime(createdMicros)
		repository.UpdatedAt = repositoryTime(updatedMicros)
		listed = append(listed, repository)
	}
	if err := rows.Err(); err != nil {
		return RepositoryPage{}, classify("list repositories", err)
	}
	hasMore := len(listed) > applied
	if hasMore {
		listed = listed[:applied]
	}
	return RepositoryPage{
		Repositories:   listed,
		RequestedLimit: requested,
		AppliedLimit:   applied,
		Clamped:        clamped,
		HasMore:        hasMore,
	}, nil
}

// ProjectCursor is an exclusive stable cursor over descending creation
// order, following the ArtifactMetadataCursor precedent
// (internal/storage/artifact_repository.go).
type ProjectCursor struct {
	CreatedAt time.Time
	ID        domain.ProjectID
}

// ListProjects declares one bounded, cursor-paged project listing.
type ListProjects struct {
	Before *ProjectCursor
	Limit  int
}

// ProjectCounts carries the per-project counts a listing row needs to be
// worth reading (FE-004): repositories, threads, tasks, artifacts,
// registered atoms, and memory artifacts. Every count is a SQL COUNT(*)
// against an indexed, project-scoped (or, for tasks, thread-scoped) column
// -- ListProjectsPage never loads the rows themselves to produce these
// numbers.
type ProjectCounts struct {
	Repositories    int64
	Threads         int64
	Tasks           int64
	Artifacts       int64
	RegisteredAtoms int64
	MemoryArtifacts int64
}

// ProjectSummary is one project together with the counts a listing row
// needs.
type ProjectSummary struct {
	Project Project
	Counts  ProjectCounts
}

// ProjectSummaryPage carries one stable page and an optional exclusive next
// cursor, following the ArtifactMetadataPage precedent.
type ProjectSummaryPage struct {
	Projects []ProjectSummary
	Next     *ProjectCursor
}

// ListProjectSummaries returns a bounded, cursor-paged, newest-first page of
// projects with their per-project counts (FE-004, FE-005).
//
// The limit is refused rather than clamped when it is out of range, the
// same choice ListTaskArtifactMetadataPage makes and for the same reason:
// FE-009 is the record of what a silently rewritten limit costs a caller
// who never finds out its request was changed, and a second silent clamp
// here would repeat exactly that.
//
// Each count is a correlated scalar subquery rather than a join with a
// GROUP BY, so a project with zero rows in a given table reports 0 rather
// than being dropped from the page entirely -- an INNER JOIN across six
// one-to-many relations would multiply row counts against each other or
// require six LEFT JOINs and a great deal more Go-side aggregation for the
// same result. Every subquery filters on a column that already leads an
// existing index (000042's migration comment names them), so this stays a
// bounded, indexed read: PageInfo-style paging bounds the number of
// projects considered, and each count is an index range scan, never a
// table scan or a loaded row set.
// projectSummarySelect is the one place the summary's columns and counts are
// written.
//
// The listing and the single read share it rather than each spelling out six
// correlated subqueries, so the numbers a detail view shows and the numbers a
// listing row shows cannot drift apart -- which is exactly how a duplicated
// bound went wrong in ListRepositories (FE-009), and is not worth repeating
// here with six expressions instead of one constant.
const projectSummarySelect = `SELECT
		projects.id, projects.name, projects.description, projects.metadata_json,
		projects.created_at_unix_micros, projects.updated_at_unix_micros, projects.revision,
		(SELECT COUNT(*) FROM repositories
		  WHERE repositories.project_id = projects.id
		    AND repositories.deleted_at_unix_micros IS NULL) AS repository_count,
		(SELECT COUNT(*) FROM threads
		  WHERE threads.project_id = projects.id
		    AND threads.deleted_at_unix_micros IS NULL) AS thread_count,
		(SELECT COUNT(*) FROM tasks
		  JOIN threads ON threads.id = tasks.thread_id
		  WHERE threads.project_id = projects.id) AS task_count,
		(SELECT COUNT(*) FROM artifacts
		  WHERE artifacts.project_id = projects.id
		    AND artifacts.deleted_at_unix_micros IS NULL) AS artifact_count,
		-- Counted the same way the atoms page counts them: DISTINCT atoms
		-- carrying admitted documentation.
		--
		-- This counted valid rows in atom_names, which is the naming lane, and
		-- nothing in the run pipeline writes one -- only the catalog seeder
		-- does. So a project that had produced and documented four atoms
		-- reported "0 atoms" on its listing row while the atoms page beside it
		-- read "4 documented atoms". Two surfaces, two definitions of the word,
		-- contradicting each other on screen.
		(SELECT COUNT(DISTINCT atom_documentation_revisions.atom_id)
		   FROM atom_documentation_revisions
		  WHERE atom_documentation_revisions.project_id = projects.id
		    AND atom_documentation_revisions.validation_status = 'admitted')
		  AS registered_atom_count,
		(SELECT COUNT(*) FROM memory_artifacts
		  WHERE memory_artifacts.project_id = projects.id
		    AND memory_artifacts.deleted_at_unix_micros IS NULL) AS memory_artifact_count
	 FROM projects`

// scanProjectSummary reads one row of projectSummarySelect.
func scanProjectSummary(scan func(...any) error) (ProjectSummary, error) {
	var (
		item          ProjectSummary
		description   sql.NullString
		createdMicros int64
		updatedMicros int64
	)
	if err := scan(
		&item.Project.ID, &item.Project.Name, &description, &item.Project.MetadataJSON,
		&createdMicros, &updatedMicros, &item.Project.Revision,
		&item.Counts.Repositories, &item.Counts.Threads, &item.Counts.Tasks,
		&item.Counts.Artifacts, &item.Counts.RegisteredAtoms, &item.Counts.MemoryArtifacts,
	); err != nil {
		return ProjectSummary{}, err
	}
	if description.Valid {
		item.Project.Description = &description.String
	}
	item.Project.CreatedAt = repositoryTime(createdMicros)
	item.Project.UpdatedAt = repositoryTime(updatedMicros)
	return item, nil
}

// GetProjectSummary reads one project together with the same counts a listing
// row carries (FE-004).
//
// It goes through projectSummarySelect rather than a second hand-written query
// so a detail view and a listing row can never disagree about how many threads
// a project holds.
func (repositories *Repositories) GetProjectSummary(
	ctx context.Context,
	id domain.ProjectID,
) (ProjectSummary, error) {
	if id.IsZero() {
		return ProjectSummary{}, errors.New("project ID must not be empty")
	}
	row := repositories.database.sql.QueryRowContext(ctx,
		projectSummarySelect+`
		 WHERE projects.id = ? AND projects.deleted_at_unix_micros IS NULL`, id)
	summary, err := scanProjectSummary(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return ProjectSummary{}, typedError(ErrNotFound, "get project summary", err)
	}
	if err != nil {
		return ProjectSummary{}, classify("get project summary", err)
	}
	return summary, nil
}

func (repositories *Repositories) ListProjectSummaries(
	ctx context.Context,
	input ListProjects,
) (ProjectSummaryPage, error) {
	if input.Limit == 0 {
		input.Limit = 50
	}
	if input.Limit < 1 || input.Limit > 100 {
		return ProjectSummaryPage{}, errors.New(
			"project listing limit must be between 1 and 100")
	}
	query := projectSummarySelect + `
		 WHERE projects.deleted_at_unix_micros IS NULL`
	arguments := []any{}
	if input.Before != nil {
		if input.Before.ID.IsZero() || input.Before.CreatedAt.IsZero() {
			return ProjectSummaryPage{}, errors.New(
				"project listing cursor must be complete")
		}
		micros := input.Before.CreatedAt.UTC().UnixMicro()
		query += ` AND (
			projects.created_at_unix_micros < ?
			OR (projects.created_at_unix_micros = ? AND projects.id < ?)
		)`
		arguments = append(arguments, micros, micros, input.Before.ID)
	}
	query += ` ORDER BY projects.created_at_unix_micros DESC, projects.id DESC LIMIT ?`
	arguments = append(arguments, input.Limit+1)

	rows, err := repositories.database.sql.QueryContext(ctx, query, arguments...)
	if err != nil {
		return ProjectSummaryPage{}, classify("list project summaries", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]ProjectSummary, 0, input.Limit+1)
	for rows.Next() {
		item, err := scanProjectSummary(rows.Scan)
		if err != nil {
			return ProjectSummaryPage{}, classify("scan project summary", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return ProjectSummaryPage{}, classify("iterate project summaries", err)
	}

	page := ProjectSummaryPage{Projects: items}
	if len(items) > input.Limit {
		page.Projects = items[:input.Limit]
		last := page.Projects[len(page.Projects)-1].Project
		page.Next = &ProjectCursor{CreatedAt: last.CreatedAt, ID: last.ID}
	}
	return page, nil
}
