package retrieval

import (
	"context"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

// MEM-030. Routing evidence is admissible for spending decisions and
// inadmissible as evidence a program is right. The rule lives in one gate
// rather than at each callsite, for the same reason similarity is refused
// structurally: a per-callsite rule is one a future callsite forgets.

// TestRunPreWorkGate_RefusesASpendDomainCandidateAndRecordsWhy drives the whole
// path, because the reason has to survive a closed CHECK to be worth having.
func TestRunPreWorkGate_RefusesASpendDomainCandidateAndRecordsWhy(t *testing.T) {
	ctx := context.Background()
	repositories := newTestRepositories(t)
	service, err := NewService(repositories)
	if err != nil {
		t.Fatal(err)
	}
	projectID, repositoryID := mustCreateProjectAndRepository(t, repositories)
	task := mustBuildTaskFingerprint(t, projectID, repositoryID, domain.AssuranceLevelRuntimeOnly)

	_, correctness := mustCreateRepositoryFactArtifact(t, repositories, projectID, repositoryID, "go test ./... (correctness)")
	spendArtifact, spendRevision := mustCreateRepositoryFactArtifact(t, repositories, projectID, repositoryID, "this shape has historically cost two rungs")
	// The grain is what the gate reads, so the fixture changes the grain --
	// not the kind, which no current kind maps to spend anyway. MEM-051 adds
	// the routing-evidence kind; this gate is in place before it arrives.
	grain, found, err := repositories.GetMemoryArtifactGrain(ctx, spendArtifact)
	if err != nil || !found {
		t.Fatalf("read grain: %v (found=%v)", err, found)
	}
	grain.Domain = storage.MemoryDomainSpend
	if err := repositories.SetMemoryArtifactGrain(ctx, spendArtifact, grain); err != nil {
		t.Fatal(err)
	}

	queryID := newTestQueryID(t, "admissibility")
	result, err := service.RunPreWorkGate(ctx, PreWorkGateInput{
		QueryID: queryID, ProjectID: projectID,
		Boundary: domain.MemoryQueryProjectBoundary{Project: projectID},
		Task:     task,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Considered != 2 {
		t.Fatalf("considered = %d, want both candidates evaluated", result.Considered)
	}
	if len(result.Eligible) != 1 || result.Eligible[0].RevisionID != correctness {
		t.Fatalf("eligible = %#v, want only the correctness-domain candidate", result.Eligible)
	}

	// The refusal is recorded under its own reason, which needs migration
	// 000063 to be admitted by the column's CHECK at all.
	decision, found, err := repositories.GetMemoryRetrievalDecision(ctx, deriveCandidateID(queryID, spendRevision))
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("no decision was recorded for the refused spend-domain candidate")
	}
	if decision.Decision != "rejected" {
		t.Fatalf("decision = %q, want rejected", decision.Decision)
	}
	if decision.ReasonKind != storage.RetrievalReasonAdmissibilityDomainNotCorrectness {
		t.Fatalf("reason = %q, want %q: a reader must not read this as a defect in the memory",
			decision.ReasonKind, storage.RetrievalReasonAdmissibilityDomainNotCorrectness)
	}
}

// TestRunPreWorkGate_RefusesANavigationDomainCandidate: every derived
// projection is a signpost to evidence, never a stronger version of it, so a
// summary can no more decide correctness than routing evidence can.
func TestRunPreWorkGate_RefusesANavigationDomainCandidate(t *testing.T) {
	ctx := context.Background()
	repositories := newTestRepositories(t)
	service, err := NewService(repositories)
	if err != nil {
		t.Fatal(err)
	}
	projectID, repositoryID := mustCreateProjectAndRepository(t, repositories)
	task := mustBuildTaskFingerprint(t, projectID, repositoryID, domain.AssuranceLevelRuntimeOnly)

	artifactID, _ := mustCreateRepositoryFactArtifact(t, repositories, projectID, repositoryID, "a signpost to where the evidence lives")
	grain, _, err := repositories.GetMemoryArtifactGrain(ctx, artifactID)
	if err != nil {
		t.Fatal(err)
	}
	grain.Domain = storage.MemoryDomainNavigation
	if err := repositories.SetMemoryArtifactGrain(ctx, artifactID, grain); err != nil {
		t.Fatal(err)
	}

	result, err := service.RunPreWorkGate(ctx, PreWorkGateInput{
		QueryID: newTestQueryID(t, "navigation"), ProjectID: projectID,
		Boundary: domain.MemoryQueryProjectBoundary{Project: projectID},
		Task:     task,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Eligible) != 0 {
		t.Fatalf("eligible = %#v, want nothing: a navigation-domain memory reached a correctness gate", result.Eligible)
	}
	if !result.FellBack {
		t.Fatal("nothing was eligible and no fallback was recorded")
	}
}
