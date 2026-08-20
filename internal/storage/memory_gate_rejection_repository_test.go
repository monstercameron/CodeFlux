package storage

import (
	"strconv"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-039. Every rejection has carried a typed reason and a durable decision
// row since M21-072, and nothing has ever read one.

type gateRejectionFixture struct {
	repositories *Repositories
	projectID    domain.ProjectID
	repositoryID domain.RepositoryID
	artifactID   domain.MemoryArtifactID
	revisionID   domain.MemoryArtifactRevisionID
	queries      int
}

func newGateRejectionFixture(t *testing.T, seed int) *gateRejectionFixture {
	t.Helper()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, seed)
	repositoryID := testRepositoryID(t, seed+1)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	artifactID := createMemoryArtifactFixture(t, repositories, projectID, repositoryID, seed+2)
	revision, err := repositories.GetLatestMemoryArtifactRevision(t.Context(), artifactID)
	if err != nil {
		t.Fatal(err)
	}
	return &gateRejectionFixture{
		repositories: repositories, projectID: projectID, repositoryID: repositoryID,
		artifactID: artifactID, revisionID: revision.RevisionID,
	}
}

// refuse records one gate refusal of this artifact, in its own retrieval query
// -- which is what production does: one query per pre-work pass.
func (fixture *gateRejectionFixture) refuse(
	t *testing.T, reason MemoryRetrievalDecisionReason, detail string,
) {
	t.Helper()
	ctx := t.Context()
	fixture.queries++
	suffix := strconv.Itoa(fixture.queries)
	queryID := "gate-rejection-query-" + suffix
	candidateID := "gate-rejection-candidate-" + suffix
	if err := fixture.repositories.CreateMemoryRetrievalQuery(ctx, CreateMemoryRetrievalQuery{
		ID: queryID, ProjectID: fixture.projectID, FingerprintSchemaVersion: 1,
		QueryKind: RetrievalQueryExactIdentity,
	}); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.CreateMemoryRetrievalCandidate(ctx, CreateMemoryRetrievalCandidate{
		ID: candidateID, QueryID: queryID, RevisionID: fixture.revisionID, Rank: 1,
		Channels: []MemoryRetrievalCandidateSource{RetrievalCandidateExactMatch},
	}); err != nil {
		t.Fatal(err)
	}
	input := CreateMemoryRetrievalDecision{
		ID: "gate-rejection-decision-" + suffix, CandidateID: candidateID,
		Decision: "rejected", ReasonKind: reason,
	}
	if detail != "" {
		input.ReasonDetailRedacted = &detail
	}
	if err := fixture.repositories.CreateMemoryRetrievalDecision(ctx, input); err != nil {
		t.Fatal(err)
	}
}

