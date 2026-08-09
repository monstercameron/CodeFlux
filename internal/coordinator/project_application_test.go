package coordinator

import (
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/atomdoc"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/redact"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
)

// TestFE004ProjectsAreListableAndDistinguishable is the claim FE-004 exists to
// make: a database holding many projects can be enumerated, and each row
// carries enough to tell it apart from its neighbours.
//
// Before this, `projects` existed in the schema and nowhere in the product --
// no service listed them, no route named one -- so a database holding 250 of
// them served whichever one sorted first and refused the rest.
func TestFE004ProjectsAreListableAndDistinguishable(t *testing.T) {
	ctx := t.Context()
	fixture := newProjectApplicationFixture(t, 7)

	page, err := fixture.application.ListProjects(ctx, transport.ListProjectsQuery{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Projects) != 7 {
		t.Fatalf("listed %d projects, want 7", len(page.Projects))
	}
	if page.HasMore {
		t.Error("a page holding every project reported more to come")
	}
	names := map[string]bool{}
	for _, record := range page.Projects {
		if record.ProjectID.IsZero() {
			t.Fatal("a listed project carries no identity")
		}
		if names[record.Name] {
			t.Fatalf("two projects both render as %q, which is the collision "+
				"FE-004 and FE-005 exist to remove", record.Name)
		}
		names[record.Name] = true
		if record.MetadataJSON != "{}" {
			t.Errorf("project %s carries metadata %q, want the empty object "+
				"default", record.Name, record.MetadataJSON)
		}
		// Revision is deliberately not asserted non-zero: CreateProject starts
		// a project at revision 0, so zero is a real "nobody has written to
		// this yet" and not a missing field.
	}
}

// TestFE004ProjectRowsCarryTheirCounts proves the listing row is worth reading
// rather than being a name and an identity.
//
// The counts are what let a person tell a project holding a repository, a
// thread and a run from an empty one that happens to share its directory name.
// Zero is asserted as a real answer alongside a non-zero, because a count that
// silently drops empty projects would pass a test that only looked at the
// populated one.
func TestFE004ProjectRowsCarryTheirCounts(t *testing.T) {
	ctx := t.Context()
	fixture := newProjectApplicationFixture(t, 0)

	populated, err := fixture.repositories.EnsureLocalBootstrap(
		ctx, filepath.Join(t.TempDir(), "with-work"),
		strings.Repeat("c", 40), "with-work")
	if err != nil {
		t.Fatal(err)
	}
	empty := fixture.createProject(t, "no-work")

	byID := map[string]transport.ProjectSummaryRecord{}
	page, err := fixture.application.ListProjects(ctx, transport.ListProjectsQuery{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range page.Projects {
		byID[record.ProjectID.String()] = record
	}

	withWork, ok := byID[populated.ProjectID.String()]
	if !ok {
		t.Fatal("the bootstrapped project is missing from the listing")
	}
	if withWork.Counts.Repositories != 1 || withWork.Counts.Threads != 1 {
		t.Errorf("bootstrapped project counts = %+v, want 1 repository and 1 thread",
			withWork.Counts)
	}

	without, ok := byID[empty.String()]
	if !ok {
		t.Fatal("the empty project is missing from the listing; a project with " +
			"no rows was dropped rather than counted as zero")
	}
	if without.Counts.Repositories != 0 || without.Counts.Threads != 0 ||
		without.Counts.Tasks != 0 || without.Counts.Artifacts != 0 {
		t.Errorf("empty project counts = %+v, want all zero", without.Counts)
	}
}

// TestFE004ProjectPagingReachesEveryProjectExactlyOnce proves the cursor walk
// is complete and non-duplicating. FE-004 says paging is not optional here.
func TestFE004ProjectPagingReachesEveryProjectExactlyOnce(t *testing.T) {
	ctx := t.Context()
	fixture := newProjectApplicationFixture(t, 9)

	seen := map[string]int{}
	cursor := ""
	for pages := 0; ; pages++ {
		if pages > 20 {
			t.Fatal("paging did not terminate")
		}
		page, err := fixture.application.ListProjects(ctx,
			transport.ListProjectsQuery{Cursor: cursor, Limit: 2})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Projects) > 2 {
			t.Fatalf("a page of limit 2 returned %d rows", len(page.Projects))
		}
		for _, record := range page.Projects {
			seen[record.ProjectID.String()]++
		}
		if !page.HasMore {
			break
		}
		cursor = page.NextCursor
	}
	if len(seen) != 9 {
		t.Fatalf("paged over %d projects, want 9", len(seen))
	}
	for id, count := range seen {
		if count != 1 {
			t.Fatalf("project %s appeared %d times across pages", id, count)
		}
	}
}

// TestFE004AProjectCursorIsSealedAndNotAnOffset proves the cursor cannot be
// read or edited into a different position, following the property the thread
// and task-artifact pages already hold.
func TestFE004AProjectCursorIsSealedAndNotAnOffset(t *testing.T) {
	ctx := t.Context()
	fixture := newProjectApplicationFixture(t, 4)

	page, err := fixture.application.ListProjects(ctx,
		transport.ListProjectsQuery{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if page.NextCursor == "" {
		t.Fatal("no cursor was issued to tamper with")
	}
	if strings.Contains(page.NextCursor, page.Projects[0].ProjectID.String()) {
		t.Fatal("the page cursor exposes a project identity in plain text")
	}
	tampered := "A" + page.NextCursor[1:]
	if tampered == page.NextCursor {
		tampered = "B" + page.NextCursor[1:]
	}
	if _, err := fixture.application.ListProjects(ctx,
		transport.ListProjectsQuery{Cursor: tampered, Limit: 1},
	); !errors.Is(err, transport.ErrProjectInvalidCursor) {
		t.Fatalf("a tampered cursor returned %v, want it refused", err)
	}
}

// TestFE004AnArtifactCursorCannotBeReplayedAsAProjectCursor proves the sealed
// cursors of the three paged listings are not interchangeable, which is the
// one way reusing the AEAD label would go wrong.
func TestFE004AnArtifactCursorCannotBeReplayedAsAProjectCursor(t *testing.T) {
	ctx := t.Context()
	artifacts := newTaskArtifactFixture(t)
	projects := newProjectApplicationFixture(t, 4)

	artifactPage, err := artifacts.application.ListTaskArtifacts(ctx,
		transport.ListTaskArtifactsQuery{TaskID: artifacts.taskID, Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if artifactPage.NextCursor == "" {
		t.Fatal("the artifact listing issued no cursor")
	}
	if _, err := projects.application.ListProjects(ctx,
		transport.ListProjectsQuery{Cursor: artifactPage.NextCursor, Limit: 1},
	); !errors.Is(err, transport.ErrProjectInvalidCursor) {
		t.Fatalf("an artifact cursor was accepted by the project listing: %v", err)
	}
}

// TestFE005ADescriptionIsSettableAndDistinguishesAbsentFromEmpty is FE-005's
// point reaching the surface.
//
// The column exists so a person can say what a project is when its name is a
// directory nobody chose. A description that could never be written would
// leave the listing rendering N rows of a directory name regardless, so the
// write path is part of the deliverable rather than an extra.
func TestFE005ADescriptionIsSettableAndDistinguishesAbsentFromEmpty(t *testing.T) {
	ctx := t.Context()
	fixture := newProjectApplicationFixture(t, 0)
	projectID := fixture.createProject(t, "described")

	before, err := fixture.application.GetProject(ctx, projectID)
	if err != nil {
		t.Fatal(err)
	}
	if before.Description != nil {
		t.Fatalf("a fresh project reports description %q, want absent",
			*before.Description)
	}

	text := "The ladder fixture's own project."
	set, err := fixture.application.SetProjectDescription(ctx,
		transport.SetProjectDescriptionCommand{
			ProjectID: projectID, IdempotencyKey: "fe005-set-1",
			ExpectedRevision: before.Revision, Description: &text,
		})
	if err != nil {
		t.Fatal(err)
	}
	if set.Description == nil || *set.Description != text {
		t.Fatalf("description after the write = %v, want %q", set.Description, text)
	}
	if set.Revision <= before.Revision {
		t.Errorf("revision did not advance: %d then %d", before.Revision, set.Revision)
	}

	// Set-but-empty is a different state from never-set, and the surface must
	// keep them apart or a person who deliberately cleared the text becomes
	// indistinguishable from one who never opened the field.
	blank := ""
	emptied, err := fixture.application.SetProjectDescription(ctx,
		transport.SetProjectDescriptionCommand{
			ProjectID: projectID, IdempotencyKey: "fe005-set-2",
			ExpectedRevision: set.Revision, Description: &blank,
		})
	if err != nil {
		t.Fatal(err)
	}
	if emptied.Description == nil {
		t.Fatal("an empty description was reported as absent")
	}
	if *emptied.Description != "" {
		t.Fatalf("emptied description = %q, want the empty string", *emptied.Description)
	}

	// And nil clears it back to absent.
	cleared, err := fixture.application.SetProjectDescription(ctx,
		transport.SetProjectDescriptionCommand{
			ProjectID: projectID, IdempotencyKey: "fe005-set-3",
			ExpectedRevision: emptied.Revision,
		})
	if err != nil {
		t.Fatal(err)
	}
	if cleared.Description != nil {
		t.Fatalf("a cleared description = %q, want absent", *cleared.Description)
	}
}

// TestFE005AStaleRevisionIsRefusedRatherThanOverwriting is what the expected
// revision is for: two tabs open on one project must not silently overwrite
// each other.
func TestFE005AStaleRevisionIsRefusedRatherThanOverwriting(t *testing.T) {
	ctx := t.Context()
	fixture := newProjectApplicationFixture(t, 0)
	projectID := fixture.createProject(t, "contested")

	read, err := fixture.application.GetProject(ctx, projectID)
	if err != nil {
		t.Fatal(err)
	}
	first := "written by the first tab"
	if _, err := fixture.application.SetProjectDescription(ctx,
		transport.SetProjectDescriptionCommand{
			ProjectID: projectID, IdempotencyKey: "fe005-race-1",
			ExpectedRevision: read.Revision, Description: &first,
		}); err != nil {
		t.Fatal(err)
	}

	// The second tab still holds the revision it read before the first wrote.
	second := "written by the stale tab"
	_, err = fixture.application.SetProjectDescription(ctx,
		transport.SetProjectDescriptionCommand{
			ProjectID: projectID, IdempotencyKey: "fe005-race-2",
			ExpectedRevision: read.Revision, Description: &second,
		})
	if !errors.Is(err, transport.ErrProjectRevisionConflict) {
		t.Fatalf("a stale write returned %v, want ErrProjectRevisionConflict", err)
	}

	after, err := fixture.application.GetProject(ctx, projectID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Description == nil || *after.Description != first {
		t.Fatalf("the stale write landed anyway: description = %v", after.Description)
	}
}

// TestFE004AnAbsentProjectIsRefusedAsNotFound covers the read and the write
// alike, so neither reports a missing project as an internal failure.
func TestFE004AnAbsentProjectIsRefusedAsNotFound(t *testing.T) {
	ctx := t.Context()
	fixture := newProjectApplicationFixture(t, 0)
	absent, err := domain.NewProjectID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.application.GetProject(ctx, absent); !errors.Is(
		err, transport.ErrProjectNotFound) {
		t.Fatalf("reading an absent project = %v, want ErrProjectNotFound", err)
	}
	text := "nowhere"
	if _, err := fixture.application.SetProjectDescription(ctx,
		transport.SetProjectDescriptionCommand{
			ProjectID: absent, IdempotencyKey: "fe004-absent",
			ExpectedRevision: 1, Description: &text,
		}); !errors.Is(err, transport.ErrProjectNotFound) {
		t.Fatalf("writing an absent project = %v, want ErrProjectNotFound", err)
	}
}

type projectApplicationFixture struct {
	repositories *storage.Repositories
	application  *projectApplication
}

func newProjectApplicationFixture(t *testing.T, projects int) projectApplicationFixture {
	t.Helper()
	ctx := t.Context()
	database, err := storage.Open(ctx, storage.OpenOptions{
		Path: filepath.Join(t.TempDir(), "projects.db"), MaximumConnections: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(t.Context()) })
	if _, err := database.Migrate(ctx, storage.MigrationOptions{
		ApplicationVersion: "fe004-project-test",
	}); err != nil {
		t.Fatal(err)
	}
	repositories, err := storage.NewRepositories(database, nil)
	if err != nil {
		t.Fatal(err)
	}
	application, err := newProjectApplication(repositories, strings.Repeat("p", 48))
	if err != nil {
		t.Fatal(err)
	}
	fixture := projectApplicationFixture{
		repositories: repositories, application: application,
	}
	for index := 0; index < projects; index++ {
		fixture.createProject(t, fmt.Sprintf("project-%02d", index))
	}
	return fixture
}

func (fixture projectApplicationFixture) createProject(
	t *testing.T, name string,
) domain.ProjectID {
	t.Helper()
	projectID, err := domain.NewProjectID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.CreateProject(
		t.Context(), storage.CreateProject{ID: projectID, Name: name}); err != nil {
		t.Fatal(err)
	}
	return projectID
}

// TestTheProjectRowCountsAtomsTheWayTheAtomsPageDoes is a contradiction a route
// sweep caught with both surfaces on screen.
//
// The project listing row counted valid rows in atom_names -- the naming lane,
// which nothing in the run pipeline writes; only the catalog seeder does. So a
// project that had produced and documented four atoms showed "0 atoms" on its
// row while the atoms page beside it read "4 documented atoms". Two surfaces,
// two definitions of the same word, disagreeing in front of a person.
//
// The atoms page is the one people read and the one whose definition survives:
// an atom carrying admitted documentation is an atom, named or not.
func TestTheProjectRowCountsAtomsTheWayTheAtomsPageDoes(t *testing.T) {
	ctx := t.Context()
	fixture := newProjectApplicationFixture(t, 0)

	scope, err := fixture.repositories.EnsureLocalBootstrap(
		ctx, filepath.Join(t.TempDir(), "documented"),
		strings.Repeat("e", 40), "documented")
	if err != nil {
		t.Fatal(err)
	}

	atomID := collapseTestAtomID(t)
	// Two revisions of ONE atom, which is what a run that refined its own
	// output leaves behind. The count is of atoms, so this is one.
	for index, label := range []string{"first", "second"} {
		revision := seededProjectAtomRevision(t, atomID, uint32(index)+1, label)
		if _, err := fixture.repositories.CreateAtomDocumentationRevision(
			ctx, storage.CreateAtomDocumentationRevision{
				ProjectID: scope.ProjectID, Revision: revision,
			}); err != nil {
			t.Fatal(err)
		}
	}

	page, err := fixture.application.ListProjects(ctx,
		transport.ListProjectsQuery{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, row := range page.Projects {
		if row.ProjectID != scope.ProjectID {
			continue
		}
		found = true
		if row.Counts.RegisteredAtoms != 1 {
			t.Fatalf("the project row counts %d atoms across two revisions of "+
				"one atom, want 1; counting atom_names instead reports 0 for "+
				"every project that ever produced one",
				row.Counts.RegisteredAtoms)
		}
	}
	if !found {
		t.Fatal("the documented project is missing from the listing")
	}
}

// seededProjectAtomRevision admits one documented declaration through the
// product's own admission path, so the row under test is the shape the product
// actually writes rather than a hand-built approximation.
func seededProjectAtomRevision(
	t *testing.T,
	atomID domain.AtomID,
	versionNumber uint32,
	purposeMarker string,
) atomdoc.DocumentationRevision {
	t.Helper()
	source := strings.Replace(projectAtomFixtureSource, "PURPOSE_MARKER", purposeMarker, 1)
	fileSet := token.NewFileSet()
	parsed, err := parser.ParseFile(fileSet, "fixture.go", source, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	candidates, err := atomdoc.LocateAtomDeclarationCandidates(fileSet, parsed)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 {
		t.Fatalf("the fixture declares %d candidates, want 1", len(candidates))
	}
	atomVersion, err := atomdoc.NewAtomVersionID(atomID, versionNumber)
	if err != nil {
		t.Fatal(err)
	}
	contractHash, err := atomdoc.ParseContractHash(
		strings.Repeat(fmt.Sprintf("%d", versionNumber%10), 64))
	if err != nil {
		t.Fatal(err)
	}
	pipeline, err := redact.NewPipeline(nil, redact.Limits{
		MaximumInputBytes: 32 * 1024, MaximumOutputBytes: 16 * 1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pipeline.Close)
	result, err := atomdoc.AdmitSourceAtomDocumentation(
		t.Context(), atomdoc.SourceAdmissionInput{
			Candidate:                candidates[0],
			AtomID:                   atomID,
			AtomVersion:              atomVersion,
			SourceRepositoryRevision: strings.Repeat("f", 40),
			ContractHash:             contractHash,
			RedactionPipeline:        pipeline,
		})
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != atomdoc.AdmissionStatusAdmitted || result.Revision == nil {
		t.Fatalf("the fixture documentation was not admitted: %#v", result)
	}
	return *result.Revision
}

const projectAtomFixtureSource = `package inventory

// HoldStock reserves stock for a checkout session.
//
//codeflux:atom
// Codeflux atom documentation (schema v1):
//   Purpose:
//     PURPOSE_MARKER holds scarce stock for one checkout session so two
//     shoppers cannot both complete a sale for one physical unit.
//   Use when:
//     A checkout session has a stable identity and needs a short-lived hold.
//   Do not use when:
//     The caller wants a permanent stock decrement.
//   Semantics:
//     Reserves the requested count atomically against available stock.
//   Inputs:
//     - session: the checkout session the hold belongs to.
//     - count: how many units to hold.
//   Outputs:
//     - error: nil when the hold was taken.
//   Preconditions:
//     - The session identity is stable for the life of the hold.
//   Postconditions:
//     - On success the requested count is unavailable to other sessions.
//   Effects:
//     None: pure atom.
//   Failure semantics:
//     - Refuses a count larger than what is available. Safe to retry.
//   Determinism:
//     - The same arguments always produce the same answer.
//   Idempotency and retry:
//     - Safe to retry with the same session and count.
//   Reconciliation and compensation:
//     None: a refused hold has no effect to undo.
//   Security and privacy:
//     - Reads no credential and records no session content.
//   Dependencies and bindings:
//     Reads the caller-supplied availability figure and binds to no service.
//   Complexity and limits:
//     - Constant time; no allocation.
//   Examples:
//     - Holding two units when three are available succeeds.
//   Verification:
//     TestHoldStockRefusesMoreThanAvailable covers the refusal path.
//   Retrieval concepts:
//     stock reservation, checkout hold, oversell prevention.
func HoldStock(session string, count int, available int) error {
	return nil
}
`
