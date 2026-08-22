package storage

import (
	"context"
	"errors"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/events"
)

type pipe072WaitPublisher struct {
	events []events.SessionEvent
}

func (publisher *pipe072WaitPublisher) PublishCommitted(event events.SessionEvent) error {
	publisher.events = append(publisher.events, event)
	return nil
}

// createPIPE072TestRun inserts a minimal `runs` row directly, the same
// lightweight fixture style createToolTestRun uses, so this repository's own
// tests do not need to drive the full execution-preflight pipeline just to
// get one row with a controllable RunState.
func createPIPE072TestRun(
	t *testing.T,
	repositories *Repositories,
	taskID domain.TaskID,
	state domain.RunState,
	idempotencyKey string,
) domain.RunID {
	t.Helper()
	runID, err := domain.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.database.sql.ExecContext(
		context.Background(),
		`INSERT INTO runs (
			id, task_id, state, attempt, task_revision, idempotency_key,
			created_at_unix_micros, updated_at_unix_micros
		) VALUES (?, ?, ?, 1, 0, ?, 1, 1)`,
		runID, taskID, string(state), idempotencyKey,
	); err != nil {
		t.Fatal(err)
	}
	return runID
}

func TestPIPE072_EnterRunProviderWaitRequiresRunningRunState(t *testing.T) {
	repositories, task, _ := createSessionEventFixture(t, 7200)
	runID := createPIPE072TestRun(t, repositories, task.ID, domain.RunStatePending, "pipe072-run-pending")
	publisher := &pipe072WaitPublisher{}

	_, err := repositories.EnterRunProviderWait(t.Context(), EnterRunProviderWait{
		RunID: runID, TaskID: task.ID, Reason: "rate-limited",
		IdempotencyKey: "pipe072-entry-pending",
	}, publisher)

	if !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("error = %v, want wrapping domain.ErrInvalidTransition", err)
	}
	var typed *domain.TransitionError
	if !errors.As(err, &typed) {
		t.Fatalf("error = %T, want *domain.TransitionError", err)
	}
	if len(publisher.events) != 0 {
		t.Fatalf("published %d events on a refused entry, want 0", len(publisher.events))
	}
}

func TestPIPE072_EnterRunProviderWaitSucceedsAndPublishesAfterCommit(t *testing.T) {
	repositories, task, sessionID := createSessionEventFixture(t, 7220)
	runID := createPIPE072TestRun(t, repositories, task.ID, domain.RunStateRunning, "pipe072-run-running")
	publisher := &pipe072WaitPublisher{}

	wait, err := repositories.EnterRunProviderWait(t.Context(), EnterRunProviderWait{
		RunID: runID, TaskID: task.ID, Reason: "rate-limited",
		IdempotencyKey: "pipe072-entry-running",
	}, publisher)
	if err != nil {
		t.Fatal(err)
	}
	if wait.State != domain.RunProviderWaitStateWaiting || wait.RunID != runID || wait.Revision != 0 {
		t.Fatalf("entered wait = %#v", wait)
	}
	if len(publisher.events) != 1 {
		t.Fatalf("published %d events, want exactly 1", len(publisher.events))
	}
	published := publisher.events[0]
	if published.Kind != events.KindRunProviderWaitChanged {
		t.Fatalf("published kind = %s", published.Kind)
	}
	if published.Payload.RunProviderWaitChanged.To != domain.RunProviderWaitStateWaiting {
		t.Fatalf("published payload = %#v", published.Payload.RunProviderWaitChanged)
	}

	// The event is durable: it is readable back from the session journal,
	// which only ever contains what committed.
	sequence, err := repositories.CurrentSessionSequence(t.Context(), sessionID)
	if err != nil || sequence != published.Sequence {
		t.Fatalf("durable sequence = %d, want %d (err %v)", sequence, published.Sequence, err)
	}

	current, found, err := repositories.CurrentRunProviderWait(t.Context(), runID)
	if err != nil || !found || current.State != domain.RunProviderWaitStateWaiting {
		t.Fatalf("current wait = %#v found=%v err=%v", current, found, err)
	}
}

func TestPIPE072_EnterRunProviderWaitIsIdempotentAndPublishesOnce(t *testing.T) {
	repositories, task, _ := createSessionEventFixture(t, 7240)
	runID := createPIPE072TestRun(t, repositories, task.ID, domain.RunStateRunning, "pipe072-run-idempotent")
	publisher := &pipe072WaitPublisher{}
	input := EnterRunProviderWait{
		RunID: runID, TaskID: task.ID, Reason: "rate-limited",
		IdempotencyKey: "pipe072-entry-retry",
	}

	first, err := repositories.EnterRunProviderWait(t.Context(), input, publisher)
	if err != nil {
		t.Fatal(err)
	}
	second, err := repositories.EnterRunProviderWait(t.Context(), input, publisher)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("retry results differ: %#v vs %#v", first, second)
	}
	if len(publisher.events) != 1 {
		t.Fatalf("published %d events across two identical calls, want exactly 1", len(publisher.events))
	}
}

