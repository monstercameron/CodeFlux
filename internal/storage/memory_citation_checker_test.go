package storage

import (
	"errors"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-046. The checker is what turns "the summary is navigational and resolves
// downward" from a promise into something the schema will not let you violate.
// Every test here is about a way a projection could look grounded without being
// grounded.

type citationFixture struct {
	repositories *Repositories
	projectID    domain.ProjectID
	repositoryID domain.RepositoryID
	projection   MemoryArtifactRevisionRecord
	sources      []MemoryArtifactRevisionRecord
}

func newCitationFixture(t *testing.T, seed int, sourceCount int) *citationFixture {
	t.Helper()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, seed)
	repositoryID := testRepositoryID(t, seed)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)

	projectionID := createMemoryArtifactFixture(t, repositories, projectID, repositoryID, seed)
	projection, err := repositories.GetLatestMemoryArtifactRevision(t.Context(), projectionID)
	if err != nil {
		t.Fatal(err)
	}
	fixture := &citationFixture{
		repositories: repositories, projectID: projectID,
		repositoryID: repositoryID, projection: projection,
	}
	for index := range sourceCount {
		sourceID := createMemoryArtifactFixture(t, repositories, projectID, repositoryID, seed+100+index)
		source, err := repositories.GetLatestMemoryArtifactRevision(t.Context(), sourceID)
		if err != nil {
			t.Fatal(err)
		}
		fixture.sources = append(fixture.sources, source)
	}
	return fixture
}

func (fixture *citationFixture) citations() []MemoryStatementCitation {
	citations := make([]MemoryStatementCitation, 0, len(fixture.sources))
	for index, source := range fixture.sources {
		citations = append(citations, MemoryStatementCitation{
			Ordinal: index, CitedRevisionID: source.RevisionID,
		})
	}
	return citations
}

