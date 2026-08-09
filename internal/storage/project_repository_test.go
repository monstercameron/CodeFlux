package storage

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// createRepositoryFixtures creates one project holding count repositories at
// distinct canonical paths, ordered so their canonical-path ordering matches
// creation order (fixture-N sorts before fixture-N+1 lexicographically up to
// 4 digits, which is more than this file ever needs).
func createRepositoryFixtures(t *testing.T, repositories *Repositories, count int) []Repository {
	t.Helper()
	ctx := context.Background()
	projectID, err := domain.NewProjectID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateProject(ctx, CreateProject{
		ID: projectID, Name: "fixture project",
	}); err != nil {
		t.Fatal(err)
	}
	created := make([]Repository, 0, count)
	for index := 0; index < count; index++ {
		repositoryID, err := domain.NewRepositoryID()
		if err != nil {
			t.Fatal(err)
		}
		repository, err := repositories.CreateRepository(ctx, CreateRepository{
			ID:            repositoryID,
			ProjectID:     projectID,
			CanonicalPath: fmt.Sprintf("/fixtures/repo-%04d", index),
			GitIdentity:   fmt.Sprintf("%040d", index),
		})
		if err != nil {
			t.Fatal(err)
		}
		created = append(created, repository)
	}
	return created
}

func TestListRepositoriesReturnsNothingAgainstAnEmptyDatabase(t *testing.T) {
	repositories := openTestRepositories(t)
	page, err := repositories.ListRepositories(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Repositories) != 0 {
		t.Fatalf("listed %d repositories against an empty database, want 0", len(page.Repositories))
	}
	if page.HasMore {
		t.Error("an empty database reported more repositories to come")
	}
	if page.Clamped {
		t.Error("a zero limit against an empty database was reported as clamped")
	}
}

func TestListRepositoriesExactlyAtTheBoundReportsNoMore(t *testing.T) {
	// This is the exactly-at-the-bound case FE-009 names: a database holding
	// precisely MaximumRepositoryPage repositories must not report more to
	// come merely because the page came back full.
	repositories := openTestRepositories(t)
	createRepositoryFixtures(t, repositories, MaximumRepositoryPage)

	page, err := repositories.ListRepositories(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Repositories) != MaximumRepositoryPage {
		t.Fatalf("listed %d repositories, want exactly the bound %d",
			len(page.Repositories), MaximumRepositoryPage)
	}
	if page.HasMore {
		t.Error("a database holding exactly the bound reported more repositories to come; " +
			"this is the defect FE-009 files: HasMore inferred from a full page rather than known")
	}
}

func TestListRepositoriesOneOverTheBoundReportsMore(t *testing.T) {
	// The boundary neighbor of the previous test: one repository past the
	// bound must flip HasMore, proving the check discriminates rather than
	// always returning false.
	repositories := openTestRepositories(t)
	createRepositoryFixtures(t, repositories, MaximumRepositoryPage+1)

	page, err := repositories.ListRepositories(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Repositories) != MaximumRepositoryPage {
		t.Fatalf("listed %d repositories, want the page capped at the bound %d",
			len(page.Repositories), MaximumRepositoryPage)
	}
	if !page.HasMore {
		t.Error("a database holding one repository past the bound reported no more to come")
	}
}

func TestListRepositoriesClampsAnOverLimitRequestAndSaysSo(t *testing.T) {
	// A caller asking for more than MaximumRepositoryPage is answered with
	// the bound, and must be able to tell its request was rewritten rather
	// than discover it only by counting the rows it got back.
	repositories := openTestRepositories(t)
	createRepositoryFixtures(t, repositories, 3)

	page, err := repositories.ListRepositories(context.Background(), MaximumRepositoryPage+1)
	if err != nil {
		t.Fatal(err)
	}
	if page.RequestedLimit != MaximumRepositoryPage+1 {
		t.Errorf("RequestedLimit = %d, want the caller's own request preserved",
			page.RequestedLimit)
	}
	if page.AppliedLimit != MaximumRepositoryPage {
		t.Errorf("AppliedLimit = %d, want the clamped bound %d",
			page.AppliedLimit, MaximumRepositoryPage)
	}
	if !page.Clamped {
		t.Error("a request for one more than the bound was not reported as clamped")
	}
}

