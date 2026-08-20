package storage

import (
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-049. The cascade has been complete and tested since M21-G04 and
// unreachable: it needed a graph, which MEM-045 and MEM-046 now write, and a
// trigger, which the falsification watch and the rejection-pattern check now
// file. These tests hold the connection, and the correction it carries.

type cascadeWiringFixture struct {
	repositories *Repositories
	projectID    domain.ProjectID
	repositoryID domain.RepositoryID
	ancestor     MemoryArtifactRevisionRecord
	descendant   MemoryArtifactRevisionRecord
}

func newCascadeWiringFixture(t *testing.T, seed int) *cascadeWiringFixture {
	t.Helper()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, seed)
	repositoryID := testRepositoryID(t, seed)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)

	ancestorID := createMemoryArtifactFixture(t, repositories, projectID, repositoryID, seed)
	descendantID := createMemoryArtifactFixture(t, repositories, projectID, repositoryID, seed+1)
	ancestor, err := repositories.GetLatestMemoryArtifactRevision(t.Context(), ancestorID)
	if err != nil {
		t.Fatal(err)
	}
	descendant, err := repositories.GetLatestMemoryArtifactRevision(t.Context(), descendantID)
	if err != nil {
		t.Fatal(err)
	}
	return &cascadeWiringFixture{
		repositories: repositories, projectID: projectID, repositoryID: repositoryID,
		ancestor: ancestor, descendant: descendant,
	}
}

