package coordinator

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
)

// TestFE006cAPageCursorCannotBeReplayedAgainstAnotherTask is the security
// property this adapter exists to hold, and it is not a property the store can
// hold on its own.
//
// The store scopes every read by task, so a caller who asks for task B's page
// gets task B's rows. What it cannot see is that the CURSOR came from task A.
// If the cursor were a plain "created-at plus identity" string, a caller
// holding one legitimately issued page token could feed it to another task's
// listing and page through that task's artifacts from an offset it had no
// business knowing. The cursor is therefore sealed with the task inside it,
// and the scope is checked on the way back in.
//
// This test proves the check by taking a cursor the application genuinely
// issued for one task and offering it, unmodified, for another.
func TestFE006cAPageCursorCannotBeReplayedAgainstAnotherTask(t *testing.T) {
	fixture := newTaskArtifactFixture(t)

	first, err := fixture.application.ListTaskArtifacts(t.Context(),
		transport.ListTaskArtifactsQuery{TaskID: fixture.taskID, Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if !first.HasMore || first.NextCursor == "" {
		t.Fatalf("first page = %#v, want a bounded page with a cursor", first)
	}
	// The cursor must not be a readable offset. A caller who can see the
	// artifact identity inside it learns what the next row is without being
	// allowed to read it.
	if strings.Contains(first.NextCursor, fixture.taskID.String()) {
		t.Fatal("the page cursor exposes the task identity in plain text")
	}

	replayed, err := fixture.application.ListTaskArtifacts(t.Context(),
		transport.ListTaskArtifactsQuery{
			TaskID: fixture.otherTaskID, Cursor: first.NextCursor, Limit: 1,
		})
	if !errors.Is(err, transport.ErrTaskArtifactInvalidCursor) {
		t.Fatalf("replaying task %s's cursor against task %s returned %#v, %v; "+
			"want it refused as an invalid cursor",
			fixture.taskID, fixture.otherTaskID, replayed, err)
	}
}

// TestFE006cATamperedCursorIsRefused proves the cursor is sealed rather than
// merely encoded, so its contents cannot be edited into a different offset.
func TestFE006cATamperedCursorIsRefused(t *testing.T) {
	fixture := newTaskArtifactFixture(t)

	first, err := fixture.application.ListTaskArtifacts(t.Context(),
		transport.ListTaskArtifactsQuery{TaskID: fixture.taskID, Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if first.NextCursor == "" {
		t.Fatal("no cursor was issued to tamper with")
	}
	tampered := "A" + first.NextCursor[1:]
	if tampered == first.NextCursor {
		tampered = "B" + first.NextCursor[1:]
	}
	if _, err := fixture.application.ListTaskArtifacts(t.Context(),
		transport.ListTaskArtifactsQuery{
			TaskID: fixture.taskID, Cursor: tampered, Limit: 1,
		}); !errors.Is(err, transport.ErrTaskArtifactInvalidCursor) {
		t.Fatalf("a tampered cursor returned %v, want it refused", err)
	}
}

// TestFE006cPagingReachesEveryArtifactExactlyOnce proves the cursor walk is
// complete and non-duplicating, which is the claim a reader of the surface
// actually depends on.
func TestFE006cPagingReachesEveryArtifactExactlyOnce(t *testing.T) {
	fixture := newTaskArtifactFixture(t)

	seen := map[string]int{}
	cursor := ""
	for pages := 0; ; pages++ {
		if pages > 10 {
			t.Fatal("paging did not terminate")
		}
		page, err := fixture.application.ListTaskArtifacts(t.Context(),
			transport.ListTaskArtifactsQuery{
				TaskID: fixture.taskID, Cursor: cursor, Limit: 1,
			})
		if err != nil {
			t.Fatal(err)
		}
		for _, record := range page.Artifacts {
			seen[record.ArtifactID.String()]++
			if record.Path == "" {
				t.Fatalf("artifact %s carries no path", record.ArtifactID)
			}
			if record.SizeBytes <= 0 {
				t.Fatalf("artifact %s reports size %d", record.ArtifactID, record.SizeBytes)
			}
		}
		if !page.HasMore {
			break
		}
		cursor = page.NextCursor
	}
	if len(seen) != fixture.artifactCount {
		t.Fatalf("paged over %d artifacts, want %d", len(seen), fixture.artifactCount)
	}
	for id, count := range seen {
		if count != 1 {
			t.Fatalf("artifact %s appeared %d times across pages", id, count)
		}
	}
}

// TestFE006cReadingAnotherTasksArtifactIsRefused proves the single read is
// scoped by task and not by artifact identity alone.
func TestFE006cReadingAnotherTasksArtifactIsRefused(t *testing.T) {
	fixture := newTaskArtifactFixture(t)

	owned, err := fixture.application.ListTaskArtifacts(t.Context(),
		transport.ListTaskArtifactsQuery{TaskID: fixture.taskID, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(owned.Artifacts) == 0 {
		t.Fatal("the fixture recorded no artifacts")
	}
	target := owned.Artifacts[0].ArtifactID

	read, err := fixture.application.GetTaskArtifact(t.Context(), fixture.taskID, target)
	if err != nil {
		t.Fatal(err)
	}
	if len(read.Content) == 0 || read.Summary.StorageClass == "" || read.Summary.CreatedAt.IsZero() {
		t.Fatalf("owning read = %#v, want content and full metadata from one read", read.Summary)
	}

	if _, err := fixture.application.GetTaskArtifact(
		t.Context(), fixture.otherTaskID, target,
	); !errors.Is(err, transport.ErrTaskArtifactNotFound) {
		t.Fatalf("another task read artifact %s and got %v, want not-found", target, err)
	}
}

type taskArtifactFixture struct {
	application   *taskArtifactApplication
	taskID        domain.TaskID
	otherTaskID   domain.TaskID
	artifactCount int
}

// newTaskArtifactFixture builds a real migrated SQLite database holding two
// tasks in one project, one of which produced several files.
func newTaskArtifactFixture(t *testing.T) taskArtifactFixture {
	t.Helper()
	ctx := t.Context()
	database, err := storage.Open(ctx, storage.OpenOptions{
		Path: filepath.Join(t.TempDir(), "artifacts.db"), MaximumConnections: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(context.Background()) })
	if _, err := database.Migrate(ctx, storage.MigrationOptions{
		ApplicationVersion: "task-artifact-test",
	}); err != nil {
		t.Fatal(err)
	}
	repositories, err := storage.NewRepositories(database, nil)
	if err != nil {
		t.Fatal(err)
	}
	bootstrap, err := repositories.EnsureLocalBootstrap(
		ctx, filepath.Join(t.TempDir(), "repo"), strings.Repeat("a", 40), "Artifacts",
	)
	if err != nil {
		t.Fatal(err)
	}
	// Artifacts bind to a task only when that task row exists, so both tasks
	// are real rows rather than invented identities.
	taskID := createArtifactFixtureTask(t, repositories, bootstrap, "owning-task")
	otherTaskID := createArtifactFixtureTask(t, repositories, bootstrap, "other-task")

	files := []struct{ path, content string }{
		{"cmd/generated/main.go", "package main\n\nfunc main() {}\n"},
		{"internal/mean/mean.go", "package mean\n\nfunc Mean() float64 { return 0 }\n"},
		{"internal/mean/mean_test.go", "package mean\n\nimport \"testing\"\n"},
	}
	for _, file := range files {
		repositoryID := bootstrap.RepositoryID
		boundTask := taskID
		if _, err := repositories.RecordProducedArtifact(ctx, storage.RecordArtifact{
			ProjectID: bootstrap.ProjectID, RepositoryID: &repositoryID,
			TaskID: &boundTask, Type: "generated-source", Path: file.path,
			Content:      []byte(file.content),
			MediaType:    storage.ArtifactMediaType(file.path),
			StorageClass: storage.ArtifactPermanentSemantic,
		}); err != nil {
			t.Fatal(err)
		}
	}
	application, err := newTaskArtifactApplication(repositories, strings.Repeat("s", 48))
	if err != nil {
		t.Fatal(err)
	}
	return taskArtifactFixture{
		application: application, taskID: taskID, otherTaskID: otherTaskID,
		artifactCount: len(files),
	}
}

func createArtifactFixtureTask(
	t *testing.T,
	repositories *storage.Repositories,
	bootstrap storage.LocalBootstrap,
	key string,
) domain.TaskID {
	t.Helper()
	id, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	approval := "artifact-fixture-review-" + key
	revision, err := repositories.CreateSettingsRevision(t.Context(), storage.CreateSettingsRevision{
		Scope:             storage.SettingsScopeRepository,
		RepositoryID:      &bootstrap.RepositoryID,
		ConfigurationJSON: `{"policy_preset":"balanced","request_timeout_ms":90000}`,
		ApprovalReference: &approval,
		IdempotencyKey:    "artifact-fixture-settings-" + key,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateTask(t.Context(), storage.CreateTask{
		ID:                id,
		ThreadID:          bootstrap.ThreadID,
		RepositoryID:      bootstrap.RepositoryID,
		PolicyPreset:      domain.PolicyPresetBalanced,
		ReasoningEffort:   domain.ReasoningEffortStandard,
		RiskLevel:         domain.RiskLevelRoutine,
		RequiredAssurance: domain.AssuranceLevelRuntimeOnly,
		SettingsRevision:  revision.Revision,
		IdempotencyKey:    "artifact-fixture-task-" + key,
	}); err != nil {
		t.Fatal(err)
	}
	return id
}
