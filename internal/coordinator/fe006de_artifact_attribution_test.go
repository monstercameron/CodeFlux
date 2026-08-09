package coordinator

import (
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
)

// TestFE006deASecondTasksIdenticalFileIsStillItsOwnProducedWork is the claim
// FE-006e's filing said the surface could not make.
//
// RecordProducedArtifact dedupes content on (project_id, content_hash) and
// returns the existing row unchanged, so before migration 000041 the row kept
// the task_id of whichever task recorded those bytes first. A later task that
// produced a byte-identical file got no row of its own, and a task-scoped
// listing for that task omitted the file entirely -- which on a project where
// rung after rung regenerates similar programs is the common case, not the edge
// case. "What did this run produce" was answerable only for content no earlier
// run in the project had produced.
//
// This drives the production application, not the store, because the surface a
// person reads is what the ticket is about. Both tasks must see the file, each
// at its own path, and the content row must still be shared -- de-duplication
// is the property being preserved, not the one being removed.
func TestFE006deASecondTasksIdenticalFileIsStillItsOwnProducedWork(t *testing.T) {
	ctx := t.Context()
	fixture := newArtifactAttributionFixture(t)

	shared := "package main\n\nfunc main() { println(42) }\n"
	firstStored := fixture.record(t, fixture.firstTask, "cmd/first/main.go", shared)
	secondStored := fixture.record(t, fixture.secondTask, "cmd/second/main.go", shared)

	// One content row, because the bytes are identical. If this ever produces
	// two identities the de-duplication FE-006e was careful to keep has been
	// traded away rather than worked around.
	if firstStored.ID != secondStored.ID {
		t.Fatalf("identical content produced two artifact rows, %s and %s; "+
			"content addressing was removed rather than joined against",
			firstStored.ID, secondStored.ID)
	}

	firstPage, err := fixture.application.ListTaskArtifacts(ctx,
		transport.ListTaskArtifactsQuery{TaskID: fixture.firstTask, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	secondPage, err := fixture.application.ListTaskArtifacts(ctx,
		transport.ListTaskArtifactsQuery{TaskID: fixture.secondTask, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}

	// The defect, stated as an assertion: the second task's listing was empty.
	if len(secondPage.Artifacts) != 1 {
		t.Fatalf("the second task's listing holds %d artifact(s), want 1; a task "+
			"that produced a byte-identical file is missing from its own "+
			"produced-work listing", len(secondPage.Artifacts))
	}
	if len(firstPage.Artifacts) != 1 {
		t.Fatalf("the first task's listing holds %d artifact(s), want 1",
			len(firstPage.Artifacts))
	}

	// FE-006d: each task's row names the path THAT task wrote it to. A shared
	// content row can hold only one path, so a listing keyed on it would show
	// the second task the first task's filename -- which is worse than showing
	// none, because a reader cannot tell it is wrong.
	if got := firstPage.Artifacts[0].Path; got != "cmd/first/main.go" {
		t.Errorf("the first task's path = %q, want cmd/first/main.go", got)
	}
	if got := secondPage.Artifacts[0].Path; got != "cmd/second/main.go" {
		t.Errorf("the second task's path = %q, want cmd/second/main.go", got)
	}

	// And the single read answers for the asking task, at that task's path,
	// with the shared content.
	read, err := fixture.application.GetTaskArtifact(
		ctx, fixture.secondTask, secondStored.ID)
	if err != nil {
		t.Fatal(err)
	}
	if read.Summary.Path != "cmd/second/main.go" {
		t.Errorf("the second task's single read reports path %q, want cmd/second/main.go",
			read.Summary.Path)
	}
	if string(read.Content) != shared {
		t.Errorf("the second task read %q, want the shared content", string(read.Content))
	}
}

// TestFE006dTheRecordedPathSurvivesToTheSurface is the narrow FE-006d claim,
// separated from FE-006e's join so a failure names which of the two broke.
//
// RecordArtifact.Path was set by both production callers and written by
// neither: the artifacts table had no path column, so the INSERT silently
// dropped the field whose own doc comment says it is kept so an artifact can be
// matched back to the file it is a version of. Nothing failed; the value simply
// disappeared, and a panel listing "the files a run wrote" could not name a
// file.
func TestFE006dTheRecordedPathSurvivesToTheSurface(t *testing.T) {
	ctx := t.Context()
	fixture := newArtifactAttributionFixture(t)

	written := map[string]string{
		"cmd/generated/main.go":      "package main\n\nfunc main() {}\n",
		"internal/stat/stat.go":      "package stat\n\nfunc Mean() float64 { return 0 }\n",
		"internal/stat/stat_test.go": "package stat\n\nimport \"testing\"\n",
	}
	for path, content := range written {
		fixture.record(t, fixture.firstTask, path, content)
	}

	page, err := fixture.application.ListTaskArtifacts(ctx,
		transport.ListTaskArtifactsQuery{TaskID: fixture.firstTask, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Artifacts) != len(written) {
		t.Fatalf("listed %d artifacts, want %d", len(page.Artifacts), len(written))
	}
	seen := map[string]bool{}
	for _, record := range page.Artifacts {
		if record.Path == "" {
			t.Fatalf("artifact %s reached the surface with no path; a listing of "+
				"generated-source rows distinguished by nothing readable is the "+
				"defect FE-006d exists to remove", record.ArtifactID)
		}
		if _, ok := written[record.Path]; !ok {
			t.Fatalf("artifact %s reports path %q, which was never written",
				record.ArtifactID, record.Path)
		}
		if seen[record.Path] {
			t.Fatalf("path %q appeared twice in one listing", record.Path)
		}
		seen[record.Path] = true
	}
}

// TestFE006eATaskThatProducedNothingStillListsNothing guards the obvious way to
// pass the tests above: attributing every artifact in the project to every
// task. A task that produced nothing must still say so.
func TestFE006eATaskThatProducedNothingStillListsNothing(t *testing.T) {
	ctx := t.Context()
	fixture := newArtifactAttributionFixture(t)

	fixture.record(t, fixture.firstTask, "cmd/first/main.go", "package main\n")

	page, err := fixture.application.ListTaskArtifacts(ctx,
		transport.ListTaskArtifactsQuery{TaskID: fixture.secondTask, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Artifacts) != 0 {
		t.Fatalf("a task that produced nothing lists %d artifact(s); the join "+
			"attributes work to tasks that did not do it", len(page.Artifacts))
	}
	if page.HasMore {
		t.Error("an empty listing reported more to come")
	}
}

type artifactAttributionFixture struct {
	repositories *storage.Repositories
	application  *taskArtifactApplication
	bootstrap    storage.LocalBootstrap
	firstTask    domain.TaskID
	secondTask   domain.TaskID
}

func newArtifactAttributionFixture(t *testing.T) artifactAttributionFixture {
	t.Helper()
	ctx := t.Context()
	database, err := storage.Open(ctx, storage.OpenOptions{
		Path: filepath.Join(t.TempDir(), "attribution.db"), MaximumConnections: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(t.Context()) })
	if _, err := database.Migrate(ctx, storage.MigrationOptions{
		ApplicationVersion: "fe006de-attribution-test",
	}); err != nil {
		t.Fatal(err)
	}
	repositories, err := storage.NewRepositories(database, nil)
	if err != nil {
		t.Fatal(err)
	}
	bootstrap, err := repositories.EnsureLocalBootstrap(
		ctx, filepath.Join(t.TempDir(), "repo"), strings.Repeat("b", 40), "Attribution")
	if err != nil {
		t.Fatal(err)
	}
	application, err := newTaskArtifactApplication(repositories, strings.Repeat("k", 48))
	if err != nil {
		t.Fatal(err)
	}
	return artifactAttributionFixture{
		repositories: repositories,
		application:  application,
		bootstrap:    bootstrap,
		firstTask:    createArtifactFixtureTask(t, repositories, bootstrap, "attribution-first"),
		secondTask:   createArtifactFixtureTask(t, repositories, bootstrap, "attribution-second"),
	}
}

func (fixture artifactAttributionFixture) record(
	t *testing.T, taskID domain.TaskID, path, content string,
) storage.Artifact {
	t.Helper()
	repositoryID := fixture.bootstrap.RepositoryID
	boundTask := taskID
	stored, err := fixture.repositories.RecordProducedArtifact(
		t.Context(), storage.RecordArtifact{
			ProjectID: fixture.bootstrap.ProjectID, RepositoryID: &repositoryID,
			TaskID: &boundTask, Type: "generated-source", Path: path,
			Content:      []byte(content),
			MediaType:    storage.ArtifactMediaType(path),
			StorageClass: storage.ArtifactPermanentSemantic,
		})
	if err != nil {
		t.Fatal(err)
	}
	return stored
}
