package storage

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// TestFE006dProducedArtifactPathSurvivesTheWrite proves the repository stores
// the path a run wrote content to and reads it back on both artifact reads.
//
// Before migration 000038 this was the defect the whole test exists for:
// RecordArtifact.Path was set by both production callers and the INSERT never
// mentioned the column, so the value was dropped between the caller and the
// database with nothing failing. There were no storage tests over produced
// artifacts at all, which is how a silently discarded field survived.
//
// It is deliberately written so it would fail against the old behaviour rather
// than merely pass against the new: an artifact with no path recorded is
// asserted to read back empty, so a change that hard-coded a path or defaulted
// one would be caught alongside a change that dropped it again.
func TestFE006dProducedArtifactPathSurvivesTheWrite(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 970)
	repositoryID := testRepositoryID(t, 971)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	taskID := mustCreateArtifactTask(t, repositories, projectID, repositoryID, 972)

	const writtenPath = "cmd/generated/main.go"
	recorded, err := repositories.RecordProducedArtifact(ctx, RecordArtifact{
		ProjectID:    projectID,
		RepositoryID: &repositoryID,
		TaskID:       &taskID,
		Type:         "generated-source",
		Path:         writtenPath,
		Content:      []byte("package main\n\nfunc main() {}\n"),
		MediaType:    ArtifactMediaType(writtenPath),
		StorageClass: ArtifactPermanentSemantic,
	})
	if err != nil {
		t.Fatal(err)
	}
	if recorded.Path != writtenPath {
		t.Fatalf("recorded path = %q, want %q", recorded.Path, writtenPath)
	}

	// The returned value could be right while the row is wrong, because the
	// return is built in Go from the input. Only a read proves the write.
	read, err := repositories.GetArtifactContent(ctx, recorded.ID)
	if err != nil {
		t.Fatal(err)
	}
	if read.Path != writtenPath {
		t.Fatalf("read path = %q, want %q from the stored row", read.Path, writtenPath)
	}

	listed, err := repositories.ListTaskArtifacts(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 {
		t.Fatalf("listed = %d artifacts, want the one this task produced: %#v",
			len(listed), listed)
	}
	if listed[0].Path != writtenPath {
		t.Fatalf("listed path = %q, want %q -- a listing that cannot name the "+
			"file is the defect FE-006d was filed for", listed[0].Path, writtenPath)
	}

	// An artifact that is not a file keeps its content and records no path,
	// and must read back as absent rather than as some invented value.
	pathless, err := repositories.RecordProducedArtifact(ctx, RecordArtifact{
		ProjectID:    projectID,
		RepositoryID: &repositoryID,
		TaskID:       &taskID,
		Type:         "run-summary",
		Content:      []byte("the run produced one package"),
		MediaType:    "text/plain",
		StorageClass: ArtifactPermanentEvidence,
	})
	if err != nil {
		t.Fatal(err)
	}
	readPathless, err := repositories.GetArtifactContent(ctx, pathless.ID)
	if err != nil {
		t.Fatal(err)
	}
	if readPathless.Path != "" {
		t.Fatalf("pathless artifact read back path %q, want none stored",
			readPathless.Path)
	}
}

