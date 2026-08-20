package storage

import (
	"errors"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-035. A wrong fact promotes itself, and until now no person could remove
// it short of editing SQLite. Every mutation here carries an approval identity
// and writes an audit row, because the moment a person can remove a memory the
// removal has to be as traceable as the extraction was.

type curationFixture struct {
	repositories *Repositories
	projectID    domain.ProjectID
	repositoryID domain.RepositoryID
	artifactID   domain.MemoryArtifactID
	revisionID   domain.MemoryArtifactRevisionID
}

func newCurationFixture(t *testing.T, seed int) *curationFixture {
	t.Helper()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, seed)
	repositoryID := testRepositoryID(t, seed+1)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	artifactID := createMemoryArtifactFixture(t, repositories, projectID, repositoryID, seed+10)
	revision, err := repositories.GetLatestMemoryArtifactRevision(t.Context(), artifactID)
	if err != nil {
		t.Fatal(err)
	}
	return &curationFixture{
		repositories: repositories, projectID: projectID, repositoryID: repositoryID,
		artifactID: artifactID, revisionID: revision.RevisionID,
	}
}

func (fixture *curationFixture) request(key string) MemoryCurationRequest {
	return MemoryCurationRequest{
		ArtifactID: fixture.artifactID, ApprovalID: "approval-person-1",
		ReasonRedacted: "a person reviewed this and decided", IdempotencyKey: key,
	}
}

