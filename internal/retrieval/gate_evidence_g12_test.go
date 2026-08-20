package retrieval

import (
	"context"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

// MEM-G12. A candidate- or retired-maturity artifact is provably unreachable
// from injection: filtered at the discovery source, and refused by the
// authority-bearing gate if any channel ever discovers one anyway.

// mustCreateUnpromotedArtifact mints an artifact and leaves it where minting
// leaves it: candidate. Every other fixture in this package promotes, because
// nothing else would be eligible; this one exists to prove that is required.
func mustCreateUnpromotedArtifact(
	t *testing.T,
	repositories *storage.Repositories,
	projectID domain.ProjectID,
	repositoryID domain.RepositoryID,
	statement string,
) (domain.MemoryArtifactID, domain.MemoryArtifactRevisionID) {
	t.Helper()
	ctx := context.Background()
	artifactID, err := domain.NewMemoryArtifactID()
	if err != nil {
		t.Fatal(err)
	}
	revisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	content, err := domain.NewRepositoryFactMemoryContent(domain.RepositoryFactContent{
		Repository: repositoryID, Category: domain.RepositoryFactCategoryTestCommand,
		Statement: statement, Binding: domain.RevisionBinding{Known: true, ExactRevision: "deadbeefcafefeed"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateMemoryArtifact(ctx, storage.CreateMemoryArtifact{
		ArtifactID: artifactID, RevisionID: revisionID, ProjectID: projectID,
		Content: content, IdempotencyKey: revisionID.String(),
	}); err != nil {
		t.Fatal(err)
	}
	mustLinkAssuranceEvidence(t, repositories, projectID, repositoryID, revisionID, domain.AssuranceLevelFullyEvaluated)
	return artifactID, revisionID
}

// TestGateEvidenceG12_NeverPromotedIsNotEvenDiscovered is the source filter.
//
// The artifact passes every other gate -- same project, same repository, no
// predicates, fully-evaluated evidence -- so maturity is the only thing
// standing between it and injection.
func TestGateEvidenceG12_NeverPromotedIsNotEvenDiscovered(t *testing.T) {
	ctx := context.Background()
	repositories := newTestRepositories(t)
	service, err := NewService(repositories)
	if err != nil {
		t.Fatal(err)
	}
	projectID, repositoryID := mustCreateProjectAndRepository(t, repositories)
	task := mustBuildTaskFingerprint(t, projectID, repositoryID, domain.AssuranceLevelRuntimeOnly)
	mustCreateUnpromotedArtifact(t, repositories, projectID, repositoryID, "go test ./... (never promoted)")

	queryID := newTestQueryID(t, "g12-candidate")
	result, err := service.RunPreWorkGate(ctx, PreWorkGateInput{
		QueryID: queryID, ProjectID: projectID,
		Boundary: domain.MemoryQueryProjectBoundary{Project: projectID},
		Task:     task,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Considered != 0 {
		t.Fatalf("considered = %d, want 0: a never-promoted artifact reached the gate sequence", result.Considered)
	}
	if len(result.Eligible) != 0 {
		t.Fatalf("eligible = %#v, want nothing", result.Eligible)
	}
	candidates, err := repositories.ListMemoryRetrievalCandidatesForQuery(ctx, queryID)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 0 {
		t.Fatalf("candidates = %#v, want none logged: discovery is where this is refused", candidates)
	}
}

// TestGateEvidenceG12_RetiredIsNotEvenDiscovered: retired is terminal, so the
// filter costs nothing that could ever come back.
func TestGateEvidenceG12_RetiredIsNotEvenDiscovered(t *testing.T) {
	ctx := context.Background()
	repositories := newTestRepositories(t)
	service, err := NewService(repositories)
	if err != nil {
		t.Fatal(err)
	}
	projectID, repositoryID := mustCreateProjectAndRepository(t, repositories)
	task := mustBuildTaskFingerprint(t, projectID, repositoryID, domain.AssuranceLevelRuntimeOnly)
	_, revisionID := mustCreateRepositoryFactArtifact(t, repositories, projectID, repositoryID, "go test ./... (retired)")
	if _, err := repositories.TransitionMemoryArtifactMaturity(ctx, storage.TransitionMemoryArtifactMaturity{
		RevisionID: revisionID, From: domain.MaturityStateValidated, To: domain.MaturityStateRetired,
		ReasonKind:     storage.MemoryArtifactInvalidationReasonOther,
		DetailRedacted: "g12: the fact no longer describes anything this project does",
		IdempotencyKey: "g12-retire-" + revisionID.String(),
	}); err != nil {
		t.Fatal(err)
	}

	result, err := service.RunPreWorkGate(ctx, PreWorkGateInput{
		QueryID: newTestQueryID(t, "g12-retired"), ProjectID: projectID,
		Boundary: domain.MemoryQueryProjectBoundary{Project: projectID},
		Task:     task,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Considered != 0 || len(result.Eligible) != 0 {
		t.Fatalf("considered = %d eligible = %#v, want a retired artifact discovered by nothing",
			result.Considered, result.Eligible)
	}
}

// TestGateEvidenceG12_QuarantinedIsStillRecorded is the other half of the rule,
// and the reason the filter is not simply "not authority-bearing".
//
// Quarantined and invalidated LOST authority for cause. The recorded rejection
// explaining that is a fact a reader needs at retrieval time, so those two are
// discovered, gated, and refused with a reason -- not filtered into silence.
func TestGateEvidenceG12_QuarantinedIsStillRecorded(t *testing.T) {
	ctx := context.Background()
	repositories := newTestRepositories(t)
	service, err := NewService(repositories)
	if err != nil {
		t.Fatal(err)
	}
	projectID, repositoryID := mustCreateProjectAndRepository(t, repositories)
	task := mustBuildTaskFingerprint(t, projectID, repositoryID, domain.AssuranceLevelRuntimeOnly)
	_, revisionID := mustCreateRepositoryFactArtifact(t, repositories, projectID, repositoryID, "go test ./... (quarantined)")
	if _, err := repositories.TransitionMemoryArtifactMaturity(ctx, storage.TransitionMemoryArtifactMaturity{
		RevisionID: revisionID, From: domain.MaturityStateValidated, To: domain.MaturityStateQuarantined,
		ReasonKind:     storage.MemoryArtifactInvalidationReasonOther,
		DetailRedacted: "g12: quarantined for cause, and the ledger must say so",
		IdempotencyKey: "g12-quarantine-" + revisionID.String(),
	}); err != nil {
		t.Fatal(err)
	}

	queryID := newTestQueryID(t, "g12-quarantined")
	result, err := service.RunPreWorkGate(ctx, PreWorkGateInput{
		QueryID: queryID, ProjectID: projectID,
		Boundary: domain.MemoryQueryProjectBoundary{Project: projectID},
		Task:     task,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Considered != 1 {
		t.Fatalf("considered = %d, want the quarantined artifact evaluated so its refusal is recorded",
			result.Considered)
	}
	if len(result.Eligible) != 0 {
		t.Fatalf("eligible = %#v, want nothing", result.Eligible)
	}
	decision, found, err := repositories.GetMemoryRetrievalDecision(ctx, deriveCandidateID(queryID, revisionID))
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("a quarantined artifact was refused with no recorded reason: the ledger cannot explain the retrieval")
	}
	if decision.Decision != "rejected" {
		t.Fatalf("decision = %q, want rejected", decision.Decision)
	}
}

// TestMaturityStateDiscoverableForRetrieval_IsTheSourceFilter expresses the
// rule once, so a callsite cannot compare against a literal and get it wrong.
func TestMaturityStateDiscoverableForRetrieval_IsTheSourceFilter(t *testing.T) {
	for state, want := range map[domain.MaturityState]bool{
		domain.MaturityStateValidated:              true,
		domain.MaturityStatePreferredForExperiment: true,
		domain.MaturityStateQuarantined:            true,
		domain.MaturityStateInvalidated:            true,
		domain.MaturityStateCandidate:              false,
		domain.MaturityStateRetired:                false,
		"not-a-state":                              false,
	} {
		if got := state.DiscoverableForRetrieval(); got != want {
			t.Fatalf("%q discoverable = %v, want %v", state, got, want)
		}
	}
}