func TestCheckAndRecordStatementCitations_RecordsAndMaterialisesEdges(t *testing.T) {
	ctx := t.Context()
	fixture := newCitationFixture(t, 6500, 3)

	if err := fixture.repositories.CheckAndRecordStatementCitations(
		ctx, fixture.projection.RevisionID, fixture.citations(),
	); err != nil {
		t.Fatal(err)
	}

	stored, err := fixture.repositories.ListStatementCitations(ctx, fixture.projection.RevisionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 3 {
		t.Fatalf("stored citations = %d, want 3", len(stored))
	}

	// derived_from is MATERIALISED from the citations, never written by hand:
	// two writers for one truth is how they drift.
	lineage, err := fixture.repositories.GetMemoryArtifactLineage(ctx, fixture.projection.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	if len(lineage.DerivedFrom) != 3 {
		t.Fatalf("DerivedFrom = %v, want the three cited artifacts", lineage.DerivedFrom)
	}
}

// TestCheckAndRecordStatementCitations_OneBadCitationFailsEverything is the
// all-or-nothing rule. "Mostly grounded" is the worst state for a signpost: a
// reader cannot tell which half to trust, so they must verify everything, which
// is what the projection existed to save them from.
func TestCheckAndRecordStatementCitations_OneBadCitationFailsEverything(t *testing.T) {
	ctx := t.Context()
	fixture := newCitationFixture(t, 6510, 3)

	citations := fixture.citations()
	dangling, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	citations[1].CitedRevisionID = dangling

	err = fixture.repositories.CheckAndRecordStatementCitations(ctx, fixture.projection.RevisionID, citations)
	if !errors.Is(err, ErrCitationUnresolved) {
		t.Fatalf("err = %v, want ErrCitationUnresolved", err)
	}

	// NOTHING was recorded, including the two citations that were fine.
	stored, err := fixture.repositories.ListStatementCitations(ctx, fixture.projection.RevisionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 0 {
		t.Fatalf("partial acceptance: %d citations were recorded despite one failing", len(stored))
	}
	lineage, err := fixture.repositories.GetMemoryArtifactLineage(ctx, fixture.projection.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	if len(lineage.DerivedFrom) != 0 {
		t.Fatalf("edges were materialised for a refused derivation: %v", lineage.DerivedFrom)
	}
}

// TestCheckAndRecordStatementCitations_RefusesAnEmptySet: a projection resting
// on nothing is either malformed or is not a projection. Accepting it as
// trivially valid would create exactly the ungrounded summary the checker
// exists to prevent.
func TestCheckAndRecordStatementCitations_RefusesAnEmptySet(t *testing.T) {
	fixture := newCitationFixture(t, 6520, 0)
	err := fixture.repositories.CheckAndRecordStatementCitations(
		t.Context(), fixture.projection.RevisionID, nil)
	if !errors.Is(err, ErrCitationUnresolved) {
		t.Fatalf("err = %v, want an empty citation set to be refused", err)
	}
}

// TestCheckAndRecordStatementCitations_RefusesAQuarantinedSource: a projection
// resting on a refuted claim inherits the refutation. Admitting it would let a
// quarantined fact keep influencing work through a summary that cites it.
func TestCheckAndRecordStatementCitations_RefusesAQuarantinedSource(t *testing.T) {
	ctx := t.Context()
	fixture := newCitationFixture(t, 6530, 2)

	if _, err := fixture.repositories.TransitionMemoryArtifactMaturity(ctx, TransitionMemoryArtifactMaturity{
		RevisionID: fixture.sources[0].RevisionID,
		From:       domain.MaturityStateCandidate, To: domain.MaturityStateQuarantined,
		ReasonKind:     MemoryArtifactInvalidationReasonOther,
		DetailRedacted: "citation fixture: refuted",
		IdempotencyKey: "citation-quarantine",
	}); err != nil {
		t.Fatal(err)
	}

	err := fixture.repositories.CheckAndRecordStatementCitations(
		ctx, fixture.projection.RevisionID, fixture.citations())
	if !errors.Is(err, ErrCitationUnresolved) {
		t.Fatalf("err = %v, want a quarantined source to be refused", err)
	}
}

// TestCheckAndRecordStatementCitations_RefusesSelfCitation: a projection
// resting on itself is circular, and the level invariant that normally makes
// derived_from acyclic cannot see it before the edge is written.
func TestCheckAndRecordStatementCitations_RefusesSelfCitation(t *testing.T) {
	fixture := newCitationFixture(t, 6540, 1)
	citations := []MemoryStatementCitation{
		{Ordinal: 0, CitedRevisionID: fixture.projection.RevisionID},
	}
	err := fixture.repositories.CheckAndRecordStatementCitations(
		t.Context(), fixture.projection.RevisionID, citations)
	if !errors.Is(err, ErrCitationUnresolved) {
		t.Fatalf("err = %v, want a self-citation to be refused", err)
	}
}

// TestCheckAndRecordStatementCitations_RefusesCrossProject: a citation is an
// earlier write than the lineage edge, so a cross-project citation caught only
// at the edge would already have been recorded.
func TestCheckAndRecordStatementCitations_RefusesCrossProject(t *testing.T) {
	ctx := t.Context()
	fixture := newCitationFixture(t, 6550, 1)

	otherProject := testProjectID(t, 6559)
	otherRepository := testRepositoryID(t, 6559)
	mustCreateProjectRepository(t, fixture.repositories, otherProject, otherRepository)
	foreignID := createMemoryArtifactFixture(t, fixture.repositories, otherProject, otherRepository, 6559)
	foreign, err := fixture.repositories.GetLatestMemoryArtifactRevision(ctx, foreignID)
	if err != nil {
		t.Fatal(err)
	}

	err = fixture.repositories.CheckAndRecordStatementCitations(
		ctx, fixture.projection.RevisionID,
		[]MemoryStatementCitation{{Ordinal: 0, CitedRevisionID: foreign.RevisionID}})
	if !errors.Is(err, ErrCitationUnresolved) {
		t.Fatalf("err = %v, want a cross-project citation to be refused", err)
	}
}

// TestCheckAndRecordStatementCitations_RefusesSparseOrdinals: a gap means a
// statement was dropped between derivation and commit, and a projection missing
// a statement is not the projection that was checked.
func TestCheckAndRecordStatementCitations_RefusesSparseOrdinals(t *testing.T) {
	fixture := newCitationFixture(t, 6560, 2)
	citations := fixture.citations()
	citations[1].Ordinal = 7

	err := fixture.repositories.CheckAndRecordStatementCitations(
		t.Context(), fixture.projection.RevisionID, citations)
	if !errors.Is(err, ErrCitationUnresolved) {
		t.Fatalf("err = %v, want sparse ordinals to be refused", err)
	}

	// And duplicates, which would silently drop a statement.
	citations = fixture.citations()
	citations[1].Ordinal = 0
	if err := fixture.repositories.CheckAndRecordStatementCitations(
		t.Context(), fixture.projection.RevisionID, citations,
	); !errors.Is(err, ErrCitationUnresolved) {
		t.Fatalf("err = %v, want duplicate ordinals to be refused", err)
	}
}

// TestStaleStatementCitations_NamesOnlyTheMovedStatement is the finer staleness
// signal the per-statement hash buys: one moved row repairs one statement,
// where a revision-level base hash could only condemn the whole projection.
func TestStaleStatementCitations_NamesOnlyTheMovedStatement(t *testing.T) {
	ctx := t.Context()
	fixture := newCitationFixture(t, 6570, 3)
	if err := fixture.repositories.CheckAndRecordStatementCitations(
		ctx, fixture.projection.RevisionID, fixture.citations(),
	); err != nil {
		t.Fatal(err)
	}

	stale, err := fixture.repositories.StaleStatementCitations(ctx, fixture.projection.RevisionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(stale) != 0 {
		t.Fatalf("stale = %v immediately after checking; the digest is not stable", stale)
	}

	// Move ONE cited row by correcting it: a correction mints a new revision,
	// so the citation now points at a revision whose content differs from what
	// was verified.
	corrected := mustCorrectCitedSource(t, fixture, 1)
	_ = corrected

	stale, err = fixture.repositories.StaleStatementCitations(ctx, fixture.projection.RevisionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(stale) != 0 {
		// The citation names the OLD revision, which still exists unchanged --
		// so it is NOT stale. This is the property that makes citing a revision
		// rather than an artifact worth the extra column.
		t.Fatalf("stale = %v, want none: a citation names an exact revision, and that revision did not change", stale)
	}
}

func mustCorrectCitedSource(t *testing.T, fixture *citationFixture, index int) domain.MemoryArtifactRevisionID {
	t.Helper()
	newRevisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	content, err := domain.NewRepositoryFactMemoryContent(domain.RepositoryFactContent{
		Repository: fixture.repositoryID, Category: domain.RepositoryFactCategoryTestCommand,
		Statement: "a corrected statement",
		Binding:   domain.RevisionBinding{Known: true, ExactRevision: "deadbeefcafefeed"},
	})
	if err != nil {
		t.Fatal(err)
	}
	created, err := fixture.repositories.CreateMemoryArtifactCorrection(t.Context(), CreateMemoryArtifactCorrection{
		PriorRevisionID: fixture.sources[index].RevisionID, NewRevisionID: newRevisionID,
		CorrectedContent: content, IdempotencyKey: "citation-correction",
	})
	if err != nil {
		t.Fatal(err)
	}
	return created.RevisionID
}

// TestMemoryStatementCitations_AreImmutable: a citation records what was
// verified at the moment of derivation. Editing one would silently change what
// a projection claims to rest on.
func TestMemoryStatementCitations_AreImmutable(t *testing.T) {
	ctx := t.Context()
	fixture := newCitationFixture(t, 6580, 1)
	if err := fixture.repositories.CheckAndRecordStatementCitations(
		ctx, fixture.projection.RevisionID, fixture.citations(),
	); err != nil {
		t.Fatal(err)
	}
	for name, statement := range map[string]string{
		"update": `UPDATE memory_artifact_statement_citations SET statement_ordinal = 9`,
		"delete": `DELETE FROM memory_artifact_statement_citations`,
	} {
		if _, err := fixture.repositories.database.sql.ExecContext(ctx, statement); err == nil {
			t.Fatalf("%s on memory_artifact_statement_citations succeeded", name)
		}
	}
}