// TestCurateMemoryArtifactQuarantine_RemovesAuthorityAndRecordsWho.
func TestCurateMemoryArtifactQuarantine_RemovesAuthorityAndRecordsWho(t *testing.T) {
	ctx := t.Context()
	fixture := newCurationFixture(t, 10900)

	if err := fixture.repositories.CurateMemoryArtifactQuarantine(ctx, fixture.request("q1")); err != nil {
		t.Fatal(err)
	}
	revision, err := fixture.repositories.GetLatestMemoryArtifactRevision(ctx, fixture.artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if revision.Maturity != domain.MaturityStateQuarantined {
		t.Fatalf("maturity = %q, want quarantined", revision.Maturity)
	}
	events, err := fixture.repositories.ListMemoryCurationEvents(ctx, fixture.artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Operation != CurationQuarantine {
		t.Fatalf("events = %#v, want the quarantine recorded", events)
	}
	if events[0].ApprovalID == "" || events[0].ReasonRedacted == "" {
		t.Fatal("a curation was recorded with no approver or no reason")
	}
}

// TestCurateMemoryArtifact_EveryMutationNeedsAnApproverAndAReason.
//
// A curation with no approver is a mutation nobody authorised, and one with no
// reason cannot be reviewed later. Both are refused before anything is written.
func TestCurateMemoryArtifact_EveryMutationNeedsAnApproverAndAReason(t *testing.T) {
	ctx := t.Context()
	fixture := newCurationFixture(t, 11000)
	for name, mutate := range map[string]func(*MemoryCurationRequest){
		"no approver":        func(r *MemoryCurationRequest) { r.ApprovalID = "" },
		"no reason":          func(r *MemoryCurationRequest) { r.ReasonRedacted = "" },
		"no idempotency key": func(r *MemoryCurationRequest) { r.IdempotencyKey = "" },
		"no artifact":        func(r *MemoryCurationRequest) { r.ArtifactID = domain.MemoryArtifactID{} },
	} {
		request := fixture.request("refused")
		mutate(&request)
		if err := fixture.repositories.CurateMemoryArtifactQuarantine(ctx, request); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	// Nothing was written by any of them.
	events, err := fixture.repositories.ListMemoryCurationEvents(ctx, fixture.artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 0 {
		t.Fatalf("events = %#v, want none: every refusal happened before any write", events)
	}
}

// TestCurateMemoryArtifactCorrection_RefusesAClaimThatCannotReachAuthority.
//
// A quarantined claim cannot be edited back into life: that would let a
// correction do what the maturity lattice forbids. It needs a new identity.
func TestCurateMemoryArtifactCorrection_RefusesAClaimThatCannotReachAuthority(t *testing.T) {
	ctx := t.Context()
	fixture := newCurationFixture(t, 11100)
	if err := fixture.repositories.CurateMemoryArtifactQuarantine(ctx, fixture.request("q")); err != nil {
		t.Fatal(err)
	}
	newRevisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	content, err := domain.NewRepositoryFactMemoryContent(domain.RepositoryFactContent{
		Repository: fixture.repositoryID, Category: domain.RepositoryFactCategoryTestCommand,
		Statement: "a person's corrected wording",
		Binding:   domain.RevisionBinding{Known: true, ExactRevision: "deadbeefcafefeed"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = fixture.repositories.CurateMemoryArtifactCorrection(ctx, fixture.request("c"), newRevisionID, content)
	if err == nil {
		t.Fatal("a quarantined claim was edited back into life")
	}
	if !errors.Is(err, domain.ErrMemoryArtifactCorrectionRequiresNewIdentity) &&
		!strings.Contains(err.Error(), "identity") {
		t.Fatalf("error = %v, want it to say a new identity is required", err)
	}
}

// TestCurateMemoryArtifactCorrection_AppliesAndRecords.
func TestCurateMemoryArtifactCorrection_AppliesAndRecords(t *testing.T) {
	ctx := t.Context()
	fixture := newCurationFixture(t, 11200)
	newRevisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	content, err := domain.NewRepositoryFactMemoryContent(domain.RepositoryFactContent{
		Repository: fixture.repositoryID, Category: domain.RepositoryFactCategoryTestCommand,
		Statement: "a person's corrected wording",
		Binding:   domain.RevisionBinding{Known: true, ExactRevision: "deadbeefcafefeed"},
	})
	if err != nil {
		t.Fatal(err)
	}
	record, err := fixture.repositories.CurateMemoryArtifactCorrection(
		ctx, fixture.request("c1"), newRevisionID, content)
	if err != nil {
		t.Fatal(err)
	}
	if record.RevisionID != newRevisionID || record.Maturity != domain.MaturityStateCandidate {
		t.Fatalf("record = %#v, want a new candidate revision", record)
	}
	events, err := fixture.repositories.ListMemoryCurationEvents(ctx, fixture.artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Operation != CurationCorrect {
		t.Fatalf("events = %#v, want the correction recorded", events)
	}
}

// TestCurateMemoryArtifactDeletion_RefusesWhenTheCascadeSetMoved is the
// ticket's own Verify.
//
// Between the preview and the approval, another run can derive something new
// from the target -- and deleting then removes an artifact nobody agreed to
// lose.
func TestCurateMemoryArtifactDeletion_RefusesWhenTheCascadeSetMoved(t *testing.T) {
	ctx := t.Context()
	fixture := newCurationFixture(t, 11300)

	_, approved, err := fixture.repositories.PreviewMemoryArtifactCuration(ctx, fixture.artifactID)
	if err != nil {
		t.Fatal(err)
	}

	// Something derives from the target after the approver looked.
	descendant := createMemoryArtifactFixture(t, fixture.repositories,
		fixture.projectID, fixture.repositoryID, 11320)
	if err := fixture.repositories.RecordMemoryArtifactDerivedFrom(ctx, descendant, fixture.artifactID); err != nil {
		t.Fatal(err)
	}

	_, err = fixture.repositories.CurateMemoryArtifactDeletion(ctx, fixture.request("d1"), approved)
	if err == nil {
		t.Fatal("a deletion ran against a cascade set the approver never saw")
	}
	if !strings.Contains(err.Error(), "changed since it was previewed") {
		t.Fatalf("error = %v", err)
	}
	// And nothing was deleted or recorded.
	artifact, found, err := findMemoryArtifact(ctx, fixture.repositories.database.sql, fixture.artifactID)
	if err != nil || !found {
		t.Fatalf("find artifact: %v (found=%v)", err, found)
	}
	if artifact.DeletedAt != nil {
		t.Fatal("the target was deleted by a refused deletion")
	}
}

// TestCurateMemoryArtifactDeletion_DeletesAgainstAPreviewThatStillHolds.
func TestCurateMemoryArtifactDeletion_DeletesAgainstAPreviewThatStillHolds(t *testing.T) {
	ctx := t.Context()
	fixture := newCurationFixture(t, 11400)
	preview, approved, err := fixture.repositories.PreviewMemoryArtifactCuration(ctx, fixture.artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Target != fixture.artifactID {
		t.Fatalf("preview = %#v, want it to describe the target", preview)
	}

	outcome, err := fixture.repositories.CurateMemoryArtifactDeletion(ctx, fixture.request("d1"), approved)
	if err != nil {
		t.Fatal(err)
	}
	if len(outcome.DeletedArtifacts) == 0 {
		t.Fatalf("outcome = %#v, want the target deleted", outcome)
	}
	events, err := fixture.repositories.ListMemoryCurationEvents(ctx, fixture.artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Operation != CurationDelete {
		t.Fatalf("events = %#v, want the deletion recorded", events)
	}
	if events[0].CascadeSetSHA256 != approved {
		t.Fatalf("cascade digest = %q, want the set the approver saw", events[0].CascadeSetSHA256)
	}
}

// TestCurateMemoryArtifactDeletion_RefusesAnUnapprovedCascadeDigest: a delete
// that named no cascade set was never previewed, and preview-then-delete is the
// whole safety property.
func TestCurateMemoryArtifactDeletion_RefusesAnUnapprovedCascadeDigest(t *testing.T) {
	fixture := newCurationFixture(t, 11500)
	if _, err := fixture.repositories.CurateMemoryArtifactDeletion(
		t.Context(), fixture.request("d"), ""); err == nil {
		t.Fatal("a deletion with no previewed cascade set was accepted")
	}
}

// TestMemoryCurationEvents_AreImmutableAndOnlyADeleteCarriesACascade.
func TestMemoryCurationEvents_AreImmutableAndOnlyADeleteCarriesACascade(t *testing.T) {
	ctx := t.Context()
	fixture := newCurationFixture(t, 11600)
	if err := fixture.repositories.CurateMemoryArtifactRetirement(ctx, fixture.request("r1")); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.database.sql.ExecContext(ctx,
		`UPDATE memory_curation_events SET approval_id = 'somebody-else'`); err == nil {
		t.Fatal("a curation audit row was rewritten by the person it records")
	}
	if _, err := fixture.repositories.database.sql.ExecContext(ctx,
		`DELETE FROM memory_curation_events`); err == nil {
		t.Fatal("a curation audit row was deleted")
	}
	// A quarantine naming a cascade set would claim one was previewed for an
	// operation that previews nothing.
	if _, err := fixture.repositories.database.sql.ExecContext(ctx,
		`INSERT INTO memory_curation_events
		 (artifact_id, revision_id, operation, approval_id, reason_redacted,
		  cascade_set_sha256, idempotency_key, recorded_at_unix_micros)
		 VALUES (?, NULL, 'quarantine', 'a', 'b', ?, 'k', 1)`,
		fixture.artifactID, strings.Repeat("a", 64)); err == nil {
		t.Fatal("a quarantine claimed a previewed cascade set")
	}
}

// TestMemoryCascadeSetDigest_IsOrderIndependent: two previews listing the same
// artifacts describe the same deletion whatever order the graph walk emitted
// them in, and an order-sensitive digest would refuse a valid approval.
func TestMemoryCascadeSetDigest_IsOrderIndependent(t *testing.T) {
	first := testMemoryArtifactID(t, 11700)
	second := testMemoryArtifactID(t, 11710)
	forward := MemoryCascadeSetDigest([]domain.MemoryArtifactID{first, second})
	reverse := MemoryCascadeSetDigest([]domain.MemoryArtifactID{second, first})
	if forward != reverse {
		t.Fatal("the same cascade set in two orders produced two digests")
	}
	if forward == MemoryCascadeSetDigest([]domain.MemoryArtifactID{first}) {
		t.Fatal("a subset shares the whole set's digest")
	}
}
