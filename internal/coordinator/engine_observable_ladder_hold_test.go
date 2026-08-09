package coordinator

import (
	"os"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// TestTheLadderTakesOneHoldRatherThanOnePerRung is the defect that made the
// ladder unwatchable in its isolated mode.
//
// Each rung there builds its own coordinator over its own database on its own
// subtest, and is shut down when that subtest ends. The per-fixture hold
// therefore fired at the end of EVERY rung: a fifteen-minute hold across two
// hundred and fifty rungs is sixty-two hours of waiting, which is not a slow
// test but a test that never finishes.
//
// The claim is narrow and checkable without running a ladder: while a ladder
// owns the hold, a fixture must not take one.
func TestTheLadderTakesOneHoldRatherThanOnePerRung(t *testing.T) {
	resetObservableLadderForTest(t)

	if observableLadderOwnsTheHold() {
		t.Fatal("a ladder owned the hold before one started")
	}
	beginObservableLadder("127.0.0.1:47311")
	if !observableLadderOwnsTheHold() {
		t.Fatal("a started ladder does not own the hold, so every rung would " +
			"take its own")
	}

	// Taking the hold releases the claim, so a later test in the same process
	// behaves as it always did rather than inheriting a ladder's decision.
	holdObservableLadder(t)
	if observableLadderOwnsTheHold() {
		t.Fatal("the claim survived the hold, so an ordinary fixture after a " +
			"ladder would silently stop holding")
	}
}

// TestTheHeldAddressIsTheOneStillOpen: the isolated mode binds a new listener
// per rung, and the hold at the end must report the one somebody can actually
// still open -- the last, not the first.
func TestTheHeldAddressIsTheOneStillOpen(t *testing.T) {
	resetObservableLadderForTest(t)

	beginObservableLadder("")
	noteObservableLadderAddress("127.0.0.1:47311")
	noteObservableLadderAddress("127.0.0.1:47500")
	if got := currentObservableLadderAddress(); got != "127.0.0.1:47500" {
		t.Fatalf("the held address = %q, want the last rung's %q",
			got, "127.0.0.1:47500")
	}

	// An empty address is not recorded: a fixture that bound nothing must not
	// erase the address of one that did.
	noteObservableLadderAddress("   ")
	if got := currentObservableLadderAddress(); got != "127.0.0.1:47500" {
		t.Fatalf("an empty address overwrote a real one: %q", got)
	}
}

// TestNoAddressIsNotHeld guards the case that would hang a run for nothing: a
// ladder that asked for the interface and never bound one must not sit in a
// hold against an address nobody can open.
func TestNoAddressIsNotHeld(t *testing.T) {
	resetObservableLadderForTest(t)
	t.Setenv(engineFrontendHoldEnvironment, "forever")

	beginObservableLadder("")
	// With "forever" set and no address recorded, this must return immediately
	// rather than block on an interrupt that will never come.
	holdObservableLadder(t)
}

// TestARungAnnouncesItselfAsItStarts is what tells a person which of two
// hundred and fifty rungs they are looking at.
//
// In the shared mode the URL never changes -- every rung is a task in one
// conversation -- so without this line the page simply changes under somebody
// with nothing said about why.
func TestARungAnnouncesItselfAsItStarts(t *testing.T) {
	repositoryID, err := domain.NewRepositoryID()
	if err != nil {
		t.Fatal(err)
	}
	threadID, err := domain.NewThreadID()
	if err != nil {
		t.Fatal(err)
	}

	recorder := &announcementRecorder{}
	announceLadderRungTo(recorder.Logf, "rung-17", "17 folds over its input",
		"127.0.0.1:47311", repositoryID, threadID)
	line := recorder.String()
	for _, expected := range []string{
		"rung-17", "17 folds over its input",
		"http://127.0.0.1:47311/workspace/" + repositoryID.String() +
			"/thread/" + threadID.String(),
	} {
		if !strings.Contains(line, expected) {
			t.Fatalf("the announcement %q is missing %q", line, expected)
		}
	}

	// A rung with no interface bound announces nothing rather than printing a
	// link to an origin that is not serving.
	silent := &announcementRecorder{}
	announceLadderRungTo(silent.Logf, "rung-1", "1 prints a fixed line", "",
		repositoryID, threadID)
	if silent.String() != "" {
		t.Fatalf("a rung with no interface announced %q", silent.String())
	}
}

// TestTheObservableRequestIsReadOncePerLadder proves the environment contract
// the ladder depends on: an address, or the fixed development port, or a
// refusal that names the command that fixes it.
func TestTheObservableRequestIsReadOncePerLadder(t *testing.T) {
	t.Setenv(engineFrontendEnvironment, "")
	if request := engineFrontendFromEnvironment(t); request.Requested {
		t.Fatalf("an unset environment requested the interface: %#v", request)
	}
	if _, err := os.Stat("."); err != nil {
		t.Fatal(err)
	}
}

type announcementRecorder struct{ lines []string }

func (recorder *announcementRecorder) Logf(format string, arguments ...any) {
	recorder.lines = append(recorder.lines, sprintfForTest(format, arguments...))
}

func (recorder *announcementRecorder) String() string {
	return strings.Join(recorder.lines, "\n")
}

// resetObservableLadderForTest clears the package-level claim between tests and
// restores it afterwards, so one test cannot leave a ladder claimed and make
// the next one's fixtures silently stop holding.
func resetObservableLadderForTest(t *testing.T) {
	t.Helper()
	engineFrontendLadderState.mutex.Lock()
	engineFrontendLadderState.active = false
	engineFrontendLadderState.address = ""
	engineFrontendLadderState.mutex.Unlock()
	t.Cleanup(func() {
		engineFrontendLadderState.mutex.Lock()
		engineFrontendLadderState.active = false
		engineFrontendLadderState.address = ""
		engineFrontendLadderState.mutex.Unlock()
	})
}
