package coordinator

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/migrations"
	_ "modernc.org/sqlite"
)

// pipe139mFixture seeds the minimal project/repository/thread/task/run chain
// this file's foreign keys need, against a real temporary SQLite database --
// SHARED2.md requires real SQLite over a map fake for anything storage-
// shaped, and this ticket's whole point is what a real, restart-durable store
// does across a coordinator crash.
func pipe139mFixture(t *testing.T) (*storage.Repositories, domain.TaskID, domain.RunID) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "pipe139m.sqlite3")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	raw.SetMaxOpenConns(1)
	sources, err := migrations.Sources()
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range sources {
		if _, err := raw.ExecContext(t.Context(), source.SQL); err != nil {
			t.Fatalf("apply %s: %v", source.Descriptor.Name, err)
		}
	}
	if _, err := raw.ExecContext(t.Context(), "PRAGMA foreign_keys = ON"); err != nil {
		t.Fatal(err)
	}

	projectID, _ := domain.NewProjectID()
	repositoryID, _ := domain.NewRepositoryID()
	threadID, _ := domain.NewThreadID()
	taskID, _ := domain.NewTaskID()
	runID, _ := domain.NewRunID()
	statements := []struct {
		query string
		args  []any
	}{
		{`INSERT INTO projects (id, name, created_at_unix_micros, updated_at_unix_micros, revision) VALUES (?, 'PIPE-139m project', 1, 1, 1)`, []any{projectID}},
		{`INSERT INTO repositories (id, project_id, canonical_path, git_identity, created_at_unix_micros, updated_at_unix_micros, revision) VALUES (?, ?, 'C:/pipe139m', 'pipe139m-git', 1, 1, 1)`, []any{repositoryID, projectID}},
		{`INSERT INTO threads (id, project_id, repository_id, title, created_at_unix_micros, updated_at_unix_micros, revision) VALUES (?, ?, ?, 'PIPE-139m thread', 1, 1, 1)`, []any{threadID, projectID, repositoryID}},
		{`INSERT INTO tasks (id, thread_id, repository_id, state, policy_preset, reasoning_effort, risk_level, required_assurance, idempotency_key, created_at_unix_micros, updated_at_unix_micros, revision) VALUES (?, ?, ?, 'running', 'balanced', 'standard', 'routine', 'runtime-only', 'pipe139m-task', 1, 1, 1)`, []any{taskID, threadID, repositoryID}},
		{`INSERT INTO runs (id, task_id, state, attempt, task_revision, idempotency_key, created_at_unix_micros, updated_at_unix_micros) VALUES (?, ?, 'running', 1, 0, 'pipe139m-run', 1, 1)`, []any{runID, taskID}},
	}
	for _, statement := range statements {
		if _, err := raw.ExecContext(t.Context(), statement.query, statement.args...); err != nil {
			t.Fatalf("seed pipe139m fixture: %v\n%s", err, statement.query)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	database, err := storage.Open(t.Context(), storage.OpenOptions{Path: path, MaximumConnections: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(context.Background()) })
	repositories, err := storage.NewRepositories(database, nil)
	if err != nil {
		t.Fatal(err)
	}
	return repositories, taskID, runID
}

func pipe139mOutstandingFixture() outstanding {
	return outstanding{
		gate:                  "atom-mutation",
		because:               "its tests cannot detect a defect",
		summary:               "2 deliberate defect(s) its tests did not notice",
		blockingSummary:       "2 deliberate defect(s) its tests did not notice",
		blockingCategories:    2,
		blockingCategoryNames: []string{"atom-mutation", "path-coverage"},
		blockingCategoryDebt: map[string]int{
			"atom-mutation": 2, "path-coverage": 1,
		},
		instruction:            "fix the surviving mutants and the uncovered line",
		presentedCategoryNames: []string{"atom-mutation", "path-coverage"},
		askedForMutation:       true,
		askedForCoverage:       true,
		coverageFingerprint:    "widget.go:12",
		owedCases:              0,
	}
}

// TestPIPE139m_ConversionRoundTripsOutstanding proves the seam's own
// conversion between `outstanding` and storage.SemanticCheckpointFrontierWork
// is lossless in both directions, independent of storage.
func TestPIPE139m_ConversionRoundTripsOutstanding(t *testing.T) {
	original := pipe139mOutstandingFixture()
	roundTripped := semanticCheckpointFrontierWorkFromStorage(original.toStorageFrontierWork())
	if roundTripped.gate != original.gate || roundTripped.instruction != original.instruction ||
		roundTripped.blockingCategories != original.blockingCategories ||
		roundTripped.owedCases != original.owedCases ||
		roundTripped.askedForMutation != original.askedForMutation ||
		roundTripped.askedForCoverage != original.askedForCoverage {
		t.Fatalf("round-tripped outstanding = %+v, want %+v", roundTripped, original)
	}
	if len(roundTripped.blockingCategoryDebt) != len(original.blockingCategoryDebt) {
		t.Fatalf("round-tripped blocking category debt = %v, want %v",
			roundTripped.blockingCategoryDebt, original.blockingCategoryDebt)
	}
	for name, count := range original.blockingCategoryDebt {
		if roundTripped.blockingCategoryDebt[name] != count {
			t.Fatalf("round-tripped debt[%q] = %d, want %d",
				name, roundTripped.blockingCategoryDebt[name], count)
		}
	}
}

// TestPIPE139m_CaptureAndPersistThenResumeRoundTripsTheRealVerifiedCheckpoint
// exercises the full seam end to end: a real verifiedCheckpoint capture
// against a real temporary worktree, persisted with its frontier through real
// SQLite, and resumed back -- proving PersistVerifiedSemanticCheckpointFrontier
// binds to the checkpoint's OWN digest (not a caller-asserted one) and that
// ResumeVerifiedSemanticCheckpointFrontier reads it back exactly.
func TestPIPE139m_CaptureAndPersistThenResumeRoundTripsTheRealVerifiedCheckpoint(t *testing.T) {
	repositories, taskID, runID := pipe139mFixture(t)
	worktree := t.TempDir()
	if err := os.WriteFile(filepath.Join(worktree, "widget.go"), []byte("package widget\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	checkpoint := newVerifiedCheckpoint(worktree)
	if err := checkpoint.capture(worktree, "the project's own test suite passes"); err != nil {
		t.Fatalf("capture: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(checkpoint.store) })

	work := pipe139mOutstandingFixture()
	persisted, err := PersistVerifiedSemanticCheckpointFrontier(
		t.Context(), repositories, runID, taskID,
		7, 3, "graph-hash-one", checkpoint, work, 0,
	)
	if err != nil {
		t.Fatalf("persist: %v", err)
	}
	if persisted.Binding.TreeDigest != checkpoint.digest {
		t.Fatalf("persisted tree digest = %q, want the checkpoint's own digest %q",
			persisted.Binding.TreeDigest, checkpoint.digest)
	}

	resumedWork, snapshot, err := ResumeVerifiedSemanticCheckpointFrontier(
		t.Context(), repositories, runID,
		storage.SemanticCheckpointBinding{
			RequirementRevision: 7, GraphRevision: 3, GraphHash: "graph-hash-one",
			TreeDigest: checkpoint.digest,
		},
	)
	if err != nil {
		t.Fatalf("resume: %v", err)
	}
	if snapshot.CheckpointReason != "the project's own test suite passes" {
		t.Fatalf("resumed reason = %q", snapshot.CheckpointReason)
	}
	if resumedWork.gate != work.gate || resumedWork.instruction != work.instruction {
		t.Fatalf("resumed work = %+v, want gate/instruction from %+v", resumedWork, work)
	}
	if !resumedWork.any() {
		t.Fatal("resumed work reports nothing outstanding, want the persisted frontier's own gate")
	}
}

// TestPIPE139m_ResumeOrRecomputeSkipsRecomputeWhenACheckpointIsPersisted is
// this ticket's central proof: a resumed coordinator does NOT repeat
// planning/synthesis. recompute increments a counter every time it runs; when
// a checkpoint was already persisted, the counter must stay at zero.
func TestPIPE139m_ResumeOrRecomputeSkipsRecomputeWhenACheckpointIsPersisted(t *testing.T) {
	repositories, taskID, runID := pipe139mFixture(t)
	binding := storage.SemanticCheckpointBinding{
		RequirementRevision: 1, GraphRevision: 1, GraphHash: "graph-hash", TreeDigest: "tree-digest",
	}
	work := pipe139mOutstandingFixture()
	if _, err := repositories.PersistSemanticCheckpointFrontier(
		t.Context(),
		storage.PersistSemanticCheckpointFrontier{
			RunID: runID, TaskID: taskID, Binding: binding,
			CheckpointReason: "verified", Work: work.toStorageFrontierWork(),
			ExpectedRevision: 0,
		},
	); err != nil {
		t.Fatalf("seed persisted frontier: %v", err)
	}

	recomputeCalls := 0
	resumedWork, resumed, err := ResumeOrRecomputeSemanticFrontier(
		t.Context(), repositories, runID, binding,
		func() (outstanding, error) {
			recomputeCalls++
			return outstanding{}, nil
		},
	)
	if err != nil {
		t.Fatalf("resume or recompute: %v", err)
	}
	if !resumed {
		t.Fatal("resumed = false, want true: a checkpoint was persisted")
	}
	if recomputeCalls != 0 {
		t.Fatalf("recompute was called %d time(s), want 0: planning/synthesis was repeated", recomputeCalls)
	}
	if resumedWork.gate != work.gate {
		t.Fatalf("resumed gate = %q, want %q", resumedWork.gate, work.gate)
	}
}

// TestPIPE139m_ResumeOrRecomputeCallsRecomputeOnlyWhenNothingWasPersisted is
// the counter-proof's other half: recompute is exactly the fallback for a run
// with no durable checkpoint, and it runs exactly once.
func TestPIPE139m_ResumeOrRecomputeCallsRecomputeOnlyWhenNothingWasPersisted(t *testing.T) {
	repositories, _, runID := pipe139mFixture(t)
	binding := storage.SemanticCheckpointBinding{
		RequirementRevision: 1, GraphRevision: 1, GraphHash: "graph-hash", TreeDigest: "tree-digest",
	}
	recomputeCalls := 0
	marker := outstanding{instruction: "recomputed from scratch"}
	resumedWork, resumed, err := ResumeOrRecomputeSemanticFrontier(
		t.Context(), repositories, runID, binding,
		func() (outstanding, error) {
			recomputeCalls++
			return marker, nil
		},
	)
	if err != nil {
		t.Fatalf("resume or recompute: %v", err)
	}
	if resumed {
		t.Fatal("resumed = true, want false: nothing was ever persisted")
	}
	if recomputeCalls != 1 {
		t.Fatalf("recompute was called %d time(s), want exactly 1", recomputeCalls)
	}
	if resumedWork.instruction != marker.instruction {
		t.Fatalf("returned work = %+v, want the recomputed marker %+v", resumedWork, marker)
	}
}

// TestPIPE139m_ResumeOrRecomputePropagatesAMismatchWithoutFallingBackToRecompute
// proves a mismatched binding is refused, not silently papered over by
// falling through to recompute -- resuming against evidence that disagrees
// with the run being resumed must never look like an ordinary cold start.
func TestPIPE139m_ResumeOrRecomputePropagatesAMismatchWithoutFallingBackToRecompute(t *testing.T) {
	repositories, taskID, runID := pipe139mFixture(t)
	binding := storage.SemanticCheckpointBinding{
		RequirementRevision: 1, GraphRevision: 1, GraphHash: "graph-hash", TreeDigest: "tree-digest",
	}
	work := pipe139mOutstandingFixture()
	if _, err := repositories.PersistSemanticCheckpointFrontier(
		t.Context(),
		storage.PersistSemanticCheckpointFrontier{
			RunID: runID, TaskID: taskID, Binding: binding,
			CheckpointReason: "verified", Work: work.toStorageFrontierWork(),
			ExpectedRevision: 0,
		},
	); err != nil {
		t.Fatalf("seed persisted frontier: %v", err)
	}

	mismatched := binding
	mismatched.RequirementRevision = binding.RequirementRevision + 1
	recomputeCalls := 0
	_, resumed, err := ResumeOrRecomputeSemanticFrontier(
		t.Context(), repositories, runID, mismatched,
		func() (outstanding, error) {
			recomputeCalls++
			return outstanding{}, nil
		},
	)
	if err == nil {
		t.Fatal("a mismatched binding was accepted rather than refused")
	}
	if !errors.Is(err, storage.ErrSemanticCheckpointFrontierRequirementRevisionMismatch) {
		t.Fatalf("error = %v, want ErrSemanticCheckpointFrontierRequirementRevisionMismatch", err)
	}
	if resumed {
		t.Fatal("resumed = true on a mismatched binding")
	}
	if recomputeCalls != 0 {
		t.Fatalf("recompute was called %d time(s), want 0: a mismatch silently fell back to recomputing", recomputeCalls)
	}
}

// TestPIPE139m_PersistRefusesAnUncapturedCheckpoint proves a checkpoint that
// was never taken cannot be persisted -- mirroring verifiedCheckpoint.restore's
// own "never taken must never be restored" invariant, extended to
// persistence: there is nothing sound to bind a frontier to.
func TestPIPE139m_PersistRefusesAnUncapturedCheckpoint(t *testing.T) {
	repositories, taskID, runID := pipe139mFixture(t)
	uncaptured := newVerifiedCheckpoint(t.TempDir())
	work := pipe139mOutstandingFixture()

	if _, err := PersistVerifiedSemanticCheckpointFrontier(
		t.Context(), repositories, runID, taskID, 1, 1, "graph-hash", uncaptured, work, 0,
	); err == nil {
		t.Fatal("an uncaptured checkpoint was persisted rather than refused")
	}

	_, found, err := repositories.ResumeSemanticCheckpointFrontier(
		t.Context(), runID,
		storage.SemanticCheckpointBinding{
			RequirementRevision: 1, GraphRevision: 1, GraphHash: "graph-hash", TreeDigest: "irrelevant",
		},
	)
	if err != nil {
		t.Fatalf("resume after a refused persist: %v", err)
	}
	if found {
		t.Fatal("a refused persist still wrote a row")
	}
}
