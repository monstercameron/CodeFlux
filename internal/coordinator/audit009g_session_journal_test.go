package coordinator

import (
	"fmt"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/events"
	"codeflux.dev/codeflux/internal/storage"
)

// TestAUDIT009g_SessionJournalCommitsBeforeDeliveryAndRecoversCrashDuplicateAndStaleProjection
// covers M07-088: the fake in-memory replayJournal/replayEvent/replayResult
// that used to live in this package (deliver/reconnect on plain slices) is
// replaced with the real SQLite session journal
// (internal/storage/session_event_repository.go's AppendSessionEvent,
// PersistSessionEvent, PersistAndPublishSessionEvent, ReplaySessionEvents)
// and the real production stream boundary (internal/events.Hub, the
// events.Journal adapter *storage.Repositories already implements via
// ReplayCommitted/CommittedSequence).
//
// Four behaviors, each proved against a real temporary SQLite database:
//  1. commit precedes delivery, and a crash between commit and delivery
//     still redelivers the event once a subscriber reconnects, because the
//     durable journal -- not the live publish -- is the source of truth;
//  2. a duplicate delivery of an already-delivered committed event is a
//     no-op, not a second application;
//  3. a subscriber that fell behind (a stale projection) recovers every
//     missed event, in order, on reconnect.
func TestAUDIT009g_SessionJournalCommitsBeforeDeliveryAndRecoversCrashDuplicateAndStaleProjection(t *testing.T) {
	t.Parallel()

	t.Run("commit precedes delivery and a crash before publish still redelivers on reconnect", func(t *testing.T) {
		t.Parallel()
		repositories, threadID, sessionID := newAudit009gSessionFixture(t)
		ctx := t.Context()

		// PersistSessionEvent commits the durable row and returns without ever
		// publishing it -- standing in for a coordinator that crashed in the
		// window PersistAndPublishSessionEvent's doc comment names: after
		// PersistSessionEvent's transaction committed, before PublishCommitted
		// ran.
		committed, err := repositories.PersistSessionEvent(
			ctx, audit009gMessageEvent(sessionID, threadID, "first"),
		)
		if err != nil {
			t.Fatal(err)
		}
		if committed.Sequence != 1 {
			t.Fatalf("committed sequence = %d, want 1", committed.Sequence)
		}
		// Durably committed and independently readable even though nothing has
		// ever delivered it to a subscriber -- this is the commit-before-
		// delivery ordering itself, not an inference from later redelivery.
		if sequence, err := repositories.CurrentSessionSequence(ctx, sessionID); err != nil || sequence != 1 {
			t.Fatalf("durable sequence after commit-without-publish = %d, %v", sequence, err)
		}

		// A fresh Hub over the same durable journal stands in for the
		// coordinator restarting: nothing in this process has ever published
		// the event, so if it is delivered at all, it can only be because the
		// subscriber's replay pulled it from the committed journal.
		hub, err := events.NewHub(repositories, 8)
		if err != nil {
			t.Fatal(err)
		}
		subscription, err := hub.Subscribe(ctx, events.SubscriptionQuery{SessionID: sessionID})
		if err != nil {
			t.Fatal(err)
		}
		redelivered, err := subscription.Next(ctx)
		if err != nil || redelivered.Sequence != 1 ||
			redelivered.Payload.MessageFinal == nil ||
			redelivered.Payload.MessageFinal.RedactedBody != "first" {
			t.Fatalf(
				"event committed before a simulated crash was not redelivered on reconnect: err=%v event=%+v",
				err, redelivered,
			)
		}
		if err := subscription.Close(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("duplicate delivery of the same committed event is idempotent", func(t *testing.T) {
		t.Parallel()
		repositories, threadID, sessionID := newAudit009gSessionFixture(t)
		ctx := t.Context()
		hub, err := events.NewHub(repositories, 8)
		if err != nil {
			t.Fatal(err)
		}
		subscription, err := hub.Subscribe(ctx, events.SubscriptionQuery{SessionID: sessionID})
		if err != nil {
			t.Fatal(err)
		}
		event, err := repositories.PersistAndPublishSessionEvent(
			ctx, audit009gMessageEvent(sessionID, threadID, "once"), hub,
		)
		if err != nil {
			t.Fatal(err)
		}
		// An at-least-once redelivery of the exact same already-committed,
		// already-published event (the shape a retried publish or a duplicate
		// wakeup produces in production).
		if err := hub.PublishCommitted(event); err != nil {
			t.Fatal(err)
		}
		received, err := subscription.Next(ctx)
		if err != nil || received.Sequence != event.Sequence {
			t.Fatalf("first delivery = %v %+v", err, received)
		}
		metrics := hub.GlobalMetrics()
		if metrics.Published != 2 {
			t.Fatalf("published = %d, want 2 publish attempts", metrics.Published)
		}
		if metrics.Delivered != 1 {
			t.Fatalf("delivered = %d, want the duplicate publish to be a no-op", metrics.Delivered)
		}
		if err := subscription.Close(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("a stale subscriber that fell behind recovers the full projection on reconnect", func(t *testing.T) {
		t.Parallel()
		repositories, threadID, sessionID := newAudit009gSessionFixture(t)
		ctx := t.Context()
		hub, err := events.NewHub(repositories, 8)
		if err != nil {
			t.Fatal(err)
		}
		stale, err := hub.Subscribe(ctx, events.SubscriptionQuery{SessionID: sessionID})
		if err != nil {
			t.Fatal(err)
		}
		var last events.SessionEvent
		for index := 1; index <= 3; index++ {
			last, err = repositories.PersistAndPublishSessionEvent(
				ctx, audit009gMessageEvent(sessionID, threadID, fmt.Sprintf("m%d", index)), hub,
			)
			if err != nil {
				t.Fatal(err)
			}
		}
		// The stale subscriber never called Next: its own projection is still
		// at sequence 0 even though three material events already committed
		// and published behind it.
		if err := stale.Close(); err != nil {
			t.Fatal(err)
		}
		reconnected, err := hub.Subscribe(ctx, events.SubscriptionQuery{SessionID: sessionID, AfterSequence: 0})
		if err != nil {
			t.Fatal(err)
		}
		for index := 1; index <= 3; index++ {
			next, err := reconnected.Next(ctx)
			if err != nil || next.Sequence != uint64(index) {
				t.Fatalf("recovered projection event %d = %v %+v", index, err, next)
			}
		}
		if reconnected.ReplayBoundary() != last.Sequence {
			t.Fatalf("replay boundary = %d, want %d", reconnected.ReplayBoundary(), last.Sequence)
		}
		if err := reconnected.Close(); err != nil {
			t.Fatal(err)
		}
	})
}

// newAudit009gSessionFixture opens a real, temporary, fully migrated SQLite
// database (via the same openGraphProjectionRepositories helper
// TestGraphProjectionRuntimeCommitsBeforePublishAndFeedsGraphQueryService
// already uses) and seeds one real project/repository/thread/session chain
// for a session-journal test to append events against.
func newAudit009gSessionFixture(t *testing.T) (*storage.Repositories, domain.ThreadID, domain.SessionID) {
	t.Helper()
	ctx := t.Context()
	repositories := openGraphProjectionRepositories(t)
	projectID, _ := domain.NewProjectID()
	repositoryID, _ := domain.NewRepositoryID()
	threadID, _ := domain.NewThreadID()
	sessionID, _ := domain.NewSessionID()
	if _, err := repositories.CreateProject(ctx, storage.CreateProject{
		ID: projectID, Name: "Session journal",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateRepository(ctx, storage.CreateRepository{
		ID: repositoryID, ProjectID: projectID,
		CanonicalPath: "/fixture/session-journal/" + repositoryID.String(),
		GitIdentity:   "session-journal",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateThread(ctx, storage.CreateThread{
		ID: threadID, ProjectID: projectID, RepositoryID: repositoryID, Title: "Session journal",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateSession(ctx, storage.CreateSession{
		ID: sessionID, ThreadID: threadID,
	}); err != nil {
		t.Fatal(err)
	}
	return repositories, threadID, sessionID
}

func audit009gMessageEvent(sessionID domain.SessionID, threadID domain.ThreadID, body string) events.NewSessionEvent {
	messageID, err := domain.NewMessageID()
	if err != nil {
		panic(err)
	}
	return events.NewSessionEvent{
		SessionID: sessionID, ThreadID: threadID,
		Kind: events.KindMessageFinal, PayloadVersion: 1,
		Payload: events.Payload{MessageFinal: &events.MessageFinal{
			MessageID: messageID, Role: "assistant", RedactedBody: body,
		}},
	}
}