func TestListRepositoriesAtExactlyTheBoundIsNotClamped(t *testing.T) {
	// The boundary neighbor of the previous test: asking for exactly the
	// bound is an honest request, not a rewritten one.
	repositories := openTestRepositories(t)
	createRepositoryFixtures(t, repositories, 3)

	page, err := repositories.ListRepositories(context.Background(), MaximumRepositoryPage)
	if err != nil {
		t.Fatal(err)
	}
	if page.AppliedLimit != MaximumRepositoryPage {
		t.Errorf("AppliedLimit = %d, want %d", page.AppliedLimit, MaximumRepositoryPage)
	}
	if page.Clamped {
		t.Error("a request for exactly the bound was reported as clamped")
	}
}

func TestListRepositoriesZeroLimitUsesTheDefaultWithoutClaimingAClamp(t *testing.T) {
	// A non-positive limit means "the caller asked for nothing specific," not
	// "the caller asked for more than it was given." Reporting it as clamped
	// would tell a caller that never made a numeric request that its request
	// was rewritten.
	repositories := openTestRepositories(t)
	createRepositoryFixtures(t, repositories, 3)

	page, err := repositories.ListRepositories(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if page.AppliedLimit != MaximumRepositoryPage {
		t.Errorf("AppliedLimit = %d, want the default bound %d",
			page.AppliedLimit, MaximumRepositoryPage)
	}
	if page.Clamped {
		t.Error("a zero (unspecified) limit was reported as clamped")
	}

	negative, err := repositories.ListRepositories(context.Background(), -5)
	if err != nil {
		t.Fatal(err)
	}
	if negative.Clamped {
		t.Error("a negative (unspecified) limit was reported as clamped")
	}
}

func TestListRepositoriesUnderTheBoundReportsNoMore(t *testing.T) {
	repositories := openTestRepositories(t)
	createRepositoryFixtures(t, repositories, 2)

	page, err := repositories.ListRepositories(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Repositories) != 2 {
		t.Fatalf("listed %d repositories, want 2", len(page.Repositories))
	}
	if page.HasMore {
		t.Error("a page well under the bound and under the database's own count reported more")
	}
	if page.Clamped {
		t.Error("a request under the bound was reported as clamped")
	}
}

// --- FE-005 / FE-004: description, rename, and bounded project listing ---
//
// These use openTestRepositories directly: 000042_project_description_and_
// metadata.sql landed in migrations.Catalog by the time this test ran
// (verified with `go run ./cmd/codeflux-dev migration-check`, which passed),
// so no separate raw-apply helper is needed here.

// bootstrapTestProject creates one project (with its automatic repository,
// workspace, thread and session) at a distinct synthetic canonical path,
// mirroring seedMultiProjectFixture's use of EnsureLocalBootstrap without
// any filesystem, git or worker involvement.
func bootstrapTestProject(t *testing.T, repositories *Repositories, label string) LocalBootstrap {
	t.Helper()
	root := t.TempDir()
	identity := strings.Repeat("a", 40)
	scope, err := repositories.EnsureLocalBootstrap(
		context.Background(),
		filepath.Join(root, label, "repo"),
		identity,
		"",
	)
	if err != nil {
		t.Fatalf("bootstrap project %s: %v", label, err)
	}
	return scope
}

// TestFE005DescriptionDistinguishesAbsentFromEmpty proves the load-bearing
// distinction: a project nobody has ever described (NULL) and a project
// somebody described as nothing (a stored empty string) must not collapse
// into the same read.
func TestFE005DescriptionDistinguishesAbsentFromEmpty(t *testing.T) {
	t.Parallel()
	repositories := openTestRepositories(t)
	scope := bootstrapTestProject(t, repositories, "absent-vs-empty")

	fresh, err := repositories.GetProject(t.Context(), scope.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Description != nil {
		t.Fatalf("newly bootstrapped project description = %#v, want nil", fresh.Description)
	}

	empty := ""
	if err := repositories.UpdateProjectDescription(t.Context(), scope.ProjectID, &empty); err != nil {
		t.Fatal(err)
	}
	described, err := repositories.GetProject(t.Context(), scope.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	if described.Description == nil {
		t.Fatal("project described as empty read back as nil (never described)")
	}
	if *described.Description != "" {
		t.Fatalf("described.Description = %q, want empty string", *described.Description)
	}

	if err := repositories.UpdateProjectDescription(t.Context(), scope.ProjectID, nil); err != nil {
		t.Fatal(err)
	}
	cleared, err := repositories.GetProject(t.Context(), scope.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	if cleared.Description != nil {
		t.Fatalf("cleared.Description = %#v, want nil", cleared.Description)
	}
}

// TestFE005DescriptionAndRenameRoundTrip proves a project can be renamed
// and given a real (non-empty) description after creation -- neither was
// possible before this change: the name was fixed at bootstrap and there
// was no description column at all.
func TestFE005DescriptionAndRenameRoundTrip(t *testing.T) {
	t.Parallel()
	repositories := openTestRepositories(t)
	scope := bootstrapTestProject(t, repositories, "round-trip")

	if err := repositories.RenameProject(t.Context(), scope.ProjectID, "Renamed Project"); err != nil {
		t.Fatal(err)
	}
	description := "The service that reconciles ledger entries."
	if err := repositories.UpdateProjectDescription(t.Context(), scope.ProjectID, &description); err != nil {
		t.Fatal(err)
	}
	metadata := `{"note":"placeholder shape, no defaults live here yet"}`
	if err := repositories.UpdateProjectMetadata(t.Context(), scope.ProjectID, metadata); err != nil {
		t.Fatal(err)
	}

	got, err := repositories.GetProject(t.Context(), scope.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Renamed Project" {
		t.Fatalf("got.Name = %q, want %q", got.Name, "Renamed Project")
	}
	if got.Description == nil || *got.Description != description {
		t.Fatalf("got.Description = %#v, want %q", got.Description, description)
	}
	if got.MetadataJSON != metadata {
		t.Fatalf("got.MetadataJSON = %q, want %q", got.MetadataJSON, metadata)
	}
	// EnsureLocalBootstrap inserts a project at revision 1 (unlike CreateProject,
	// which starts at 0), so three subsequent writes land at 4.
	if got.Revision != 4 {
		t.Fatalf("got.Revision = %d, want 4 (bootstrap at 1, then rename + description + metadata)", got.Revision)
	}

	if err := repositories.UpdateProjectMetadata(t.Context(), scope.ProjectID, "not json"); err == nil {
		t.Fatal("UpdateProjectMetadata accepted invalid JSON")
	}

	missing := testProjectID(t, 90210)
	if err := repositories.RenameProject(t.Context(), missing, "Nobody"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rename of missing project err = %v, want ErrNotFound", err)
	}
}

// TestFE005ListProjectSummariesCountsIncludingZeroCase proves the six
// per-project counts a listing row needs are correct, including the case
// where a project has nothing beyond its automatic repository and thread.
func TestFE005ListProjectSummariesCountsIncludingZeroCase(t *testing.T) {
	t.Parallel()
	repositories := openTestRepositories(t)
	ctx := t.Context()

	empty := bootstrapTestProject(t, repositories, "zero-case")

	populated := bootstrapTestProject(t, repositories, "populated")
	task, err := repositories.CreateTask(ctx, CreateTask{
		ID:                testTaskID(t, 50001),
		ThreadID:          populated.ThreadID,
		RepositoryID:      populated.RepositoryID,
		PolicyPreset:      domain.PolicyPresetBalanced,
		ReasoningEffort:   domain.ReasoningEffortStandard,
		RiskLevel:         domain.RiskLevelRoutine,
		RequiredAssurance: domain.AssuranceLevelRuntimeOnly,
		IdempotencyKey:    "fe005-counts-task",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.RecordProducedArtifact(ctx, RecordArtifact{
		ProjectID:    populated.ProjectID,
		RepositoryID: &populated.RepositoryID,
		TaskID:       &task.ID,
		Type:         "generated-source",
		Path:         "cmd/generated/main.go",
		Content:      []byte("package main\n\nfunc main() {}\n"),
		MediaType:    "text/x-go",
		StorageClass: ArtifactPermanentSemantic,
	}); err != nil {
		t.Fatal(err)
	}
	insertTestAtomName(t, repositories, populated.ProjectID, 1)
	insertTestMemoryArtifact(t, repositories, populated.ProjectID, 1)

	page, err := repositories.ListProjectSummaries(ctx, ListProjects{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	byID := map[domain.ProjectID]ProjectSummary{}
	for _, summary := range page.Projects {
		byID[summary.Project.ID] = summary
	}

	emptySummary, found := byID[empty.ProjectID]
	if !found {
		t.Fatalf("zero-case project not present in listing")
	}
	wantEmpty := ProjectCounts{Repositories: 1, Threads: 1, Tasks: 0, Artifacts: 0, RegisteredAtoms: 0, MemoryArtifacts: 0}
	if emptySummary.Counts != wantEmpty {
		t.Fatalf("zero-case counts = %#v, want %#v", emptySummary.Counts, wantEmpty)
	}

	populatedSummary, found := byID[populated.ProjectID]
	if !found {
		t.Fatalf("populated project not present in listing")
	}
	wantPopulated := ProjectCounts{Repositories: 1, Threads: 1, Tasks: 1, Artifacts: 1, RegisteredAtoms: 1, MemoryArtifacts: 1}
	if populatedSummary.Counts != wantPopulated {
		t.Fatalf("populated counts = %#v, want %#v", populatedSummary.Counts, wantPopulated)
	}
}

// TestFE005ListProjectSummariesPagesBoundedWithoutDuplicates proves the
// listing is bounded per page and walks completely, with no project seen
// twice and none skipped, across a page size well below the fixture count
// so the cursor is exercised more than once.
func TestFE005ListProjectSummariesPagesBoundedWithoutDuplicates(t *testing.T) {
	t.Parallel()
	repositories := openTestRepositories(t)
	const count = 7
	const pageSize = 2

	want := make(map[domain.ProjectID]bool, count)
	for index := 0; index < count; index++ {
		scope := bootstrapTestProject(t, repositories, fmt.Sprintf("page-%02d", index))
		want[scope.ProjectID] = true
	}

	seen := map[domain.ProjectID]bool{}
	var cursor *ProjectCursor
	pages := 0
	for {
		pages++
		if pages > count {
			t.Fatalf("listing did not terminate after %d pages", pages)
		}
		page, err := repositories.ListProjectSummaries(t.Context(), ListProjects{
			Before: cursor,
			Limit:  pageSize,
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Projects) > pageSize {
			t.Fatalf("page returned %d projects, limit was %d", len(page.Projects), pageSize)
		}
		for _, summary := range page.Projects {
			id := summary.Project.ID
			if seen[id] {
				t.Fatalf("project %s listed twice across pages", id)
			}
			seen[id] = true
		}
		if page.Next == nil {
			break
		}
		cursor = page.Next
	}

	if len(seen) != len(want) {
		t.Fatalf("listing walked %d projects, want %d", len(seen), len(want))
	}
	for id := range want {
		if !seen[id] {
			t.Fatalf("project %s never appeared in any page", id)
		}
	}

	if _, err := repositories.ListProjectSummaries(t.Context(), ListProjects{Limit: 0}); err != nil {
		t.Fatalf("default limit rejected: %v", err)
	}
	if _, err := repositories.ListProjectSummaries(t.Context(), ListProjects{Limit: 101}); err == nil {
		t.Fatal("ListProjectSummaries accepted a limit above the bound instead of refusing it")
	}
}

func insertTestAtomName(t *testing.T, repositories *Repositories, projectID domain.ProjectID, seed int) {
	t.Helper()
	atomHex := strings.Repeat("a", 36)
	revisionHex := strings.Repeat("b", 64)
	_, err := repositories.database.sql.ExecContext(t.Context(),
		`INSERT INTO atom_documentation_revisions (
			id, project_id, atom_id, atom_version_number, schema_version,
			authoring, source_repository_revision, source_comment_hash,
			normalized_input_hash, contract_hash, dependency_bindings_json,
			validation_status, created_at_unix_micros
		) VALUES (
			'adr_'||?, ?, 'atm_'||?, 1, 1,
			'source-authored', 'fe005-revision', ?, ?, ?, '[]',
			'admitted', ?
		)`,
		revisionHex, projectID, atomHex,
		strings.Repeat("c", 64), strings.Repeat("d", 64), strings.Repeat("e", 64),
		1_000_000+int64(seed),
	)
	if err != nil {
		t.Fatalf("insert test atom documentation: %v", err)
	}
	_, err = repositories.database.sql.ExecContext(t.Context(),
		`INSERT INTO atom_names (
			id, atom_id, atom_version_number, project_id, semantic_scope,
			schema_version, canonical_name, display_name, normalized_phrase,
			rationale_nearest_alternative, rationale_distinguishing_qualifier,
			revision_sequence, supersedes_revision_id, valid, created_at_unix_micros
		) VALUES (
			'anr_'||?, 'atm_'||?, 1, ?, 'fe005-test-scope',
			1, 'FE005TestAtom', 'FE-005 Test Atom', 'fe 005 test atom',
			'none', 'none', 1, NULL, 1, ?
		)`,
		revisionHex, atomHex, projectID, 1_000_000+int64(seed),
	)
	if err != nil {
		t.Fatalf("insert test atom name: %v", err)
	}
}

func insertTestMemoryArtifact(t *testing.T, repositories *Repositories, projectID domain.ProjectID, seed int) {
	t.Helper()
	_, err := repositories.database.sql.ExecContext(t.Context(),
		`INSERT INTO memory_artifacts (id, kind, project_id, created_at_unix_micros)
		 VALUES (?, 'repository-fact', ?, ?)`,
		fmt.Sprintf("mem_fe005_%08d", seed), projectID, 1_000_000+int64(seed),
	)
	if err != nil {
		t.Fatalf("insert test memory artifact: %v", err)
	}
}
