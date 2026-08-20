package storage

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-061. Event-driven, never a sweep; three compaction tiers of which only
// the cheapest is automatic; and a moved citation repairs one statement rather
// than quarantining the projection.

// TestMemoryStalenessTriggers_AreFourAndClosed: a fifth trigger nobody observes
// would need a sweep to detect, and a sweep is the thing this design refuses.
func TestMemoryStalenessTriggers_AreFourAndClosed(t *testing.T) {
	triggers := MemoryStalenessTriggers()
	if len(triggers) != 4 {
		t.Fatalf("triggers = %v, want the four §4.13 declares", triggers)
	}
	for _, trigger := range triggers {
		if !trigger.IsValid() {
			t.Errorf("declared trigger %q reports itself undeclared", trigger)
		}
	}
	if MemoryStalenessTrigger("nightly-sweep").IsValid() {
		t.Fatal("a scheduled sweep was accepted as a staleness trigger")
	}
}

// TestMemoryCompactionTiers_OnlyTheCheapestIsAutomatic.
//
// Retrieval cost is what a run actually pays; bytes on disk are not. A tier
// that deletes rows to save a cost nobody was paying trades a real risk --
// losing evidence -- for an imaginary saving.
func TestMemoryCompactionTiers_OnlyTheCheapestIsAutomatic(t *testing.T) {
	if !CompactionRetrievalExclusion.IsAutomatic() {
		t.Fatal("the tier that costs nothing and destroys nothing is not automatic")
	}
	for _, manual := range []MemoryCompactionTier{CompactionContentTruncation, CompactionRowDeletion} {
		if manual.IsAutomatic() {
			t.Errorf("%q happens without anybody deciding, and it destroys evidence", manual)
		}
	}
}

type stalenessFixture struct {
	repositories *Repositories
	projectID    domain.ProjectID
	repositoryID domain.RepositoryID
	projection   MemoryArtifactRevisionRecord
	source       MemoryArtifactRevisionRecord
	other        MemoryArtifactRevisionRecord
}

func newStalenessFixture(t *testing.T, seed int) *stalenessFixture {
	t.Helper()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, seed)
	repositoryID := testRepositoryID(t, seed+1)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	read := func(artifactID domain.MemoryArtifactID) MemoryArtifactRevisionRecord {
		revision, err := repositories.GetLatestMemoryArtifactRevision(t.Context(), artifactID)
		if err != nil {
			t.Fatal(err)
		}
		return revision
	}
	return &stalenessFixture{
		repositories: repositories, projectID: projectID, repositoryID: repositoryID,
		projection: read(createMemoryArtifactFixture(t, repositories, projectID, repositoryID, seed+10)),
		source:     read(createMemoryArtifactFixture(t, repositories, projectID, repositoryID, seed+20)),
		other:      read(createMemoryArtifactFixture(t, repositories, projectID, repositoryID, seed+30)),
	}
}

// TestPlanMemoryProjectionRepair_AMovedCitationRepairsOneStatement is the
// ticket's own Verify.
//
// Quarantining here would destroy a correct projection because one cited row
// was reworded.
func TestPlanMemoryProjectionRepair_AMovedCitationRepairsOneStatement(t *testing.T) {
	ctx := t.Context()
	fixture := newStalenessFixture(t, 9400)
	if err := fixture.repositories.CheckAndRecordStatementCitations(ctx, fixture.projection.RevisionID,
		[]MemoryStatementCitation{
			{Ordinal: 0, CitedRevisionID: fixture.source.RevisionID},
			{Ordinal: 1, CitedRevisionID: fixture.other.RevisionID},
		}); err != nil {
		t.Fatal(err)
	}

	// Nothing has moved yet.
	plan, err := fixture.repositories.PlanMemoryProjectionRepair(ctx, fixture.projection.RevisionID)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Decision != RepairNotNeeded {
		t.Fatalf("plan = %#v, want no repair while every citation still holds", plan)
	}

	// One cited row is reworded: same sources, moved content.
	mustCorrectStalenessSource(t, fixture)

	plan, err = fixture.repositories.PlanMemoryProjectionRepair(ctx, fixture.projection.RevisionID)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Decision != RepairStatement {
		t.Fatalf("plan = %#v, want a statement repair rather than a re-derivation", plan)
	}
	if len(plan.StaleOrdinals) != 1 || plan.StaleOrdinals[0] != 0 {
		t.Fatalf("stale = %v, want only the statement whose source moved", plan.StaleOrdinals)
	}
	if !strings.Contains(plan.Reason, "same sources") {
		t.Fatalf("reason = %q, want it to say the source set is unchanged", plan.Reason)
	}
}

