package storage

import (
	"testing"
)

// TestCreateMemoryRetrievalDecision_AcceptsMaturityNotAuthorityBearing is the
// storage half of MEM-031, and the reason migration 000056 exists.
//
// internal/retrieval/service.go converts a retrievalgate.RejectionReason
// straight into this column with an unchecked string conversion, so the gate
// added in retrievalgate cannot record its own rejection unless the value is
// admitted by memory_retrieval_decisions' CHECK. Before 000056 this insert
// failed the constraint, which would have turned every authority-gate
// rejection into a write error on the retrieval path.
func TestCreateMemoryRetrievalDecision_AcceptsMaturityNotAuthorityBearing(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 5601)
	repositoryID := testRepositoryID(t, 5601)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	artifactID := createMemoryArtifactFixture(t, repositories, projectID, repositoryID, 5601)
	revision, err := repositories.GetLatestMemoryArtifactRevision(ctx, artifactID)
	if err != nil {
		t.Fatal(err)
	}

	if err := repositories.CreateMemoryRetrievalQuery(ctx, CreateMemoryRetrievalQuery{
		ID: "query-5601", ProjectID: projectID, FingerprintSchemaVersion: 1,
		QueryKind: RetrievalQueryExactIdentity,
	}); err != nil {
		t.Fatal(err)
	}
	if err := repositories.CreateMemoryRetrievalCandidate(ctx, CreateMemoryRetrievalCandidate{
		ID: "candidate-5601", QueryID: "query-5601", RevisionID: revision.RevisionID,
		Rank: 1, Channels: []MemoryRetrievalCandidateSource{RetrievalCandidateExactMatch},
	}); err != nil {
		t.Fatal(err)
	}

	detail := "candidate memory-artifact revision maturity candidate does not bear authority"
	if err := repositories.CreateMemoryRetrievalDecision(ctx, CreateMemoryRetrievalDecision{
		ID: "decision-5601", CandidateID: "candidate-5601", Decision: "rejected",
		ReasonKind: RetrievalReasonMaturityNotAuthorityBearing, ReasonDetailRedacted: &detail,
	}); err != nil {
		t.Fatalf("CreateMemoryRetrievalDecision with maturity-not-authority-bearing: %v", err)
	}

	stored, found, err := repositories.GetMemoryRetrievalDecision(ctx, "candidate-5601")
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("GetMemoryRetrievalDecision: the decision just written was not found")
	}
	if stored.ReasonKind != RetrievalReasonMaturityNotAuthorityBearing {
		t.Fatalf("ReasonKind = %q, want %q", stored.ReasonKind, RetrievalReasonMaturityNotAuthorityBearing)
	}
	if stored.Decision != "rejected" {
		t.Fatalf("Decision = %q, want rejected", stored.Decision)
	}
}

// TestCreateMemoryRetrievalDecision_RefusesAcceptedWithAuthorityRejection keeps
// the table's own cross-field CHECK honest through the rebuild: an `accepted`
// decision may only carry an eligible-* reason. Migration 000056 recreated that
// constraint by hand, so this asserts the rebuild did not quietly drop it.
func TestCreateMemoryRetrievalDecision_RefusesAcceptedWithAuthorityRejection(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 5602)
	repositoryID := testRepositoryID(t, 5602)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	artifactID := createMemoryArtifactFixture(t, repositories, projectID, repositoryID, 5602)
	revision, err := repositories.GetLatestMemoryArtifactRevision(ctx, artifactID)
	if err != nil {
		t.Fatal(err)
	}

	if err := repositories.CreateMemoryRetrievalQuery(ctx, CreateMemoryRetrievalQuery{
		ID: "query-5602", ProjectID: projectID, FingerprintSchemaVersion: 1,
		QueryKind: RetrievalQueryExactIdentity,
	}); err != nil {
		t.Fatal(err)
	}
	if err := repositories.CreateMemoryRetrievalCandidate(ctx, CreateMemoryRetrievalCandidate{
		ID: "candidate-5602", QueryID: "query-5602", RevisionID: revision.RevisionID,
		Rank: 1, Channels: []MemoryRetrievalCandidateSource{RetrievalCandidateExactMatch},
	}); err != nil {
		t.Fatal(err)
	}

	if err := repositories.CreateMemoryRetrievalDecision(ctx, CreateMemoryRetrievalDecision{
		ID: "decision-5602", CandidateID: "candidate-5602", Decision: "accepted",
		ReasonKind: RetrievalReasonMaturityNotAuthorityBearing,
	}); err == nil {
		t.Fatal("an accepted decision carrying a rejection reason must be refused by the table's cross-field CHECK")
	}
}

