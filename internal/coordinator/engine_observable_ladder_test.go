package coordinator

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// engineFrontendLadder coordinates the browser interface across a whole ladder
// run rather than across one fixture.
//
// The interface mounted by startEngineWithRoot is correct for a single test:
// one application, one announcement, one hold when the test ends. A ladder is
// not that shape. Its two modes each break a different assumption:
//
//   - shared: ONE fixture on the parent test, alive for every rung. The
//     announcement names the repository and thread once, and every rung after
//     the first happens inside that same thread with nothing said about which
//     rung is under way -- so a person watching sees the conversation change
//     and cannot tell whether that is rung 3 or rung 40.
//   - isolated: ONE FIXTURE PER RUNG, each created on its own subtest and shut
//     down when that subtest ends. The per-fixture hold therefore fires at the
//     end of EVERY rung, pausing a 250-rung run for the hold duration each
//     time. A fifteen-minute hold across the ladder is sixty-two hours of
//     waiting.
//
// This type owns both: the hold is taken once, at the end of the whole ladder,
// and each rung announces itself as it begins.
//
// It is a package-level singleton because a `go test` process runs one ladder
// at a time by construction -- the ladder binds a fixed address, and two
// concurrent ones could not both have it -- and because the fixture that must
// suppress its hold has no reference to the ladder that wants it.
type engineFrontendLadder struct {
	mutex sync.Mutex
	// active reports that a ladder is running and owns the hold. When it is
	// false every fixture behaves exactly as it always has.
	active bool
	// address is the last address a fixture actually bound, which is what the
	// end-of-ladder hold reports.
	address string
}

var engineFrontendLadderState engineFrontendLadder

// beginObservableLadder claims the hold for the whole ladder.
//
// The caller must register holdObservableLadder as a cleanup AFTER whatever
// created its long-lived fixture, so it runs BEFORE that fixture is shut down:
// t.Cleanup is last-in-first-out, and holding an application that has already
// stopped would hold an interface answering nothing.
func beginObservableLadder(address string) {
	engineFrontendLadderState.mutex.Lock()
	defer engineFrontendLadderState.mutex.Unlock()
	engineFrontendLadderState.active = true
	engineFrontendLadderState.address = address
}

// noteObservableLadderAddress records the address the current rung bound.
//
// In the isolated mode each rung binds its own listener, and the hold at the
// end of the ladder must report the one a person can actually still open --
// which is the last, not the first.
func noteObservableLadderAddress(address string) {
	engineFrontendLadderState.mutex.Lock()
	defer engineFrontendLadderState.mutex.Unlock()
	if engineFrontendLadderState.active && strings.TrimSpace(address) != "" {
		engineFrontendLadderState.address = address
	}
}

// observableLadderOwnsTheHold reports whether a fixture should skip its own
// hold because a ladder will take one at the end.
func observableLadderOwnsTheHold() bool {
	engineFrontendLadderState.mutex.Lock()
	defer engineFrontendLadderState.mutex.Unlock()
	return engineFrontendLadderState.active
}

// holdObservableLadder takes the one hold the whole ladder gets, and releases
// the claim so a later test in the same process is unaffected.
func holdObservableLadder(t *testing.T) {
	t.Helper()
	engineFrontendLadderState.mutex.Lock()
	address := engineFrontendLadderState.address
	engineFrontendLadderState.active = false
	engineFrontendLadderState.mutex.Unlock()
	if strings.TrimSpace(address) == "" {
		return
	}
	holdEngineFrontend(t, address)
}

// announceLadderRung says which rung is under way and where to watch it.
//
// In the shared mode the URL does not change between rungs -- every rung is a
// task in one conversation -- so this is the only thing that tells a person
// which of the two hundred and fifty they are looking at. In the isolated mode
// the thread changes too, and the line carries the new one.
//
// It is deliberately printed when the rung STARTS rather than when it
// finishes. A line printed afterwards tells somebody where they could have
// been looking, which is not the same service.
func announceLadderRung(
	t *testing.T,
	ticket string,
	name string,
	address string,
	repositoryID domain.RepositoryID,
	threadID domain.ThreadID,
) {
	t.Helper()
	announceLadderRungTo(t.Logf, ticket, name, address, repositoryID, threadID)
}

// announceLadderRungTo writes the announcement to a sink.
//
// The sink is injected so the line can be asserted rather than eyeballed: an
// announcement is a promise about where to look, and one naming the wrong path
// sends somebody to a 404 and makes a working interface look broken. That is
// exactly how the original announcement was written wrongly once -- it named
// top-level /tasks and /pipeline paths this product does not have.
func announceLadderRungTo(
	logf func(string, ...any),
	ticket string,
	name string,
	address string,
	repositoryID domain.RepositoryID,
	threadID domain.ThreadID,
) {
	// A rung with no interface bound announces nothing. Printing a link to an
	// origin that is not serving is worse than printing none.
	if logf == nil || strings.TrimSpace(address) == "" {
		return
	}
	logf("\n"+
		"  ┌─ rung %s: %s ─\n"+
		"  │  http://%s/workspace/%s/thread/%s\n"+
		"  └─ the conversation, the task graph and the pipeline ledger are on "+
		"that one page.",
		ticket, name, address, repositoryID, threadID)
}

// currentObservableLadderAddress is the address the end-of-ladder hold would
// report. It exists so the choice can be checked without running a ladder.
func currentObservableLadderAddress() string {
	engineFrontendLadderState.mutex.Lock()
	defer engineFrontendLadderState.mutex.Unlock()
	return engineFrontendLadderState.address
}

// sprintfForTest renders a log line the way testing.T would, so a recorder can
// assert what a person would actually read.
func sprintfForTest(format string, arguments ...any) string {
	return fmt.Sprintf(format, arguments...)
}