func (fixture *cascadeWiringFixture) openContradiction(t *testing.T, id string) string {
	t.Helper()
	if _, err := fixture.repositories.OpenMemoryContradiction(t.Context(), OpenMemoryContradiction{
		ID: id, ProjectID: fixture.projectID, Kind: ContradictionRejectionPattern,
		SubjectArtifactID: fixture.ancestor.ArtifactID,
		DetailRedacted:    "rejected repeatedly for the same stated reason",
		IdempotencyKey:    id,
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

// TestResolveContradictionByQuarantine_QuarantinesAndCascades is the wiring.
func TestResolveContradictionByQuarantine_QuarantinesAndCascades(t *testing.T) {
	ctx := t.Context()
	fixture := newCascadeWiringFixture(t, 6600)

	// The descendant currently cites the ancestor, so it genuinely depends on it.
	if err := fixture.repositories.CheckAndRecordStatementCitations(
		ctx, fixture.descendant.RevisionID,
		[]MemoryStatementCitation{{Ordinal: 0, CitedRevisionID: fixture.ancestor.RevisionID}},
	); err != nil {
		t.Fatal(err)
	}
	id := fixture.openContradiction(t, "c-6600")

	outcome, err := fixture.repositories.ResolveContradictionByQuarantine(ctx, id, "oracle-re-execution")
	if err != nil {
		t.Fatal(err)
	}
	if len(outcome.QuarantinedArtifacts) == 0 {
		t.Fatalf("outcome = %#v, want the dependent descendant quarantined", outcome)
	}

	// The subject itself lost authority.
	subject, err := fixture.repositories.GetLatestMemoryArtifactRevision(ctx, fixture.ancestor.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	if subject.Maturity.CanReachAuthority() {
		t.Fatalf("the refuted subject is still able to reach authority: %q", subject.Maturity)
	}
	// And the question is closed.
	open, err := fixture.repositories.HasOpenContradiction(ctx, fixture.ancestor.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	if open {
		t.Fatal("the contradiction is still open after being resolved by quarantine")
	}
}

// TestCascade_FlagsADescendantThatNoLongerCites is MEM-049's correction, and
// the false positive it prevents.
//
// derived_from is insert-only and artifact-grained, so an artifact's edges are
// the lifetime union of every ancestor any revision ever cited. A descendant
// whose current revision has moved on still carries the old edge, and
// quarantining it would propagate a false positive transitively.
func TestCascade_FlagsADescendantThatNoLongerCites(t *testing.T) {
	ctx := t.Context()
	fixture := newCascadeWiringFixture(t, 6610)

	// A third artifact the descendant will move on to.
	otherID := createMemoryArtifactFixture(t, fixture.repositories, fixture.projectID, fixture.repositoryID, 6619)
	other, err := fixture.repositories.GetLatestMemoryArtifactRevision(ctx, otherID)
	if err != nil {
		t.Fatal(err)
	}

	// Revision 1 of the descendant cites the ancestor: the edge is written.
	if err := fixture.repositories.CheckAndRecordStatementCitations(
		ctx, fixture.descendant.RevisionID,
		[]MemoryStatementCitation{{Ordinal: 0, CitedRevisionID: fixture.ancestor.RevisionID}},
	); err != nil {
		t.Fatal(err)
	}

	// Revision 2 cites something else. The edge to the ancestor CANNOT be
	// removed -- the table is insert-only -- so the lifetime union still names it.
	second := mustCorrectCascadeDescendant(t, fixture)
	if err := fixture.repositories.CheckAndRecordStatementCitations(
		ctx, second, []MemoryStatementCitation{{Ordinal: 0, CitedRevisionID: other.RevisionID}},
	); err != nil {
		t.Fatal(err)
	}
	lineage, err := fixture.repositories.GetMemoryArtifactLineage(ctx, fixture.descendant.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	if len(lineage.DerivedFrom) != 2 {
		t.Fatalf("precondition: the edge set must be the lifetime union, got %v", lineage.DerivedFrom)
	}

	outcome, err := fixture.repositories.CascadeMemoryArtifactInvalidationTransitively(ctx,
		CascadeMemoryArtifactInvalidation{
			ProjectID: fixture.projectID, OriginArtifactID: fixture.ancestor.ArtifactID,
			ReasonKind:           MemoryArtifactInvalidationReasonOther,
			DetailRedacted:       "cascade correction fixture",
			IdempotencyKeyPrefix: "cascade-correction",
		})
	if err != nil {
		t.Fatal(err)
	}

	for _, quarantined := range outcome.QuarantinedArtifacts {
		if quarantined == fixture.descendant.ArtifactID {
			t.Fatal("a descendant whose current revision no longer cites the origin was quarantined: false positive propagating transitively")
		}
	}
	var flagged bool
	for _, id := range outcome.FlaggedInfluenced {
		if id == fixture.descendant.ArtifactID {
			flagged = true
		}
	}
	if !flagged {
		t.Fatalf("the descendant was neither quarantined nor flagged: %#v", outcome)
	}
}

// TestCascade_UncitedRevisionFallsBackToTheEdge: unknown is not no.
//
// A revision with no citations predates the checker, so nothing distinguishes
// "no longer depends" from "we never recorded what it depended on". For a
// correctness mechanism the conservative reading is that the dependency stands.
func TestCascade_UncitedRevisionFallsBackToTheEdge(t *testing.T) {
	ctx := t.Context()
	fixture := newCascadeWiringFixture(t, 6620)

	// The edge exists but NO citations were ever recorded, which is the state
	// of every artifact minted before MEM-046.
	if err := fixture.repositories.RecordMemoryArtifactDerivedFrom(
		ctx, fixture.descendant.ArtifactID, fixture.ancestor.ArtifactID,
	); err != nil {
		t.Fatal(err)
	}

	outcome, err := fixture.repositories.CascadeMemoryArtifactInvalidationTransitively(ctx,
		CascadeMemoryArtifactInvalidation{
			ProjectID: fixture.projectID, OriginArtifactID: fixture.ancestor.ArtifactID,
			ReasonKind:           MemoryArtifactInvalidationReasonOther,
			DetailRedacted:       "uncited fallback fixture",
			IdempotencyKeyPrefix: "uncited-fallback",
		})
	if err != nil {
		t.Fatal(err)
	}
	var quarantined bool
	for _, id := range outcome.QuarantinedArtifacts {
		if id == fixture.descendant.ArtifactID {
			quarantined = true
		}
	}
	if !quarantined {
		t.Fatalf("an uncited descendant was not quarantined; unknown exposure was read as no exposure: %#v", outcome)
	}
}

// TestResolveContradictionByQuarantine_RefusesAnAlreadyResolvedQuestion:
// resolving twice would cascade twice and record a second resolver over the
// first.
func TestResolveContradictionByQuarantine_RefusesAnAlreadyResolvedQuestion(t *testing.T) {
	ctx := t.Context()
	fixture := newCascadeWiringFixture(t, 6630)
	id := fixture.openContradiction(t, "c-6630")

	if _, err := fixture.repositories.ResolveContradictionByQuarantine(ctx, id, "oracle"); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.ResolveContradictionByQuarantine(ctx, id, "someone-else"); err == nil {
		t.Fatal("resolving an already-resolved contradiction by quarantine must be refused")
	}
}

func TestResolveContradictionByQuarantine_RefusesAnUnknownContradiction(t *testing.T) {
	fixture := newCascadeWiringFixture(t, 6640)
	if _, err := fixture.repositories.ResolveContradictionByQuarantine(
		t.Context(), "no-such-contradiction", "oracle",
	); err == nil {
		t.Fatal("resolving a contradiction that does not exist must be refused")
	}
}

func mustCorrectCascadeDescendant(t *testing.T, fixture *cascadeWiringFixture) domain.MemoryArtifactRevisionID {
	t.Helper()
	newRevisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	content, err := domain.NewRepositoryFactMemoryContent(domain.RepositoryFactContent{
		Repository: fixture.repositoryID, Category: domain.RepositoryFactCategoryTestCommand,
		Statement: "the descendant moved on",
		Binding:   domain.RevisionBinding{Known: true, ExactRevision: "deadbeefcafefeed"},
	})
	if err != nil {
		t.Fatal(err)
	}
	created, err := fixture.repositories.CreateMemoryArtifactCorrection(t.Context(), CreateMemoryArtifactCorrection{
		PriorRevisionID: fixture.descendant.RevisionID, NewRevisionID: newRevisionID,
		CorrectedContent: content, IdempotencyKey: "cascade-descendant-correction",
	})
	if err != nil {
		t.Fatal(err)
	}
	return created.RevisionID
}

// TestResolveContradictionByQuarantine_IsOneTransaction is MEM-057's
// transaction boundary, and the state it prevents.
//
// The three steps used to be three calls, ordered so a partial failure was
// safe. Safe ordering narrows the window; it does not close it -- a failure
// between the cascade's first and last quarantine still left authority-bearing
// descendants of a refuted claim standing.
func TestResolveContradictionByQuarantine_IsOneTransaction(t *testing.T) {
	ctx := t.Context()
	fixture := newCascadeWiringFixture(t, 6700)
	if err := fixture.repositories.CheckAndRecordStatementCitations(
		ctx, fixture.descendant.RevisionID,
		[]MemoryStatementCitation{{Ordinal: 0, CitedRevisionID: fixture.ancestor.RevisionID}},
	); err != nil {
		t.Fatal(err)
	}
	id := fixture.openContradiction(t, "c-6700")

	if _, err := fixture.repositories.ResolveContradictionByQuarantine(ctx, id, "oracle"); err != nil {
		t.Fatal(err)
	}

	// Every part landed together: subject quarantined, descendant quarantined,
	// question closed.
	subject, err := fixture.repositories.GetLatestMemoryArtifactRevision(ctx, fixture.ancestor.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	descendant, err := fixture.repositories.GetLatestMemoryArtifactRevision(ctx, fixture.descendant.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	open, err := fixture.repositories.HasOpenContradiction(ctx, fixture.ancestor.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	switch {
	case subject.Maturity.CanReachAuthority():
		t.Fatalf("the refuted subject is still authority-bearing at %q", subject.Maturity)
	case descendant.Maturity.CanReachAuthority():
		t.Fatalf("a semantic dependent of a refuted claim is still authority-bearing at %q",
			descendant.Maturity)
	case open:
		t.Fatal("the question is still open after everything it settles was applied")
	}

	// And the boundary declares itself enforced, so the honest map and the code
	// cannot drift apart.
	if !MemoryTransactionQuarantineAndCascade.IsAtomicToday() {
		t.Fatal("the boundary reports itself unenforced while the code enforces it")
	}
}

// TestResolveContradictionByQuarantine_LeavesNothingBehindWhenItFails: the
// whole point of one transaction is that a failure leaves the store as it was.
func TestResolveContradictionByQuarantine_LeavesNothingBehindWhenItFails(t *testing.T) {
	ctx := t.Context()
	fixture := newCascadeWiringFixture(t, 6710)
	id := fixture.openContradiction(t, "c-6710")

	// An empty resolver is refused by the resolution step, which runs LAST --
	// so the quarantine and cascade before it must roll back.
	if _, err := fixture.repositories.ResolveContradictionByQuarantine(ctx, id, ""); err == nil {
		t.Fatal("a resolution naming nobody was accepted")
	}
	subject, err := fixture.repositories.GetLatestMemoryArtifactRevision(ctx, fixture.ancestor.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	if !subject.Maturity.CanReachAuthority() {
		t.Fatalf("the subject was quarantined by a resolution that failed: maturity = %q", subject.Maturity)
	}
	open, err := fixture.repositories.HasOpenContradiction(ctx, fixture.ancestor.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	if !open {
		t.Fatal("the question was closed by a resolution that failed")
	}
}
