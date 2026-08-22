package storage

import (
	"context"
	"errors"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/testfixtures"
)

// PIPE-035, the SQLite half. Both scenarios arm AUDIT-027's own real
// production fault points -- FaultDiskFullOnEventAppend inside
// appendTaskEventTransaction, and FaultDatabaseBusyTimeout inside
// RunInTransaction before BeginTx -- rather than a fake seam, and each adds
// the explicit not-corrupted post-condition PIPE-035 asks for beyond
// AUDIT-027's own "the fault was reported" assertion: that the specific row
// or connection state a reader would worry about is provably intact
// afterward, not merely that an error came back.

// TestPIPE035_FullDiskFaultReportsWithoutCorruption arms a real disk-full
// fault at the single choke point every durable task event passes through
// and proves two things beyond AUDIT-027's own "an error came back":
// the row the faulted attempt tried to write does not exist (no
// half-written event), and the database is still writable afterward under
// a fresh idempotency key (no lost prior state -- the fault did not wedge
// the connection for anything that follows it).
func TestPIPE035_FullDiskFaultReportsWithoutCorruption(t *testing.T) {
	repositories, task := createTaskFixture(t, 103500)
	injector := testfixtures.NewFaultInjector()
	if err := injector.Arm(testfixtures.FaultDiskFullOnEventAppend, 1,
		"pipe035 full-disk probe"); err != nil {
		t.Fatal(err)
	}
	repositories.database.SetFaultInjector(testfixtures.StringPointInjector{Injector: injector})

	facultyKey := "pipe035-full-disk-faulted"
	eventID, err := domain.NewEventID()
	if err != nil {
		t.Fatal(err)
	}
	_, appendErr := repositories.AppendTaskEvent(context.Background(), AppendTaskEvent{
		ID: eventID, TaskID: task.ID, EventType: "pipe035.fault.full-disk",
		PayloadJSON: "{}", IdempotencyKey: facultyKey,
	})

	// REPORTED: the real production call path returned the injected fault,
	// not a swallowed error and not a false success.
	if !errors.Is(appendErr, testfixtures.ErrInjectedFault) {
		t.Fatalf("AppendTaskEvent returned %v, want the injected fault", appendErr)
	}
	if injector.Fired(testfixtures.FaultDiskFullOnEventAppend) != 1 {
		t.Fatalf("the fault point fired %d times; the real boundary was not reached",
			injector.Fired(testfixtures.FaultDiskFullOnEventAppend))
	}
	if injector.Remaining(testfixtures.FaultDiskFullOnEventAppend) != 0 {
		t.Error("the arm was not consumed, so the boundary did not check it")
	}

	// NOT CORRUPTED, post-condition one: no half-written row. The fault
	// fires before the INSERT, inside the same transaction the INSERT would
	// commit in, so the faulted attempt's own idempotency key must resolve
	// to nothing at all -- not a torn row, not a duplicate, nothing.
	_, found, findErr := repositories.FindTaskEventByIdempotencyKey(
		context.Background(), task.ID, facultyKey)
	if findErr != nil {
		t.Fatalf("checking for a half-written row: %v", findErr)
	}
	if found {
		t.Fatal("CORRUPTION: a row exists for the faulted attempt's idempotency " +
			"key even though AppendTaskEvent reported failure -- a half-written " +
			"event survived a reported disk-full fault")
	}

	// NOT CORRUPTED, post-condition two: no lost prior state. The database
	// is still writable for anything that follows the faulted attempt --
	// the fault must not have wedged the transaction machinery for a
	// caller that never touches the armed point again.
	freshKey := "pipe035-full-disk-after-fault"
	freshEventID, err := domain.NewEventID()
	if err != nil {
		t.Fatal(err)
	}
	event, err := repositories.AppendTaskEvent(context.Background(), AppendTaskEvent{
		ID: freshEventID, TaskID: task.ID, EventType: "pipe035.fault.full-disk.recovered",
		PayloadJSON: "{}", IdempotencyKey: freshKey,
	})
	if err != nil {
		t.Fatalf("CORRUPTION: the database refused a normal append after the "+
			"fault was consumed: %v", err)
	}
	if event.ID.IsZero() {
		t.Fatal("the recovered append produced no event identity")
	}
}