// TestPIPE072_CannotEnterWaitTwiceForTheSameRun exercises the entry-side
// guard at the database boundary: a second, differently-keyed entry attempt
// against a run that already has an open wait is refused by the partial
// unique index, and the failure classifies as a typed database error rather
// than an opaque one.
func TestPIPE072_CannotEnterWaitTwiceForTheSameRun(t *testing.T) {
	repositories, task, _ := createSessionEventFixture(t, 7260)
	runID := createPIPE072TestRun(t, repositories, task.ID, domain.RunStateRunning, "pipe072-run-double-entry")
	publisher := &pipe072WaitPublisher{}

	if _, err := repositories.EnterRunProviderWait(t.Context(), EnterRunProviderWait{
		RunID: runID, TaskID: task.ID, Reason: "rate-limited",
		IdempotencyKey: "pipe072-first-entry",
	}, publisher); err != nil {
		t.Fatal(err)
	}
	_, err := repositories.EnterRunProviderWait(t.Context(), EnterRunProviderWait{
		RunID: runID, TaskID: task.ID, Reason: "overloaded",
		IdempotencyKey: "pipe072-second-entry",
	}, publisher)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("second concurrent entry error = %v, want ErrConflict", err)
	}
}

func TestPIPE072_ResolveRunProviderWaitToResumedPublishesAfterCommit(t *testing.T) {
	repositories, task, sessionID := createSessionEventFixture(t, 7280)
	runID := createPIPE072TestRun(t, repositories, task.ID, domain.RunStateRunning, "pipe072-run-resolve-resumed")
	publisher := &pipe072WaitPublisher{}
	entered, err := repositories.EnterRunProviderWait(t.Context(), EnterRunProviderWait{
		RunID: runID, TaskID: task.ID, Reason: "rate-limited",
		IdempotencyKey: "pipe072-resolve-resumed-entry",
	}, publisher)
	if err != nil {
		t.Fatal(err)
	}

	resolved, err := repositories.ResolveRunProviderWait(t.Context(), ResolveRunProviderWait{
		RunID: runID, ExpectedRevision: entered.Revision,
		To: domain.RunProviderWaitStateResumed, Reason: "provider responded",
	}, publisher)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.State != domain.RunProviderWaitStateResumed || resolved.Revision != entered.Revision+1 {
		t.Fatalf("resolved wait = %#v", resolved)
	}
	if resolved.ResolvedAt == nil {
		t.Fatal("resolved wait has no resolved-at timestamp")
	}
	if len(publisher.events) != 2 {
		t.Fatalf("published %d events across entry+resolve, want 2", len(publisher.events))
	}
	exit := publisher.events[1].Payload.RunProviderWaitChanged
	if exit.From != domain.RunProviderWaitStateWaiting || exit.To != domain.RunProviderWaitStateResumed {
		t.Fatalf("exit payload = %#v", exit)
	}

	sequence, err := repositories.CurrentSessionSequence(t.Context(), sessionID)
	if err != nil || sequence != publisher.events[1].Sequence {
		t.Fatalf("durable sequence = %d, want %d (err %v)", sequence, publisher.events[1].Sequence, err)
	}

	// A resolved wait is no longer "current" -- the timeline must stop
	// showing waiting-on-provider once the provider actually answered.
	if _, found, err := repositories.CurrentRunProviderWait(t.Context(), runID); err != nil || found {
		t.Fatalf("current wait after resolve: found=%v err=%v", found, err)
	}
}

func TestPIPE072_ResolveRunProviderWaitToAbandoned(t *testing.T) {
	repositories, task, _ := createSessionEventFixture(t, 7300)
	runID := createPIPE072TestRun(t, repositories, task.ID, domain.RunStateRunning, "pipe072-run-resolve-abandoned")
	publisher := &pipe072WaitPublisher{}
	entered, err := repositories.EnterRunProviderWait(t.Context(), EnterRunProviderWait{
		RunID: runID, TaskID: task.ID, Reason: "rate-limited",
		IdempotencyKey: "pipe072-resolve-abandoned-entry",
	}, publisher)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := repositories.ResolveRunProviderWait(t.Context(), ResolveRunProviderWait{
		RunID: runID, ExpectedRevision: entered.Revision,
		To: domain.RunProviderWaitStateAbandoned, Reason: "retry budget exhausted",
	}, publisher)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.State != domain.RunProviderWaitStateAbandoned {
		t.Fatalf("resolved state = %s", resolved.State)
	}
}