// TestMemoryRetrievalDecisions_StillImmutableAfterRebuild: dropping a table
// drops its triggers, so migration 000056 recreated both immutability
// triggers by hand. If either were missed the rebuild would have silently
// made a durable audit record editable.
func TestMemoryRetrievalDecisions_StillImmutableAfterRebuild(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 5603)
	repositoryID := testRepositoryID(t, 5603)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	artifactID := createMemoryArtifactFixture(t, repositories, projectID, repositoryID, 5603)
	revision, err := repositories.GetLatestMemoryArtifactRevision(ctx, artifactID)
	if err != nil {
		t.Fatal(err)
	}

	if err := repositories.CreateMemoryRetrievalQuery(ctx, CreateMemoryRetrievalQuery{
		ID: "query-5603", ProjectID: projectID, FingerprintSchemaVersion: 1,
		QueryKind: RetrievalQueryExactIdentity,
	}); err != nil {
		t.Fatal(err)
	}
	if err := repositories.CreateMemoryRetrievalCandidate(ctx, CreateMemoryRetrievalCandidate{
		ID: "candidate-5603", QueryID: "query-5603", RevisionID: revision.RevisionID,
		Rank: 1, Channels: []MemoryRetrievalCandidateSource{RetrievalCandidateExactMatch},
	}); err != nil {
		t.Fatal(err)
	}
	if err := repositories.CreateMemoryRetrievalDecision(ctx, CreateMemoryRetrievalDecision{
		ID: "decision-5603", CandidateID: "candidate-5603", Decision: "rejected",
		ReasonKind: RetrievalReasonMaturityNotAuthorityBearing,
	}); err != nil {
		t.Fatal(err)
	}

	for name, statement := range map[string]string{
		"update": `UPDATE memory_retrieval_decisions SET reason_kind = 'no-eligible-item' WHERE id = 'decision-5603'`,
		"delete": `DELETE FROM memory_retrieval_decisions WHERE id = 'decision-5603'`,
	} {
		if _, err := repositories.database.sql.ExecContext(ctx, statement); err == nil {
			t.Fatalf("%s on memory_retrieval_decisions succeeded; the immutability trigger was lost in the 000056 rebuild", name)
		}
	}
}

// TestMemoryRetrievalDecisions_RebuildPreservedTheOtherReasons: a
// create-copy-drop-rename that fat-fingers one value in the recreated CHECK
// would fail only for that reason, and only when something happened to emit
// it. Assert the whole vocabulary round-trips rather than trusting the one
// value this migration was written for.
func TestMemoryRetrievalDecisions_RebuildPreservedTheOtherReasons(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 5604)
	repositoryID := testRepositoryID(t, 5604)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)

	rejections := []MemoryRetrievalDecisionReason{
		RetrievalReasonProjectBoundaryMismatch,
		RetrievalReasonToolchainMismatch,
		RetrievalReasonDependencyMismatch,
		RetrievalReasonInvalidatedEvidence,
		RetrievalReasonAssuranceBelowRequirement,
		RetrievalReasonApplicabilityPredicateFailed,
		RetrievalReasonMaturityNotAuthorityBearing,
		RetrievalReasonEligibleAndRejectedByAgent,
		RetrievalReasonNoEligibleItem,
	}
	accepted := []MemoryRetrievalDecisionReason{
		RetrievalReasonEligibleAndUsed,
		RetrievalReasonEligibleAndAdapted,
	}

	seed := 5604
	insert := func(reason MemoryRetrievalDecisionReason, decision string) {
		t.Helper()
		seed++
		artifactID := createMemoryArtifactFixture(t, repositories, projectID, repositoryID, seed)
		revision, err := repositories.GetLatestMemoryArtifactRevision(ctx, artifactID)
		if err != nil {
			t.Fatal(err)
		}
		queryID := "query-" + string(reason)
		candidateID := "candidate-" + string(reason)
		if err := repositories.CreateMemoryRetrievalQuery(ctx, CreateMemoryRetrievalQuery{
			ID: queryID, ProjectID: projectID, FingerprintSchemaVersion: 1,
			QueryKind: RetrievalQueryExactIdentity,
		}); err != nil {
			t.Fatal(err)
		}
		if err := repositories.CreateMemoryRetrievalCandidate(ctx, CreateMemoryRetrievalCandidate{
			ID: candidateID, QueryID: queryID, RevisionID: revision.RevisionID,
			Rank: 1, Channels: []MemoryRetrievalCandidateSource{RetrievalCandidateExactMatch},
		}); err != nil {
			t.Fatal(err)
		}
		if err := repositories.CreateMemoryRetrievalDecision(ctx, CreateMemoryRetrievalDecision{
			ID: "decision-" + string(reason), CandidateID: candidateID,
			Decision: decision, ReasonKind: reason,
		}); err != nil {
			t.Fatalf("reason %q (%s) was refused after the 000056 rebuild: %v", reason, decision, err)
		}
	}

	for _, reason := range rejections {
		insert(reason, "rejected")
	}
	for _, reason := range accepted {
		insert(reason, "accepted")
	}
}