// TestListMemoryArtifactGateRejections_GroupsByReasonMostFrequentFirst is the
// answer the inspector needs: not forty rows saying the same thing, but one
// row saying it forty times.
func TestListMemoryArtifactGateRejections_GroupsByReasonMostFrequentFirst(t *testing.T) {
	fixture := newGateRejectionFixture(t, 7300)
	fixture.refuse(t, RetrievalReasonToolchainMismatch, "")
	fixture.refuse(t, RetrievalReasonToolchainMismatch, "")
	fixture.refuse(t, RetrievalReasonToolchainMismatch, "go 1.26.0 is not go 1.25.0")
	fixture.refuse(t, RetrievalReasonAssuranceBelowRequirement, "runtime-only is below contract-checked")

	groups, err := fixture.repositories.ListMemoryArtifactGateRejections(t.Context(), fixture.artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 {
		t.Fatalf("groups = %#v, want one per reason", groups)
	}
	if groups[0].ReasonKind != RetrievalReasonToolchainMismatch || groups[0].Count != 3 {
		t.Fatalf("groups[0] = %#v, want the toolchain mismatch counted three times and ranked first", groups[0])
	}
	if groups[1].ReasonKind != RetrievalReasonAssuranceBelowRequirement || groups[1].Count != 1 {
		t.Fatalf("groups[1] = %#v", groups[1])
	}
	if groups[0].LatestDetailRedacted != "go 1.26.0 is not go 1.25.0" {
		t.Fatalf("latest detail = %q, want the most recent refusal's own detail", groups[0].LatestDetailRedacted)
	}
	if groups[0].LatestAt.IsZero() {
		t.Fatal("latest refusal carries no timestamp: a reason that stopped firing and one that fired this morning look identical")
	}
}

// TestListMemoryArtifactGateRejections_ExcludesAcceptances: an accepted
// candidate is not a refusal, and counting one as such would tell a reader the
// memory is failing when it is working.
func TestListMemoryArtifactGateRejections_ExcludesAcceptances(t *testing.T) {
	fixture := newGateRejectionFixture(t, 7310)
	ctx := t.Context()
	if err := fixture.repositories.CreateMemoryRetrievalQuery(ctx, CreateMemoryRetrievalQuery{
		ID: "accepted-query", ProjectID: fixture.projectID, FingerprintSchemaVersion: 1,
		QueryKind: RetrievalQueryExactIdentity,
	}); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.CreateMemoryRetrievalCandidate(ctx, CreateMemoryRetrievalCandidate{
		ID: "accepted-candidate", QueryID: "accepted-query", RevisionID: fixture.revisionID, Rank: 1,
		Channels: []MemoryRetrievalCandidateSource{RetrievalCandidateExactMatch},
	}); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.CreateMemoryRetrievalDecision(ctx, CreateMemoryRetrievalDecision{
		ID: "accepted-decision", CandidateID: "accepted-candidate",
		Decision: "accepted", ReasonKind: RetrievalReasonEligibleAndUsed,
	}); err != nil {
		t.Fatal(err)
	}

	groups, err := fixture.repositories.ListMemoryArtifactGateRejections(ctx, fixture.artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 0 {
		t.Fatalf("groups = %#v, want none: an accepted candidate is not a refusal", groups)
	}
}

// TestListMemoryArtifactGateRejections_NeverRefusedIsEmptyNotAnError: "never
// refused" and "never retrieved" are both empty here, and the caller answers
// the second question elsewhere. What matters is that neither is an error.
func TestListMemoryArtifactGateRejections_NeverRefusedIsEmptyNotAnError(t *testing.T) {
	fixture := newGateRejectionFixture(t, 7320)
	groups, err := fixture.repositories.ListMemoryArtifactGateRejections(t.Context(), fixture.artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 0 {
		t.Fatalf("groups = %#v, want none", groups)
	}
}

// TestListMemoryArtifactGateRejections_IsArtifactScoped: a re-worded fact is
// the same claim, so a gate that refused revision 2 for the reason it refused
// revision 1 refused the same claim twice.
func TestListMemoryArtifactGateRejections_IsArtifactScoped(t *testing.T) {
	fixture := newGateRejectionFixture(t, 7330)
	ctx := t.Context()
	fixture.refuse(t, RetrievalReasonToolchainMismatch, "")

	// Correct the artifact: same claim, new revision.
	newRevisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.CreateMemoryArtifactCorrection(ctx, CreateMemoryArtifactCorrection{
		PriorRevisionID: fixture.revisionID, NewRevisionID: newRevisionID,
		CorrectedContent: testRepositoryFactContent(t, fixture.repositoryID, "go vet ./... (reworded)"),
		IdempotencyKey:   "gate-rejection-correction",
	}); err != nil {
		t.Fatal(err)
	}
	fixture.revisionID = newRevisionID
	fixture.refuse(t, RetrievalReasonToolchainMismatch, "")

	groups, err := fixture.repositories.ListMemoryArtifactGateRejections(ctx, fixture.artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || groups[0].Count != 2 {
		t.Fatalf("groups = %#v, want both revisions' refusals counted against the one claim", groups)
	}
}

func TestListMemoryArtifactGateRejections_RefusesAnEmptyArtifact(t *testing.T) {
	fixture := newGateRejectionFixture(t, 7340)
	if _, err := fixture.repositories.ListMemoryArtifactGateRejections(t.Context(), domain.MemoryArtifactID{}); err == nil {
		t.Fatal("an empty artifact ID was answered rather than refused")
	}
}