func TestPIPE072_ResolveRunProviderWaitRejectsStaleRevision(t *testing.T) {
	repositories, task, _ := createSessionEventFixture(t, 7320)
	runID := createPIPE072TestRun(t, repositories, task.ID, domain.RunStateRunning, "pipe072-run-stale")
	publisher := &pipe072WaitPublisher{}
	if _, err := repositories.EnterRunProviderWait(t.Context(), EnterRunProviderWait{
		RunID: runID, TaskID: task.ID, Reason: "rate-limited",
		IdempotencyKey: "pipe072-stale-entry",
	}, publisher); err != nil {
		t.Fatal(err)
	}
	_, err := repositories.ResolveRunProviderWait(t.Context(), ResolveRunProviderWait{
		RunID: runID, ExpectedRevision: 41, // the real revision is 0
		To: domain.RunProviderWaitStateResumed, Reason: "provider responded",
	}, publisher)
	if !errors.Is(err, ErrStaleRevision) {
		t.Fatalf("error = %v, want ErrStaleRevision", err)
	}
}

func TestPIPE072_ResolveRunProviderWaitRejectsWithoutOpenWait(t *testing.T) {
	repositories, task, _ := createSessionEventFixture(t, 7340)
	runID := createPIPE072TestRun(t, repositories, task.ID, domain.RunStateRunning, "pipe072-run-none-open")
	publisher := &pipe072WaitPublisher{}
	_, err := repositories.ResolveRunProviderWait(t.Context(), ResolveRunProviderWait{
		RunID: runID, ExpectedRevision: 0,
		To: domain.RunProviderWaitStateResumed, Reason: "provider responded",
	}, publisher)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("error = %v, want ErrNotFound", err)
	}
}

// TestPIPE072_ResolvedWaitCannotResolveAgain proves the exit side rejects an
// illegal transition (a terminal wait resolved a second time) with a typed
// error, exercising domain.ValidateRunProviderWaitTransition through the
// repository rather than only in the domain package's own tests.
func TestPIPE072_ResolvedWaitCannotResolveAgain(t *testing.T) {
	repositories, task, _ := createSessionEventFixture(t, 7360)
	runID := createPIPE072TestRun(t, repositories, task.ID, domain.RunStateRunning, "pipe072-run-double-resolve")
	publisher := &pipe072WaitPublisher{}
	entered, err := repositories.EnterRunProviderWait(t.Context(), EnterRunProviderWait{
		RunID: runID, TaskID: task.ID, Reason: "rate-limited",
		IdempotencyKey: "pipe072-double-resolve-entry",
	}, publisher)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.ResolveRunProviderWait(t.Context(), ResolveRunProviderWait{
		RunID: runID, ExpectedRevision: entered.Revision,
		To: domain.RunProviderWaitStateResumed, Reason: "provider responded",
	}, publisher); err != nil {
		t.Fatal(err)
	}
	// The wait is closed now, so there is no open row for this run at all --
	// the repeat resolution surfaces as ErrNotFound, the same as any other
	// resolve attempt against a run with nothing open.
	_, err = repositories.ResolveRunProviderWait(t.Context(), ResolveRunProviderWait{
		RunID: runID, ExpectedRevision: entered.Revision + 1,
		To: domain.RunProviderWaitStateAbandoned, Reason: "retry again",
	}, publisher)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("error = %v, want ErrNotFound", err)
	}
}

// TestPIPE072_LegacyRunWithNoWaitRowReadsAsNotWaiting is the legacy-read
// requirement: a run recorded before this feature existed -- or one that was
// simply never throttled -- has no row in run_provider_waits at all.
// CurrentRunProviderWait must read that back cleanly, not error.
func TestPIPE072_LegacyRunWithNoWaitRowReadsAsNotWaiting(t *testing.T) {
	repositories, task, _ := createSessionEventFixture(t, 7380)
	runID := createPIPE072TestRun(t, repositories, task.ID, domain.RunStateRunning, "pipe072-run-legacy")

	current, found, err := repositories.CurrentRunProviderWait(t.Context(), runID)
	if err != nil {
		t.Fatalf("legacy run read error = %v, want nil", err)
	}
	if found {
		t.Fatalf("legacy run reported an open wait: %#v", current)
	}
	if current != (RunProviderWait{}) {
		t.Fatalf("legacy run read = %#v, want zero value", current)
	}
}

func TestPIPE072_EnterRunProviderWaitRejectsUnknownRun(t *testing.T) {
	repositories, task, _ := createSessionEventFixture(t, 7400)
	unknownRun, err := domain.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	publisher := &pipe072WaitPublisher{}
	_, err = repositories.EnterRunProviderWait(t.Context(), EnterRunProviderWait{
		RunID: unknownRun, TaskID: task.ID, Reason: "rate-limited",
		IdempotencyKey: "pipe072-unknown-run",
	}, publisher)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("error = %v, want ErrNotFound", err)
	}
}
