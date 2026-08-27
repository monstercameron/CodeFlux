package storage

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// PIPE-171v3. GetApproval is the read the final evidence report depends on to
// state the authority a run proceeded under instead of asserting it, so the
// question worth asking of it is not whether it finds an approval but whether
// it can be made to find the WRONG one.

// TestPIPE171v3_AnApprovalIsNotReadableThroughAnotherTasksIdentity is the
// boundary probe.
//
// The approval ID alone is enough to name a row; the task scope is what keeps
// one task from reading another's authority. A reader that dropped the scope
// would still pass every happy-path test, and the report it feeds would state
// a granted approval that belongs to a different task -- authority laundering
// that reads as provenance.
func TestPIPE171v3_AnApprovalIsNotReadableThroughAnotherTasksIdentity(
	t *testing.T,
) {
	fixture := newVirtualOutputFixture(t, 1740)
	other := mustCreateArtifactTask(
		t, fixture.repositories, fixture.projectID, testRepositoryID(t, 1741), 1746)

	approvalID, err := domain.NewApprovalID()
	if err != nil {
		t.Fatal(err)
	}
	approval, err := fixture.repositories.CreateApproval(t.Context(), CreateApproval{
		ID: approvalID, TaskID: fixture.taskID,
		Scope: "plan revision 1", RequestReason: "the owning task's own approval",
		IdempotencyKey: "pipe171v3-owning-task",
	})
	if err != nil {
		t.Fatal(err)
	}

	// The owning task reads it.
	if _, err := fixture.repositories.GetApproval(
		t.Context(), fixture.taskID, approval.ID); err != nil {
		t.Fatalf("the owning task could not read its own approval: %v", err)
	}

	// A different task, naming the same approval, must find nothing.
	leaked, err := fixture.repositories.GetApproval(t.Context(), other, approval.ID)
	if err == nil {
		t.Fatalf("task %s read task %s's approval (state %q, scope %q)",
			other, fixture.taskID, leaked.State, leaked.Scope)
	}
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("a cross-task probe reported %v; it must be indistinguishable "+
			"from an approval that does not exist, or the error itself "+
			"confirms the identity", err)
	}
	// Nothing about the real row may leak through the refusal.
	if strings.Contains(err.Error(), "plan revision 1") ||
		strings.Contains(err.Error(), string(approval.State)) {
		t.Errorf("the cross-task refusal quotes the approval it refused: %v", err)
	}
}

// TestPIPE171v3_AResolvedApprovalReadsBackAsResolvedUnderItsOwnTask keeps the
// state the report quotes tied to the durable row rather than to the request.
func TestPIPE171v3_AResolvedApprovalReadsBackAsResolvedUnderItsOwnTask(
	t *testing.T,
) {
	fixture := newVirtualOutputFixture(t, 1750)
	approvalID, err := domain.NewApprovalID()
	if err != nil {
		t.Fatal(err)
	}
	created, err := fixture.repositories.CreateApproval(t.Context(), CreateApproval{
		ID: approvalID, TaskID: fixture.taskID,
		Scope: "plan revision 1", RequestReason: "pending until resolved",
		IdempotencyKey: "pipe171v3-resolution",
	})
	if err != nil {
		t.Fatal(err)
	}
	pending, err := fixture.repositories.GetApproval(
		t.Context(), fixture.taskID, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if pending.State != domain.ApprovalRequestStatePending {
		t.Fatalf("a freshly created approval reads as %q", pending.State)
	}
	if pending.DecidedAt != nil {
		t.Errorf("a pending approval carries a decision time: %v", pending.DecidedAt)
	}

	if _, err := fixture.repositories.ResolveApproval(t.Context(), ResolveApproval{
		ID: created.ID, ExpectedRevision: created.Revision,
		To:               domain.ApprovalRequestStateGranted,
		ResolutionReason: "granted by the owner",
	}); err != nil {
		t.Fatal(err)
	}
	granted, err := fixture.repositories.GetApproval(
		t.Context(), fixture.taskID, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if granted.State != domain.ApprovalRequestStateGranted {
		t.Fatalf("the resolved approval reads as %q", granted.State)
	}
	if granted.DecidedAt == nil {
		t.Error("a granted approval carries no decision time, so a report " +
			"quoting it cannot say when the authority was given")
	}
	if granted.Revision <= pending.Revision {
		t.Errorf("resolution did not advance the revision (%d then %d)",
			pending.Revision, granted.Revision)
	}
	// The scope still refuses a stranger after resolution, which is when the
	// row is most worth reading and therefore most worth stealing.
	other := mustCreateArtifactTask(
		t, fixture.repositories, fixture.projectID, testRepositoryID(t, 1751), 1756)
	if _, err := fixture.repositories.GetApproval(
		t.Context(), other, created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a granted approval leaked across the task boundary: %v", err)
	}
}

// TestPIPE171v3_DatabasePathNamesTheRunRootAndSurvivesANilReceiver covers the
// convention run-scoped callers derive a directory from.
func TestPIPE171v3_DatabasePathNamesTheRunRootAndSurvivesANilReceiver(
	t *testing.T,
) {
	fixture := newVirtualOutputFixture(t, 1760)
	path := fixture.repositories.DatabasePath()
	if path == "" {
		t.Fatal("an open database reports no path, so a run-scoped caller " +
			"cannot find the run root")
	}
	if !filepath.IsAbs(path) {
		t.Errorf("the path %q is relative; a caller resolving a run root from "+
			"it would resolve against its own working directory instead", path)
	}
	if directory := filepath.Dir(path); directory == "" || directory == "." {
		t.Errorf("the path %q has no usable parent directory", path)
	}
	var absent *Repositories
	if got := absent.DatabasePath(); got != "" {
		t.Errorf("a nil repository reported the path %q", got)
	}
}
