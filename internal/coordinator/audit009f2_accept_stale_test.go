package coordinator

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"codeflux.dev/codeflux/internal/acceptance"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/gitwork"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
)

// TestAUDIT009f2_StaleAcceptanceAuthorityIsRefusedThenFreshAcceptSucceeds
// drives acceptance through the real ReviewMutationService.AcceptChange over
// the AUDIT-009f1 harness's real SQLite task/review and real Git worktree.
//
// It proves AUDIT-009f2's sharp claim: an accept issued against a diff that
// has since moved is REFUSED with a typed error naming what moved --
// storage.ErrStaleRevision wrapping acceptance.ErrStaleReview, exactly the
// vocabulary PIPE-148b established for episode-attempt replay and PIPE-063
// for ledger writes, applied here to review authority -- rather than being
// silently applied to the newer worktree state. The drift is real: this
// edits the actual tracked file inside the real Git worktree between OpenReview
// and AcceptChange, so RecordAcceptance's live observeAcceptance call
// genuinely sees a different diff than the one the review was opened
// against.
//
// Once the drift is undone, the SAME review authority accepts for real and
// every assertion after that re-reads DURABLE storage rather than trusting
// the returned transport.ReviewMutationResult: the task and episode rows are
// re-fetched from SQLite, the run's guarded revision is proven to have
// actually advanced (RecordTaskReviewDecision only increments it inside a
// WHERE state='validating' AND revision=? guard), and the accepted commit is
// confirmed to be a real object in the canonical Git repository.
func TestAUDIT009f2_StaleAcceptanceAuthorityIsRefusedThenFreshAcceptSucceeds(t *testing.T) {
	fixture := newAuditReviewFixture(t)
	ctx := t.Context()
	task, review := fixture.task, fixture.review
	repositories := fixture.engine.repositories

	binding, err := repositories.GetWorktreeBinding(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	trackedFile := filepath.Join(binding.WorktreePath, "cmd", "auditreview2", "main.go")
	original, err := os.ReadFile(trackedFile)
	if err != nil {
		t.Fatal(err)
	}
	drifted := append(append([]byte{}, original...), []byte("\n// audit-009f2 drift\n")...)
	if err := os.WriteFile(trackedFile, drifted, 0o644); err != nil {
		t.Fatal(err)
	}

	_, err = fixture.mutations.AcceptChange(ctx, transport.ReviewAcceptCommand{
		TaskID: task.ID, ReviewID: review.ID, ReviewRevision: review.Revision,
		ReportID: review.ReportID, DiffIdentity: review.DiffIdentity,
		Mode: gitwork.AcceptanceCommit, AuthorName: "Audit Test", AuthorEmail: "audit@test.dev",
		CommitMessage: "audit-009f2 stale attempt", Reason: "attempted while stale",
		IdempotencyKey: "audit-009f2-stale-accept",
	})
	if err == nil {
		t.Fatal("accept against a diff that moved since the review opened was not refused")
	}
	if !errors.Is(err, storage.ErrStaleRevision) || !errors.Is(err, acceptance.ErrStaleReview) {
		t.Fatalf("stale accept error = %v, want it to wrap storage.ErrStaleRevision and acceptance.ErrStaleReview", err)
	}

	stillReviewing, err := repositories.GetTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stillReviewing.State != domain.TaskStateAwaitingReview || stillReviewing.Revision != task.Revision {
		t.Fatalf("durable task moved despite the refused accept: %#v", stillReviewing)
	}

	// Undo the drift: the diff the review was opened against is authoritative
	// again, so the SAME review binding should now accept for real.
	if err := os.WriteFile(trackedFile, original, 0o644); err != nil {
		t.Fatal(err)
	}

	preAcceptRunRevision, err := repositories.GetRunRevision(ctx, task.ID, fixture.candidate.RunID)
	if err != nil {
		t.Fatal(err)
	}

	result, err := fixture.mutations.AcceptChange(ctx, transport.ReviewAcceptCommand{
		TaskID: task.ID, ReviewID: review.ID, ReviewRevision: review.Revision,
		ReportID: review.ReportID, DiffIdentity: review.DiffIdentity,
		Mode: gitwork.AcceptanceCommit, AuthorName: "Audit Test", AuthorEmail: "audit@test.dev",
		CommitMessage: "audit-009f2 fresh accept", Reason: "reviewed and correct",
		IdempotencyKey: "audit-009f2-fresh-accept",
	})
	if err != nil {
		t.Fatalf("fresh accept against unmoved authority was refused: %v", err)
	}
	if result.Task.State != domain.TaskStateCompleted || result.CommitRevision == "" {
		t.Fatalf("accept result = %#v", result)
	}

	// From here every assertion re-reads durable storage, not the struct
	// AcceptChange happened to return.
	completed, err := repositories.GetTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if completed.State != domain.TaskStateCompleted {
		t.Fatalf("durable task state after accept = %s", completed.State)
	}

	episode, err := repositories.GetEpisodeByTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if episode.Status != domain.EpisodeStatusClosed || episode.Outcome == nil ||
		*episode.Outcome != domain.EpisodeOutcomeAccepted ||
		episode.EndingRevision == nil || *episode.EndingRevision != result.CommitRevision {
		t.Fatalf("durable episode after accept = %#v", episode)
	}

	postAcceptRunRevision, err := repositories.GetRunRevision(ctx, task.ID, fixture.candidate.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if postAcceptRunRevision != preAcceptRunRevision+1 {
		t.Fatalf("durable run revision after accept = %d, want %d (RecordTaskReviewDecision's guarded UPDATE)",
			postAcceptRunRevision, preAcceptRunRevision+1)
	}

	if err := exec.CommandContext(ctx, "git", "-C", fixture.engine.repository,
		"cat-file", "-e", result.CommitRevision+"^{commit}").Run(); err != nil {
		t.Fatalf("accepted commit %s is not a real object in the canonical repository: %v", result.CommitRevision, err)
	}
}