// TestPIPE035_TimeoutFaultReportsWithoutCorruption arms a real database-
// busy-timeout fault -- the point every mutation in this package's sole
// transaction entry passes through -- and proves the post-condition
// PIPE-035's design notes name by name: no orphaned lock. A transaction
// started immediately after the faulted one must succeed exactly as if
// nothing had happened, which is only true if the connection's busy
// timeout and locking state were actually restored rather than left in
// whatever state the fault interrupted them in.
func TestPIPE035_TimeoutFaultReportsWithoutCorruption(t *testing.T) {
	repositories, task := createTaskFixture(t, 103510)
	injector := testfixtures.NewFaultInjector()
	if err := injector.Arm(testfixtures.FaultDatabaseBusyTimeout, 1,
		"pipe035 timeout probe"); err != nil {
		t.Fatal(err)
	}
	repositories.database.SetFaultInjector(testfixtures.StringPointInjector{Injector: injector})

	faultedErr := repositories.database.RunInTransaction(
		context.Background(), func(*Transaction) error {
			t.Fatal("the transaction body ran despite the fault firing before BeginTx")
			return nil
		})

	// REPORTED: the real production call path returned the injected fault.
	if !errors.Is(faultedErr, testfixtures.ErrInjectedFault) {
		t.Fatalf("RunInTransaction returned %v, want the injected fault", faultedErr)
	}
	if injector.Fired(testfixtures.FaultDatabaseBusyTimeout) != 1 {
		t.Fatalf("the fault point fired %d times; the real boundary was not reached",
			injector.Fired(testfixtures.FaultDatabaseBusyTimeout))
	}

	// NOT CORRUPTED: no orphaned lock. RunInTransaction's own fault branch
	// restores the connection's busy timeout before returning
	// (restoreBusyTimeout, transaction.go); this proves that restoration
	// actually leaves the database usable rather than merely compiling,
	// by running a real subsequent transaction that both begins and
	// commits.
	committed := false
	recoveredErr := repositories.database.RunInTransaction(
		context.Background(), func(*Transaction) error {
			committed = true
			return nil
		})
	if recoveredErr != nil {
		t.Fatalf("CORRUPTION: a transaction started immediately after the "+
			"timeout fault failed, implying an orphaned lock or a busy "+
			"timeout that was never restored: %v", recoveredErr)
	}
	if !committed {
		t.Fatal("the recovery transaction's own body never ran")
	}

	// The same proof, in terms a reader outside this package would
	// recognize: a real durable write still succeeds on this task.
	eventID, err := domain.NewEventID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.AppendTaskEvent(context.Background(), AppendTaskEvent{
		ID: eventID, TaskID: task.ID, EventType: "pipe035.fault.timeout.recovered",
		PayloadJSON: "{}", IdempotencyKey: "pipe035-timeout-after-fault",
	}); err != nil {
		t.Fatalf("CORRUPTION: a real append failed after the timeout fault "+
			"was consumed: %v", err)
	}
}

// TestPIPE035_TheWiredStoragePointsThisStageUsesMatchTheDeclaredVocabulary
// keeps this stage's own evidence from drifting away from the boundary it
// claims to test, the same guard AUDIT-027's own storage test applies to
// itself.
func TestPIPE035_TheWiredStoragePointsThisStageUsesMatchTheDeclaredVocabulary(t *testing.T) {
	declared := make(map[string]struct{})
	for _, point := range testfixtures.AllFaultPoints() {
		declared[string(point)] = struct{}{}
	}
	for _, wired := range []string{FaultPointDatabaseBusyTimeout, FaultPointDiskFullOnEventAppend} {
		if _, ok := declared[wired]; !ok {
			t.Errorf("%q is consulted by this stage's evidence but is not a "+
				"declared fault point", wired)
		}
	}
}
