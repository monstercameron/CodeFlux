package coordinator

import (
	"context"
	"errors"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// fakePreSynthesisBaselineStore is an in-memory double that only ever
// records what it is explicitly given -- it never captures or infers
// anything, so a test using it can prove CaptureAndRecordPreSynthesis
// AcceptanceOracleBaseline and RecoveredPreSynthesisAcceptanceOracleSuite
// each do exactly what their names say and nothing else.
type fakePreSynthesisBaselineStore struct {
	recorded map[domain.RunID]storage.AcceptanceOracleBaseline
	getCalls int
}

func newFakePreSynthesisBaselineStore() *fakePreSynthesisBaselineStore {
	return &fakePreSynthesisBaselineStore{recorded: map[domain.RunID]storage.AcceptanceOracleBaseline{}}
}

func (store *fakePreSynthesisBaselineStore) RecordPreSynthesisAcceptanceOracleBaseline(
	_ context.Context, input storage.RecordPreSynthesisAcceptanceOracleBaseline,
) (storage.AcceptanceOracleBaseline, error) {
	if _, ok := store.recorded[input.RunID]; ok {
		return storage.AcceptanceOracleBaseline{}, errors.New(
			"fake store: a baseline is already recorded for this run")
	}
	value := storage.AcceptanceOracleBaseline{
		TaskID: input.TaskID, RunID: input.RunID,
		RequirementRevision: input.RequirementRevision, Suite: input.Suite,
	}
	store.recorded[input.RunID] = value
	return value, nil
}

func (store *fakePreSynthesisBaselineStore) GetPreSynthesisAcceptanceOracleBaseline(
	_ context.Context, runID domain.RunID,
) (storage.AcceptanceOracleBaseline, bool, error) {
	store.getCalls++
	value, found := store.recorded[runID]
	return value, found, nil
}

// TestR36SPINE008_CaptureAndRecordPersistsExactlyWhatCaptureObserved proves
// the compose-not-duplicate claim: the coordinator seam persists precisely
// the pipeline.PreChangeSuiteResult PIPE-136's own capture function
// produced, bound to the caller's requirement revision.
func TestR36SPINE008_CaptureAndRecordPersistsExactlyWhatCaptureObserved(t *testing.T) {
	worktree, revision := pipe136GitFixture(t, pipe136FailingSuite)
	store := newFakePreSynthesisBaselineStore()
	taskID := testCoordinatorTaskID(t, 1)
	runID := testCoordinatorRunID(t, 1)

	recorded, err := CaptureAndRecordPreSynthesisAcceptanceOracleBaseline(
		t.Context(), store, directVerificationStageRunner, worktree, revision,
		taskID, runID, 7,
	)
	if err != nil {
		t.Fatalf("capture and record: %v", err)
	}
	if recorded.Suite.Revision != revision {
		t.Fatalf("recorded tree digest = %q, want %q", recorded.Suite.Revision, revision)
	}
	if recorded.RequirementRevision != 7 {
		t.Fatalf("recorded requirement revision = %d, want 7", recorded.RequirementRevision)
	}
	if recorded.Suite.BuildFailed {
		t.Fatal("a compiling suite with one failing test was recorded as build-failed")
	}
	if len(recorded.Suite.Failing) == 0 {
		t.Fatal("the failing suite's failures were not captured")
	}
}

// TestR36SPINE008_RecoveredSuiteReusesThePersistedValueWithoutReDeriving is
// the ticket's central claim exercised at the coordinator seam: recovery
// reads back exactly the recorded value, and the fake store's call count
// proves the only operation performed is a read -- no capture, no worktree
// access, no second write.
func TestR36SPINE008_RecoveredSuiteReusesThePersistedValueWithoutReDeriving(t *testing.T) {
	store := newFakePreSynthesisBaselineStore()
	taskID := testCoordinatorTaskID(t, 2)
	runID := testCoordinatorRunID(t, 2)
	want := pipeline.PreChangeSuiteResult{Revision: "deadbeef", Failing: []string{"pkg.TestQuirk"}}
	if _, err := store.RecordPreSynthesisAcceptanceOracleBaseline(
		t.Context(),
		storage.RecordPreSynthesisAcceptanceOracleBaseline{
			TaskID: taskID, RunID: runID, RequirementRevision: 3, Suite: want,
		},
	); err != nil {
		t.Fatal(err)
	}

	got, requirementRevision, err := RecoveredPreSynthesisAcceptanceOracleSuite(t.Context(), store, runID)
	if err != nil {
		t.Fatalf("recovering the persisted suite: %v", err)
	}
	if got.Revision != want.Revision || len(got.Failing) != 1 || got.Failing[0] != want.Failing[0] {
		t.Fatalf("recovered suite = %+v, want %+v", got, want)
	}
	if requirementRevision != 3 {
		t.Fatalf("recovered requirement revision = %d, want 3", requirementRevision)
	}
	if store.getCalls != 1 {
		t.Fatalf("recovery performed %d store reads, want exactly 1 (no re-derivation)", store.getCalls)
	}
}

// TestR36SPINE008_RecoveringAnUnrecordedRunIsRefusedNotInferred proves the
// no-guess contract at the coordinator seam: a run with nothing recorded
// returns the typed sentinel error rather than a zero-value substitute that
// could be mistaken for a real (empty) baseline.
func TestR36SPINE008_RecoveringAnUnrecordedRunIsRefusedNotInferred(t *testing.T) {
	store := newFakePreSynthesisBaselineStore()
	_, _, err := RecoveredPreSynthesisAcceptanceOracleSuite(t.Context(), store, testCoordinatorRunID(t, 3))
	if !errors.Is(err, ErrNoPreSynthesisAcceptanceOracleBaseline) {
		t.Fatalf("error = %v, want ErrNoPreSynthesisAcceptanceOracleBaseline", err)
	}
}

func testCoordinatorTaskID(t *testing.T, seed int) domain.TaskID {
	t.Helper()
	id, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func testCoordinatorRunID(t *testing.T, seed int) domain.RunID {
	t.Helper()
	id, err := domain.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}