// TestFE006eDeduplicatedContentAcrossTasksGetsPerTaskAttribution supersedes
// the old TestFE006dDeduplicatedContentReportsTheFirstPathRecorded, which
// pinned a limitation rather than a fixed behaviour: RecordProducedArtifact
// deduplicated on (project_id, content_hash) and returned the existing row
// unchanged, so the row kept the task_id and path of whichever task recorded
// those bytes first, and a second task producing byte-identical content got
// no row of its own in ListTaskArtifacts.
//
// FE-006e resolves this with a join table (migration 000041): one immutable
// content row, and a separate per-task attribution naming which task produced
// that content at which path. This test proves the new truth directly rather
// than continuing to assert the old limitation: two different tasks producing
// identical bytes each get their own attribution, their own path, and a
// complete listing that includes it -- and the cross-task refusal on the
// single-artifact read still holds even though the content is shared.
func TestFE006eDeduplicatedContentAcrossTasksGetsPerTaskAttribution(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 975)
	repositoryID := testRepositoryID(t, 976)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	firstTaskID := mustCreateArtifactTask(t, repositories, projectID, repositoryID, 977)
	secondTaskID := mustCreateArtifactTask(t, repositories, projectID, repositoryID, 979)
	strangerTaskID := mustCreateArtifactTask(t, repositories, projectID, repositoryID, 981)

	content := []byte("package shared\n")
	const firstPath = "internal/first/shared.go"
	const secondPath = "internal/second/shared.go"

	first, err := repositories.RecordProducedArtifact(ctx, RecordArtifact{
		ProjectID: projectID, RepositoryID: &repositoryID, TaskID: &firstTaskID,
		Type: "generated-source", Path: firstPath,
		Content: content, MediaType: "text/x-go",
		StorageClass: ArtifactPermanentSemantic,
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := repositories.RecordProducedArtifact(ctx, RecordArtifact{
		ProjectID: projectID, RepositoryID: &repositoryID, TaskID: &secondTaskID,
		Type: "generated-source", Path: secondPath,
		Content: content, MediaType: "text/x-go",
		StorageClass: ArtifactPermanentSemantic,
	})
	if err != nil {
		t.Fatal(err)
	}

	// The content row is shared -- same identity, same immutable bytes -- but
	// each task's own call reports its own path rather than the first task's.
	if second.ID != first.ID {
		t.Fatalf("second record = %v, want the same content row %v as the first",
			second.ID, first.ID)
	}
	if first.Path != firstPath {
		t.Fatalf("first task's recorded path = %q, want %q", first.Path, firstPath)
	}
	if second.Path != secondPath {
		t.Fatalf("second task's recorded path = %q, want its own %q rather than "+
			"the first task's -- this is the defect FE-006e was filed to close",
			second.Path, secondPath)
	}

	// Each task's own listing must be complete: it must include the content it
	// produced even though another task produced the identical bytes first.
	firstListed, err := repositories.ListTaskArtifacts(ctx, firstTaskID)
	if err != nil {
		t.Fatal(err)
	}
	if len(firstListed) != 1 || firstListed[0].Path != firstPath {
		t.Fatalf("first task's listing = %#v, want exactly one artifact at %q",
			firstListed, firstPath)
	}
	secondListed, err := repositories.ListTaskArtifacts(ctx, secondTaskID)
	if err != nil {
		t.Fatal(err)
	}
	if len(secondListed) != 1 || secondListed[0].Path != secondPath {
		t.Fatalf("second task's listing = %#v, want exactly one artifact at %q "+
			"-- a listing omitting deduplicated content is the exact defect this "+
			"ticket exists to close", secondListed, secondPath)
	}
	if secondListed[0].ID != first.ID {
		t.Fatalf("second task's listed artifact id = %v, want the shared content "+
			"row %v", secondListed[0].ID, first.ID)
	}

	// Both owning tasks can read the shared content back with their own path.
	readFirst, err := repositories.GetTaskArtifactContent(ctx, firstTaskID, first.ID)
	if err != nil {
		t.Fatalf("first task's read must succeed: %v", err)
	}
	if readFirst.Path != firstPath {
		t.Fatalf("first task's single read path = %q, want %q", readFirst.Path, firstPath)
	}
	readSecond, err := repositories.GetTaskArtifactContent(ctx, secondTaskID, first.ID)
	if err != nil {
		t.Fatalf("second task's read must succeed: %v", err)
	}
	if readSecond.Path != secondPath {
		t.Fatalf("second task's single read path = %q, want %q", readSecond.Path, secondPath)
	}

	// A task that produced neither copy still gets the cross-task refusal,
	// indistinguishable from a missing artifact, even though the content is
	// shared with two tasks that are allowed to read it.
	if _, err := repositories.GetTaskArtifactContent(ctx, strangerTaskID, first.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("stranger task's read = %v, want ErrNotFound", err)
	}
}

// TestFE006eSameTaskRecordingIdenticalContentTwiceKeepsFirstAttributedPath
// covers the adjacent case the rewritten test above does not: the *same*
// task recording the identical bytes a second time, at a different path --
// a retry, or a task that genuinely writes one file twice. Per-task
// attribution is idempotent on (task, artifact), mirroring the immutability
// the content row already has, so the first path that task recorded for this
// content wins rather than being silently replaced by the second call.
func TestFE006eSameTaskRecordingIdenticalContentTwiceKeepsFirstAttributedPath(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 985)
	repositoryID := testRepositoryID(t, 986)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	taskID := mustCreateArtifactTask(t, repositories, projectID, repositoryID, 987)

	content := []byte("package retried\n")
	first, err := repositories.RecordProducedArtifact(ctx, RecordArtifact{
		ProjectID: projectID, RepositoryID: &repositoryID, TaskID: &taskID,
		Type: "generated-source", Path: "internal/retried/first.go",
		Content: content, MediaType: "text/x-go",
		StorageClass: ArtifactPermanentSemantic,
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := repositories.RecordProducedArtifact(ctx, RecordArtifact{
		ProjectID: projectID, RepositoryID: &repositoryID, TaskID: &taskID,
		Type: "generated-source", Path: "internal/retried/second.go",
		Content: content, MediaType: "text/x-go",
		StorageClass: ArtifactPermanentSemantic,
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != first.ID {
		t.Fatalf("second record = %v, want the deduplicated first row %v",
			second.ID, first.ID)
	}
	if second.Path != "internal/retried/first.go" {
		t.Fatalf("second call's path = %q, want the first path this task "+
			"recorded for this content, not its second call's path",
			second.Path)
	}

	listed, err := repositories.ListTaskArtifacts(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 {
		t.Fatalf("listed = %d artifacts, want one row per (task, artifact) pair "+
			"rather than one per RecordProducedArtifact call: %#v", len(listed), listed)
	}
}

// TestFE006bListTaskArtifactMetadataPageBoundsPagesAndOmitsContent proves the
// bound actually bounds: more artifacts are recorded than the page limit, the
// first page returns exactly the limit plus a continuation cursor, and
// following that cursor reaches every remaining row exactly once. It also
// proves the metadata carries no content and reports the right byte size,
// which is the whole reason this read exists instead of reusing
// ListTaskArtifacts.
//
// Against the prior behaviour this discriminates two ways at once: there was
// no bounded task-scoped metadata read at all (the call would not compile),
// and the existing ListTaskArtifacts has no limit and no cursor, so a naive
// "just add a LIMIT" fix without the OR-tiebreak cursor predicate would either
// skip or repeat rows across pages -- the exact-once reconciliation below
// catches that.
func TestFE006bListTaskArtifactMetadataPageBoundsPagesAndOmitsContent(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 1000)
	repositoryID := testRepositoryID(t, 1001)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	taskID := mustCreateArtifactTask(t, repositories, projectID, repositoryID, 1002)

	const total = 5
	recordedByID := make(map[domain.ArtifactID]RecordArtifact, total)
	for index := 0; index < total; index++ {
		path := fmt.Sprintf("cmd/generated/file_%d.go", index)
		content := []byte(fmt.Sprintf("package generated\n\n// file %d\n// %s\n",
			index, strings.Repeat("x", index*7)))
		input := RecordArtifact{
			ProjectID: projectID, RepositoryID: &repositoryID, TaskID: &taskID,
			Type: "generated-source", Path: path, Content: content,
			MediaType: ArtifactMediaType(path), StorageClass: ArtifactPermanentSemantic,
		}
		recorded, err := repositories.RecordProducedArtifact(ctx, input)
		if err != nil {
			t.Fatal(err)
		}
		recordedByID[recorded.ID] = input
	}

	const limit = 2
	seen := make(map[domain.ArtifactID]bool, total)
	var cursor *ArtifactMetadataCursor
	pages := 0
	for {
		page, err := repositories.ListTaskArtifactMetadataPage(ctx, ListTaskArtifactMetadata{
			TaskID: taskID, Before: cursor, Limit: limit,
		})
		if err != nil {
			t.Fatal(err)
		}
		pages++
		if pages > total {
			t.Fatalf("paging did not terminate after %d pages", pages)
		}
		if cursor == nil && len(page.Artifacts) != limit {
			t.Fatalf("first page = %d artifacts, want the bound %d", len(page.Artifacts), limit)
		}
		if len(page.Artifacts) > limit {
			t.Fatalf("page = %d artifacts, want at most the bound %d", len(page.Artifacts), limit)
		}
		for _, item := range page.Artifacts {
			if seen[item.ID] {
				t.Fatalf("artifact %s returned twice across pages", item.ID)
			}
			seen[item.ID] = true
			input, ok := recordedByID[item.ID]
			if !ok {
				t.Fatalf("page returned artifact %s that was never recorded for this task", item.ID)
			}
			if item.SizeBytes != int64(len(input.Content)) {
				t.Fatalf("artifact %s size = %d, want %d (length of the stored content)",
					item.ID, item.SizeBytes, len(input.Content))
			}
			if item.Path != input.Path {
				t.Fatalf("artifact %s path = %q, want %q", item.ID, item.Path, input.Path)
			}
			if item.Type != input.Type || item.MediaType != input.MediaType ||
				item.StorageClass != input.StorageClass {
				t.Fatalf("artifact %s metadata = %#v, want it to match the recorded input", item.ID, item)
			}
			if item.ProjectID != projectID {
				t.Fatalf("artifact %s project = %v, want %v", item.ID, item.ProjectID, projectID)
			}
		}
		if page.Next == nil {
			break
		}
		cursor = page.Next
	}
	if len(seen) != total {
		t.Fatalf("paged through %d distinct artifacts, want all %d recorded", len(seen), total)
	}
	if pages == 1 {
		t.Fatalf("paging completed in one page with a bound of %d over %d rows -- "+
			"the cursor was never exercised", limit, total)
	}
}

// TestFE006bListTaskArtifactMetadataPageRejectsInvalidLimit is the boundary
// case for the bound itself: a limit outside the page's declared range must
// be refused rather than silently clamped, matching the convention every
// other cursor-paged read in this package already follows.
func TestFE006bListTaskArtifactMetadataPageRejectsInvalidLimit(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 1010)
	repositoryID := testRepositoryID(t, 1011)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	taskID := mustCreateArtifactTask(t, repositories, projectID, repositoryID, 1012)

	if _, err := repositories.ListTaskArtifactMetadataPage(ctx, ListTaskArtifactMetadata{
		TaskID: taskID, Limit: 101,
	}); err == nil {
		t.Fatal("want an error for a limit past the page bound, got nil")
	}
	if _, err := repositories.ListTaskArtifactMetadataPage(ctx, ListTaskArtifactMetadata{
		TaskID: taskID, Limit: -1,
	}); err == nil {
		t.Fatal("want an error for a negative limit, got nil")
	}
	if _, err := repositories.ListTaskArtifactMetadataPage(ctx, ListTaskArtifactMetadata{
		Limit: 10,
	}); err == nil {
		t.Fatal("want an error for a missing task ID, got nil")
	}
}

// TestFE006bGetTaskArtifactContentRefusesAnotherTasksArtifact proves the
// single-artifact read is a refusal, not an empty result, when the artifact
// exists but belongs to a different task -- and that the right task still
// reads the content back. Answering by artifact identity alone would let one
// task read another task's produced output, which is exactly the defect
// FE-006b was filed to close.
func TestFE006bGetTaskArtifactContentRefusesAnotherTasksArtifact(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 1020)
	repositoryID := testRepositoryID(t, 1021)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	ownerTaskID := mustCreateArtifactTask(t, repositories, projectID, repositoryID, 1022)
	strangerTaskID := mustCreateArtifactTask(t, repositories, projectID, repositoryID, 1024)

	const path = "internal/owned/output.go"
	content := []byte("package owned\n")
	owned, err := repositories.RecordProducedArtifact(ctx, RecordArtifact{
		ProjectID: projectID, RepositoryID: &repositoryID, TaskID: &ownerTaskID,
		Type: "generated-source", Path: path, Content: content,
		MediaType: ArtifactMediaType(path), StorageClass: ArtifactPermanentSemantic,
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := repositories.GetTaskArtifactContent(ctx, strangerTaskID, owned.ID); err == nil {
		t.Fatal("want a refusal reading another task's artifact, got nil error")
	} else if !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-task read error = %v, want a typed ErrNotFound refusal, not some other failure", err)
	}

	read, err := repositories.GetTaskArtifactContent(ctx, ownerTaskID, owned.ID)
	if err != nil {
		t.Fatalf("the owning task's read must succeed: %v", err)
	}
	if string(read.Content) != string(content) {
		t.Fatalf("read content = %q, want %q", read.Content, content)
	}
	if read.Path != path {
		t.Fatalf("read path = %q, want %q", read.Path, path)
	}

	unknown, err := domain.NewArtifactID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.GetTaskArtifactContent(ctx, ownerTaskID, unknown); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown artifact error = %v, want ErrNotFound", err)
	}
}

// TestFE006bGetTaskArtifactContentReturnsFullMetadataWithContent proves the
// single-artifact read carries the same descriptive fields the bounded
// listing does -- storage class, byte size, and creation time -- computed by
// SQLite in the same query as the content, rather than requiring a second
// read or a Go-side len() over the blob it just loaded. FE-006c's transport
// handler fills GetTaskArtifactResponse's embedded TaskArtifactSummary from
// exactly this one call.
//
// It also pins the boundary RecordProducedArtifact's own validation
// establishes: content can never be empty-but-present in this table, because
// the write path refuses zero-length content outright, so "empty content"
// and "no artifact" collapse to the same refusal rather than silently storing
// a zero-byte row a reader would have to special-case.
func TestFE006bGetTaskArtifactContentReturnsFullMetadataWithContent(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 1040)
	repositoryID := testRepositoryID(t, 1041)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	taskID := mustCreateArtifactTask(t, repositories, projectID, repositoryID, 1042)

	const path = "internal/summarized/output.go"
	content := []byte("package summarized\n\n// deliberately not tiny\n")
	recorded, err := repositories.RecordProducedArtifact(ctx, RecordArtifact{
		ProjectID: projectID, RepositoryID: &repositoryID, TaskID: &taskID,
		Type: "generated-source", Path: path, Content: content,
		MediaType: ArtifactMediaType(path), StorageClass: ArtifactPermanentEvidence,
	})
	if err != nil {
		t.Fatal(err)
	}

	read, err := repositories.GetTaskArtifactContent(ctx, taskID, recorded.ID)
	if err != nil {
		t.Fatal(err)
	}
	if read.StorageClass != ArtifactPermanentEvidence {
		t.Fatalf("storage class = %q, want %q", read.StorageClass, ArtifactPermanentEvidence)
	}
	if read.SizeBytes != int64(len(content)) {
		t.Fatalf("size = %d, want %d (length of the stored content)", read.SizeBytes, len(content))
	}
	if read.CreatedAt.IsZero() {
		t.Fatal("created-at was not populated on the single-artifact read")
	}
	if string(read.Content) != string(content) {
		t.Fatalf("content = %q, want %q", read.Content, content)
	}

	// Cross-check against the listing's independent query rather than a
	// hard-coded clock value: the two reads must agree on what SQLite holds.
	listed, err := repositories.ListTaskArtifactMetadataPage(ctx, ListTaskArtifactMetadata{
		TaskID: taskID, Limit: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(listed.Artifacts) != 1 {
		t.Fatalf("listed = %d artifacts, want 1", len(listed.Artifacts))
	}
	if !listed.Artifacts[0].CreatedAt.Equal(read.CreatedAt) {
		t.Fatalf("single-read created-at %v disagrees with the listing's %v for the same row",
			read.CreatedAt, listed.Artifacts[0].CreatedAt)
	}
	if listed.Artifacts[0].SizeBytes != read.SizeBytes {
		t.Fatalf("single-read size %d disagrees with the listing's %d for the same row",
			read.SizeBytes, listed.Artifacts[0].SizeBytes)
	}

	// The boundary: zero-length content is refused at the write path, so a
	// reader never has to distinguish "recorded empty" from "recorded absent".
	if _, err := repositories.RecordProducedArtifact(ctx, RecordArtifact{
		ProjectID: projectID, RepositoryID: &repositoryID, TaskID: &taskID,
		Type: "generated-source", Path: "internal/summarized/empty.go",
		Content: []byte{}, MediaType: "text/x-go",
		StorageClass: ArtifactPermanentEvidence,
	}); err == nil {
		t.Fatal("want empty content refused at write time, got nil error")
	}
}

// TestFE006bDeletedArtifactsAreExcludedFromListingAndSingleRead proves a
// soft-deleted artifact disappears from both reads this ticket adds, matching
// the exclusion every other artifact read in this file already applies.
func TestFE006bDeletedArtifactsAreExcludedFromListingAndSingleRead(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 1030)
	repositoryID := testRepositoryID(t, 1031)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	taskID := mustCreateArtifactTask(t, repositories, projectID, repositoryID, 1032)

	const path = "internal/deleted/output.go"
	content := []byte("package deleted\n")
	recorded, err := repositories.RecordProducedArtifact(ctx, RecordArtifact{
		ProjectID: projectID, RepositoryID: &repositoryID, TaskID: &taskID,
		Type: "generated-source", Path: path, Content: content,
		MediaType: ArtifactMediaType(path), StorageClass: ArtifactPermanentSemantic,
	})
	if err != nil {
		t.Fatal(err)
	}

	before, err := repositories.ListTaskArtifactMetadataPage(ctx, ListTaskArtifactMetadata{
		TaskID: taskID, Limit: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(before.Artifacts) != 1 {
		t.Fatalf("before deletion, listed = %d artifacts, want 1", len(before.Artifacts))
	}

	if _, err := repositories.database.sql.ExecContext(ctx,
		`UPDATE artifacts SET deleted_at_unix_micros = created_at_unix_micros WHERE id = ?`,
		recorded.ID,
	); err != nil {
		t.Fatal(err)
	}

	after, err := repositories.ListTaskArtifactMetadataPage(ctx, ListTaskArtifactMetadata{
		TaskID: taskID, Limit: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Artifacts) != 0 {
		t.Fatalf("after deletion, listed = %d artifacts, want the deleted row excluded", len(after.Artifacts))
	}

	if _, err := repositories.GetTaskArtifactContent(ctx, taskID, recorded.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("reading a deleted artifact = %v, want ErrNotFound", err)
	}
}

// mustCreateArtifactTask seeds the thread, settings revision, and task an
// artifact row must reference before it can be recorded against a task.
func mustCreateArtifactTask(
	t *testing.T,
	repositories *Repositories,
	projectID domain.ProjectID,
	repositoryID domain.RepositoryID,
	number int,
) domain.TaskID {
	t.Helper()
	ctx := t.Context()
	threadID := testThreadID(t, number)
	if _, err := repositories.CreateThread(ctx, CreateThread{
		ID:           threadID,
		ProjectID:    projectID,
		RepositoryID: repositoryID,
		Title:        "Artifact fixture",
	}); err != nil {
		t.Fatal(err)
	}
	approval := "artifact-fixture-settings-review"
	revision, err := repositories.CreateSettingsRevision(ctx, CreateSettingsRevision{
		Scope:             SettingsScopeRepository,
		RepositoryID:      &repositoryID,
		ConfigurationJSON: validConfigurationJSON(),
		ApprovalReference: &approval,
		IdempotencyKey:    "artifact-fixture-settings",
	})
	if err != nil {
		t.Fatal(err)
	}
	taskID := testTaskID(t, number+1)
	if _, err := repositories.CreateTask(ctx, CreateTask{
		ID:                taskID,
		ThreadID:          threadID,
		RepositoryID:      repositoryID,
		PolicyPreset:      domain.PolicyPresetBalanced,
		ReasoningEffort:   domain.ReasoningEffortStandard,
		RiskLevel:         domain.RiskLevelRoutine,
		RequiredAssurance: domain.AssuranceLevelRuntimeOnly,
		SettingsRevision:  revision.Revision,
		IdempotencyKey:    "artifact-fixture-task",
	}); err != nil {
		t.Fatal(err)
	}
	return taskID
}