// TestPlanMemoryProjectionRepair_AnUncitedProjectionIsNeitherBrokenNorRepairable.
//
// It predates the citation checker, so nothing recorded what it rests on.
// Reporting it as either failure would be inventing a fact.
func TestPlanMemoryProjectionRepair_AnUncitedProjectionIsNeitherBrokenNorRepairable(t *testing.T) {
	fixture := newStalenessFixture(t, 9410)
	plan, err := fixture.repositories.PlanMemoryProjectionRepair(t.Context(), fixture.projection.RevisionID)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Decision != RepairNotNeeded {
		t.Fatalf("plan = %#v, want not-needed", plan)
	}
	if !strings.Contains(plan.Reason, "predates") {
		t.Fatalf("reason = %q, want it to say nothing recorded what this rests on", plan.Reason)
	}
}

// TestNoticeMemoryStalenessForRevisionAdvance_IsBoundedByTheEvent.
//
// The set is the artifacts bound to the OLD revision, not the store. That is
// what event-driven buys: a sweep would examine every artifact in the project
// to find the same handful.
func TestNoticeMemoryStalenessForRevisionAdvance_IsBoundedByTheEvent(t *testing.T) {
	ctx := t.Context()
	fixture := newStalenessFixture(t, 9420)

	notices, err := fixture.repositories.NoticeMemoryStalenessForRevisionAdvance(
		ctx, fixture.projectID, fixture.repositoryID, "deadbeefcafefeed")
	if err != nil {
		t.Fatal(err)
	}
	if len(notices) == 0 {
		t.Fatal("advancing past the bound revision noticed nothing")
	}
	for _, notice := range notices {
		if notice.Trigger != StalenessRepositoryRevisionAdvanced {
			t.Fatalf("trigger = %q", notice.Trigger)
		}
		if notice.Plan.Decision == "" {
			t.Fatal("a notice carries no repair plan, so a caller cannot tell which of the three answers it needs")
		}
	}

	none, err := fixture.repositories.NoticeMemoryStalenessForRevisionAdvance(
		ctx, fixture.projectID, fixture.repositoryID, "0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	if len(none) != 0 {
		t.Fatalf("advancing past an unrelated revision noticed %d artifact(s)", len(none))
	}
}

// TestNoticeMemoryStalenessForRevisionAdvance_RefusesAnUnnamedRevision: an
// advance that names no revision cannot be bounded by one, and answering it
// would mean scanning the store.
func TestNoticeMemoryStalenessForRevisionAdvance_RefusesAnUnnamedRevision(t *testing.T) {
	fixture := newStalenessFixture(t, 9430)
	if _, err := fixture.repositories.NoticeMemoryStalenessForRevisionAdvance(
		t.Context(), fixture.projectID, fixture.repositoryID, ""); err == nil {
		t.Fatal("a revision advance naming no revision was accepted")
	}
}

func mustCorrectStalenessSource(t *testing.T, fixture *stalenessFixture) {
	t.Helper()
	newRevisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	content, err := domain.NewRepositoryFactMemoryContent(domain.RepositoryFactContent{
		Repository: fixture.repositoryID, Category: domain.RepositoryFactCategoryTestCommand,
		Statement: "the source was reworded",
		Binding:   domain.RevisionBinding{Known: true, ExactRevision: "deadbeefcafefeed"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.CreateMemoryArtifactCorrection(t.Context(), CreateMemoryArtifactCorrection{
		PriorRevisionID: fixture.source.RevisionID, NewRevisionID: newRevisionID,
		CorrectedContent: content, IdempotencyKey: "staleness-source-correction",
	}); err != nil {
		t.Fatal(err)
	}
}
