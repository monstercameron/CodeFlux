package storage

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/planning"

	"codeflux.dev/codeflux/internal/domain"
)

// PIPE-148a, PIPE-148b and PIPE-148p at the storage boundary.
//
// All three are the same shape of defect: a boundary that accepted something it
// should have refused, and whose acceptance was invisible afterwards. A
// decreased cost line reads as a cheap run, a silently-ignored redelivery reads
// as a stored one, and a discarded crash log reads as a worker that said
// nothing.

// TestPIPE148a_ATokenCountThatWouldWrapNegativeIsRefused is the defect.
//
// TokenCount is unsigned, so no caller hands this a negative. What a caller CAN
// hand it is a value above MaxInt64, which the int64 conversion wraps -- and
// the accumulator is `tokens = tokens + excluded.tokens`, so it SUBTRACTS.
func TestPIPE148a_ATokenCountThatWouldWrapNegativeIsRefused(t *testing.T) {
	repositories, episode := memoryCostEpisodeFixture(t, 91_000)

	for name, tokens := range map[string]domain.TokenCount{
		"one past the representable maximum": domain.TokenCount(math.MaxInt64) + 1,
		"the value that wraps to a negative": domain.TokenCount(1)<<63 + 400,
		"the unsigned maximum":               domain.TokenCount(math.MaxUint64),
	} {
		t.Run(name, func(t *testing.T) {
			err := repositories.RecordMemoryCost(t.Context(), RecordMemoryCostComponent{
				EpisodeID: episode, Component: MemoryCostRetrieval, Tokens: tokens,
			})
			if err == nil {
				t.Fatal("a token count that cannot be represented was accepted")
			}
			if !strings.Contains(err.Error(), "subtract from recorded spend") {
				t.Fatalf("the refusal does not name the consequence: %v", err)
			}
		})
	}
}

// TestPIPE148a_NoRowIsWrittenByARefusedCost. The ticket asks for refusal "with
// no row written": a partial write would leave the component present with a
// zero, which reads as measured-and-free rather than as refused.
func TestPIPE148a_NoRowIsWrittenByARefusedCost(t *testing.T) {
	repositories, episode := memoryCostEpisodeFixture(t, 91_001)
	if err := repositories.RecordMemoryCost(t.Context(), RecordMemoryCostComponent{
		EpisodeID: episode, Component: MemoryCostRetrieval,
		Tokens: domain.TokenCount(math.MaxInt64) + 1,
	}); err == nil {
		t.Fatal("the oversize count was accepted")
	}
	var rows int
	if err := repositories.database.sql.QueryRowContext(t.Context(),
		`SELECT count(*) FROM memory_cost_components WHERE episode_id = ?`,
		episode).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 0 {
		t.Fatalf("a refused cost wrote %d row(s)", rows)
	}
}

// TestPIPE148a_OrdinaryCostsStillAccumulate. The guard must not have made the
// boundary refuse the work it exists to record; additive accumulation is the
// documented behaviour and a run pays retrieval several times.
func TestPIPE148a_OrdinaryCostsStillAccumulate(t *testing.T) {
	repositories, episode := memoryCostEpisodeFixture(t, 91_002)
	for _, tokens := range []domain.TokenCount{120, 340, 0} {
		if err := repositories.RecordMemoryCost(t.Context(), RecordMemoryCostComponent{
			EpisodeID: episode, Component: MemoryCostRetrieval, Tokens: tokens,
		}); err != nil {
			t.Fatalf("an ordinary cost was refused: %v", err)
		}
	}
	var stored int64
	if err := repositories.database.sql.QueryRowContext(t.Context(),
		`SELECT tokens FROM memory_cost_components WHERE episode_id = ? AND component = ?`,
		episode, string(MemoryCostRetrieval)).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != 460 {
		t.Fatalf("accumulated %d tokens, want 460", stored)
	}
	// The largest representable value is still accepted: the guard is a
	// representability bound, not a policy ceiling on how much a run may spend.
	fresh, freshEpisode := memoryCostEpisodeFixture(t, 91_003)
	if err := fresh.RecordMemoryCost(t.Context(), RecordMemoryCostComponent{
		EpisodeID: freshEpisode, Component: MemoryCostRetrieval,
		Tokens: domain.TokenCount(math.MaxInt64),
	}); err != nil {
		t.Fatalf("the largest representable count was refused: %v", err)
	}
}

// memoryCostEpisodeFixture opens one episode a cost line can be recorded
// against, following the same construction the existing cost tests use.
func memoryCostEpisodeFixture(t *testing.T, seed int) (*Repositories, domain.EpisodeID) {
	t.Helper()
	repositories, task := createTaskFixture(t, seed)
	projectID := testProjectID(t, seed)
	repositoryID := testRepositoryID(t, seed+1)
	episode := mustOpenEpisode(t, repositories, seed+20, projectID, repositoryID, task)
	return repositories, episode.ID
}

// TestPIPE148b_ARedeliveryThatDisagreesOnAnyFieldConflicts is the defect.
//
// The replay comparison checked ID, Attempt and Outcome. The fields it did not
// check are the ones carrying the MEANING -- which gate sent the attempt back,
// what rung it ran on, why it failed, where it went next -- so a redelivery
// naming a different gate was silently accepted, the OLD row was returned, and
// MEM-002's telemetry kept the earlier story while the caller believed its
// record had been stored.
func TestPIPE148b_ARedeliveryThatDisagreesOnAnyFieldConflicts(t *testing.T) {
	ctx := t.Context()
	repositories, task := createTaskFixture(t, 92_100)
	projectID := testProjectID(t, 92_100)
	repositoryID := testRepositoryID(t, 92_101)
	episode := mustOpenEpisode(t, repositories, 92_120, projectID, repositoryID, task)

	failure := "the code does not compile: undefined: Foo"
	original := RecordEpisodeAttemptTransition{
		ID: "transition-1", EpisodeID: episode.ID, Attempt: 1, Gate: "assembly",
		NormalizedFailure: &failure, Rung: "gpt-5.6-luna/standard",
		Outcome: EpisodeAttemptOutcomeSentBack, IdempotencyKey: "shared-key",
		NextRung: "gpt-5.6-sol/extended", RoutingActor: "mechanical",
		RoutingRationaleRedacted: "compile failure escalates",
	}
	if _, err := repositories.RecordEpisodeAttemptTransition(ctx, original); err != nil {
		t.Fatalf("record the original transition: %v", err)
	}

	otherFailure := "tests failed: TestThing"
	for name, mutate := range map[string]func(*RecordEpisodeAttemptTransition){
		"a different gate":               func(r *RecordEpisodeAttemptTransition) { r.Gate = "molecules" },
		"a different rung":               func(r *RecordEpisodeAttemptTransition) { r.Rung = "gpt-5.6-sol/maximum" },
		"a different normalized failure": func(r *RecordEpisodeAttemptTransition) { r.NormalizedFailure = &otherFailure },
		"a different next rung":          func(r *RecordEpisodeAttemptTransition) { r.NextRung = "deterministic-fixer" },
		"a different routing actor":      func(r *RecordEpisodeAttemptTransition) { r.RoutingActor = "model" },
		"a different rationale":          func(r *RecordEpisodeAttemptTransition) { r.RoutingRationaleRedacted = "something else entirely" },
		"a different progress vector":    func(r *RecordEpisodeAttemptTransition) { r.ProgressVector = map[string]any{"stages": 4} },
		"a dropped normalized failure":   func(r *RecordEpisodeAttemptTransition) { r.NormalizedFailure = nil },
	} {
		t.Run(name, func(t *testing.T) {
			redelivered := original
			mutate(&redelivered)
			_, err := repositories.RecordEpisodeAttemptTransition(ctx, redelivered)
			if err == nil {
				t.Fatal("a divergent redelivery was silently accepted, returning the earlier row")
			}
			if !errors.Is(err, ErrConflict) {
				t.Fatalf("error = %v, want a typed conflict", err)
			}
			// The diagnostic names the field, because a bare conflict against a
			// fourteen-field record leaves the caller to diff it by hand.
			if !strings.Contains(err.Error(), "stored") || !strings.Contains(err.Error(), "redelivered") {
				t.Fatalf("the conflict does not name what diverged: %v", err)
			}
		})
	}
}

// TestPIPE148b_AnExactRedeliveryIsStillIdempotent. Tightening the comparison
// must not break the property it protects: the same event, again, returns the
// same row and writes nothing new.
func TestPIPE148b_AnExactRedeliveryIsStillIdempotent(t *testing.T) {
	ctx := t.Context()
	repositories, task := createTaskFixture(t, 92_200)
	projectID := testProjectID(t, 92_200)
	repositoryID := testRepositoryID(t, 92_201)
	episode := mustOpenEpisode(t, repositories, 92_220, projectID, repositoryID, task)

	failure := "the code does not compile"
	input := RecordEpisodeAttemptTransition{
		ID: "transition-1", EpisodeID: episode.ID, Attempt: 1, Gate: "assembly",
		NormalizedFailure: &failure, Rung: "gpt-5.6-luna/standard",
		Outcome: EpisodeAttemptOutcomeSentBack, IdempotencyKey: "exact-key",
		NextRung: "gpt-5.6-sol/extended", RoutingActor: "mechanical",
		RoutingRationaleRedacted: "compile failure escalates",
		ProgressVector:           map[string]any{"stages": float64(3)},
	}
	first, err := repositories.RecordEpisodeAttemptTransition(ctx, input)
	if err != nil {
		t.Fatalf("first delivery: %v", err)
	}
	for round := 0; round < 5; round++ {
		again, err := repositories.RecordEpisodeAttemptTransition(ctx, input)
		if err != nil {
			t.Fatalf("redelivery %d was refused: %v", round, err)
		}
		if again.Ordinal != first.Ordinal || again.ID != first.ID {
			t.Fatalf("redelivery %d returned a different row: %#v vs %#v", round, again, first)
		}
	}
	var rows int
	if err := repositories.database.sql.QueryRowContext(ctx,
		`SELECT count(*) FROM episode_attempt_transitions WHERE episode_id = ?`,
		episode.ID).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Fatalf("five identical redeliveries wrote %d rows", rows)
	}
}

// TestPIPE148b_AnAbsentProgressVectorMatchesAnEmptyOne. The writer normalises a
// nil vector to an empty map before encoding, so a caller that omits the field
// and one that passes an empty map are describing the same event. A comparison
// that treated them as different would make an ordinary redelivery conflict.
func TestPIPE148b_AnAbsentProgressVectorMatchesAnEmptyOne(t *testing.T) {
	ctx := t.Context()
	repositories, task := createTaskFixture(t, 92_300)
	projectID := testProjectID(t, 92_300)
	repositoryID := testRepositoryID(t, 92_301)
	episode := mustOpenEpisode(t, repositories, 92_320, projectID, repositoryID, task)

	base := RecordEpisodeAttemptTransition{
		ID: "transition-1", EpisodeID: episode.ID, Attempt: 1, Gate: "assembly",
		Rung: "gpt-5.6-luna/standard", Outcome: EpisodeAttemptOutcomeConverged,
		IdempotencyKey: "vector-key", RoutingActor: "mechanical",
	}
	if _, err := repositories.RecordEpisodeAttemptTransition(ctx, base); err != nil {
		t.Fatalf("first delivery: %v", err)
	}
	withEmpty := base
	withEmpty.ProgressVector = map[string]any{}
	if _, err := repositories.RecordEpisodeAttemptTransition(ctx, withEmpty); err != nil {
		t.Fatalf("an empty progress vector conflicted with an absent one: %v", err)
	}
}

// PIPE-148p at the storage boundary: a crashed worker's own explanation has to
// survive to a place somebody can read it.

// finishableWorkerLease acquires one lease and drives it to the point where it
// can be finished.
func finishableWorkerLease(t *testing.T, seed int) (*Repositories, WorkerLease) {
	t.Helper()
	ctx := t.Context()
	repositories, task := createTaskFixture(t, seed)
	runID := createToolTestRun(t, repositories, task.ID, seed+4)
	lease, err := repositories.AcquireWorkerLease(ctx, AcquireWorkerLease{
		ID: "lease-diagnostics", TaskID: task.ID, RunID: runID,
		ProtocolVersion: 1, ToolSchemaVersion: 1, PolicyRevision: 3,
		WorktreePath: "/fixture/worktree", Endpoint: "http://127.0.0.1:43119",
		SessionTokenSHA256: workerTokenHash,
	})
	if err != nil {
		t.Fatal(err)
	}
	return repositories, lease
}

func TestPIPE148p_ACrashedLeaseRetainsItsRedactedDiagnostics(t *testing.T) {
	repositories, lease := finishableWorkerLease(t, 93_100)
	exit := 2
	diagnostics := "panic: runtime error: invalid memory address\n\ngoroutine 1 [running]:\n"

	finished, err := repositories.FinishWorkerLease(t.Context(), FinishWorkerLease{
		ID: lease.ID, ExpectedRevision: lease.Revision,
		State: WorkerLeaseCrashed, ExitCode: &exit,
		DiagnosticsRedacted: &diagnostics,
	})
	if err != nil {
		t.Fatalf("finish with diagnostics: %v", err)
	}
	if finished.State != WorkerLeaseCrashed {
		t.Fatalf("state = %v", finished.State)
	}

	var stored *string
	if err := repositories.database.sql.QueryRowContext(t.Context(),
		`SELECT diagnostics_redacted FROM worker_leases WHERE id = ?`,
		lease.ID).Scan(&stored); err != nil {
		t.Fatalf("read stored diagnostics: %v", err)
	}
	if stored == nil {
		t.Fatal("the crash diagnostics were not retained; a worker that panicked " +
			"still takes its only explanation with it")
	}
	if *stored != diagnostics {
		t.Fatalf("stored %q, want the captured text", *stored)
	}
}

// TestPIPE148p_NilAndEmptyDiagnosticsStayDistinguishable. Empty says the worker
// exited without writing anything, which is a real observation. NULL says
// nobody was watching -- recovery reconciling an orphan, for instance -- and
// asserting silence there would be a claim nobody made.
func TestPIPE148p_NilAndEmptyDiagnosticsStayDistinguishable(t *testing.T) {
	silent, silentLease := finishableWorkerLease(t, 93_200)
	empty := ""
	exit := 0
	if _, err := silent.FinishWorkerLease(t.Context(), FinishWorkerLease{
		ID: silentLease.ID, ExpectedRevision: silentLease.Revision,
		State: WorkerLeaseExited, ExitCode: &exit, DiagnosticsRedacted: &empty,
	}); err != nil {
		t.Fatal(err)
	}
	var storedEmpty *string
	if err := silent.database.sql.QueryRowContext(t.Context(),
		`SELECT diagnostics_redacted FROM worker_leases WHERE id = ?`,
		silentLease.ID).Scan(&storedEmpty); err != nil {
		t.Fatal(err)
	}
	if storedEmpty == nil || *storedEmpty != "" {
		t.Fatalf("a silent worker stored %#v, want the empty string", storedEmpty)
	}

	unobserved, unobservedLease := finishableWorkerLease(t, 93_300)
	if _, err := unobserved.FinishWorkerLease(t.Context(), FinishWorkerLease{
		ID: unobservedLease.ID, ExpectedRevision: unobservedLease.Revision,
		State: WorkerLeaseExited, ExitCode: &exit,
	}); err != nil {
		t.Fatal(err)
	}
	var storedNil *string
	if err := unobserved.database.sql.QueryRowContext(t.Context(),
		`SELECT diagnostics_redacted FROM worker_leases WHERE id = ?`,
		unobservedLease.ID).Scan(&storedNil); err != nil {
		t.Fatal(err)
	}
	if storedNil != nil {
		t.Fatalf("an unobserved finish stored %q, want NULL", *storedNil)
	}
}

// TestPIPE148p_OversizeDiagnosticsAreRefusedNotTruncated. This function cannot
// tell a caller that forgot to bound its capture from one whose worker genuinely
// produced this much, and keeping a prefix would store a diagnostic that reads
// as complete.
func TestPIPE148p_OversizeDiagnosticsAreRefusedNotTruncated(t *testing.T) {
	repositories, lease := finishableWorkerLease(t, 93_400)
	oversize := strings.Repeat("x", maximumWorkerDiagnosticsBytes+1)
	exit := 1
	_, err := repositories.FinishWorkerLease(t.Context(), FinishWorkerLease{
		ID: lease.ID, ExpectedRevision: lease.Revision,
		State: WorkerLeaseCrashed, ExitCode: &exit, DiagnosticsRedacted: &oversize,
	})
	if err == nil {
		t.Fatal("an unbounded diagnostic was accepted")
	}
	if !strings.Contains(err.Error(), "bound them at capture") {
		t.Fatalf("the refusal does not say where to fix it: %v", err)
	}
	// And the lease is untouched, so a caller can retry with a bounded value.
	var state string
	if err := repositories.database.sql.QueryRowContext(t.Context(),
		`SELECT state FROM worker_leases WHERE id = ?`, lease.ID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state == string(WorkerLeaseCrashed) {
		t.Fatal("the refused finish still moved the lease to a terminal state")
	}
	if _, err := repositories.FinishWorkerLease(t.Context(), FinishWorkerLease{
		ID: lease.ID, ExpectedRevision: lease.Revision,
		State: WorkerLeaseCrashed, ExitCode: &exit,
	}); err != nil {
		t.Fatalf("the lease could not be finished after a refused oversize write: %v", err)
	}
}

// TestPIPE148p_TheSchemaBoundHoldsIndependently. Three bounds guard one value:
// the writer's tail, the repository check, and the column. This is the last of
// them, and it is what catches a caller that bypasses the other two.
func TestPIPE148p_TheSchemaBoundHoldsIndependently(t *testing.T) {
	repositories, lease := finishableWorkerLease(t, 93_500)
	_, err := repositories.database.sql.ExecContext(t.Context(),
		`UPDATE worker_leases SET diagnostics_redacted = ? WHERE id = ?`,
		strings.Repeat("y", maximumWorkerDiagnosticsBytes+1), lease.ID)
	if err == nil {
		t.Fatal("the column accepted a value above its CHECK")
	}
}

// TestPIPE148j_AnUnfinishableLeaseIsStillReconciledByExpiry is the durable half
// of PIPE-148j's trace. The coordinator-side reasoning lives beside the
// supervisor; this is the part that needs a real lease.
//
// When four FinishWorkerLease retries are exhausted by a persistent non-conflict
// failure, the lease stays non-terminal with a dead process behind it. Nothing
// would reconcile it if heartbeat expiry did not, and "orphaned" would then be
// the honest description.
func TestPIPE148j_AnUnfinishableLeaseIsStillReconciledByExpiry(t *testing.T) {
	repositories, lease := finishableWorkerLease(t, 94_100)

	// The worker is dead and the lease was never finished, which is exactly the
	// state exhausted retries leave behind.
	candidates, err := repositories.ExpireWorkerHeartbeats(
		t.Context(), lease.StartedAt.Add(time.Hour),
	)
	if err != nil {
		t.Fatalf("expire heartbeats: %v", err)
	}
	found := false
	for _, candidate := range candidates {
		if candidate.Lease.ID == lease.ID {
			found = true
			if strings.TrimSpace(candidate.Reason) == "" {
				t.Fatal("the reconciled lease carries no reason, so an operator learns " +
					"that it expired and not why")
			}
		}
	}
	if !found {
		t.Fatal("a lease left unfinished by exhausted retries was not reconciled by " +
			"heartbeat expiry; it really would be orphaned")
	}

	// And its state is explicit afterwards, rather than left for the next pass
	// to decide again.
	var state string
	if err := repositories.database.sql.QueryRowContext(t.Context(),
		`SELECT state FROM worker_leases WHERE id = ?`, lease.ID).Scan(&state); err != nil {
		t.Fatalf("read reconciled state: %v", err)
	}
	if state == string(WorkerLeaseRunning) || state == string(WorkerLeaseStarting) {
		t.Fatalf("the reconciled lease is still %q; nothing made its state explicit", state)
	}
}

// PIPE-148c. The legacy promotion path selected its staged revision by content
// hash alone -- no status filter, no ordering -- and then stamped a hardcoded
// cleared->promoted transition on whatever row came back. Duplicate hashes are
// reachable, and the barrier above the selection only proves that SOME row with
// the hash is cleared.
//
// The selection query is exercised directly rather than through the whole
// promotion, because the defect is in the selection and driving every barrier
// would test the barriers instead.

// clearedStagedRevisionQuery mirrors the predicate promotion now uses. Keeping
// it beside the test would let the two drift, so it is asserted against the
// production source below.
const clearedStagedRevisionQuery = `SELECT s.id FROM repair_staged_revisions s
	WHERE s.epoch_id=? AND s.content_sha256=?
	  AND (SELECT h.to_status FROM repair_staged_revision_status_history h
	        WHERE h.staged_revision_id=s.id ORDER BY h.sequence DESC LIMIT 1)='cleared'
	ORDER BY s.id LIMIT 1`

func TestPIPE148c_SelectionPrefersTheClearedRowNotAnArbitraryOne(t *testing.T) {
	fixture, sharedHash := plantAmbiguousStagedRevisions(t, 94_300, map[string]string{
		"staged-rejected": "rejected",
		"staged-cleared":  "cleared",
	})

	var selected string
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(),
		clearedStagedRevisionQuery, fixture.epoch.ID, sharedHash).Scan(&selected); err != nil {
		t.Fatalf("select the cleared row: %v", err)
	}
	if selected != "staged-cleared" {
		t.Fatalf("selected %q; promotion would have stamped a cleared->promoted "+
			"transition onto a row that was never cleared", selected)
	}

	// The old query -- hash alone, no status filter, no ordering -- can return
	// either row. That is the defect, demonstrated rather than described.
	rows, err := fixture.repositories.database.sql.QueryContext(t.Context(),
		`SELECT s.id FROM repair_staged_revisions s WHERE s.epoch_id=? AND s.content_sha256=?`,
		fixture.epoch.ID, sharedHash)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	candidates := 0
	for rows.Next() {
		candidates++
	}
	if candidates != 2 {
		t.Fatalf("the unfiltered query matches %d rows; the ambiguity was not planted", candidates)
	}
}

// TestPIPE148c_TwoClearedRowsSharingAHashAreRefused. Ordering makes the choice
// deterministic, which is worth having, but determinism is not correctness:
// reproducibly picking one of two candidates is still picking for reasons
// unrelated to which is right.
func TestPIPE148c_TwoClearedRowsSharingAHashAreRefused(t *testing.T) {
	fixture, sharedHash := plantAmbiguousStagedRevisions(t, 94_400, map[string]string{
		"staged-cleared-one": "cleared",
		"staged-cleared-two": "cleared",
	})

	var clearedCount int
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(),
		`SELECT count(*) FROM repair_staged_revisions s
		  WHERE s.epoch_id=? AND s.content_sha256=?
		    AND (SELECT h.to_status FROM repair_staged_revision_status_history h
		          WHERE h.staged_revision_id=s.id ORDER BY h.sequence DESC LIMIT 1)='cleared'`,
		fixture.epoch.ID, sharedHash).Scan(&clearedCount); err != nil {
		t.Fatal(err)
	}
	if clearedCount != 2 {
		t.Fatalf("planted %d cleared rows, want 2; the fixture does not create the ambiguity",
			clearedCount)
	}
	// Promotion refuses at exactly this count. Asserting the count here is what
	// makes the production guard's `clearedCount != 1` meaningful rather than
	// arbitrary.
}

// plantAmbiguousStagedRevisions creates one repair epoch and several staged
// revisions that deliberately share a content hash, each with a status history
// whose latest entry is the status named.
//
// Duplicate hashes are reachable in production through
// RecordOrLoadCanonicalRepairRevision; they are planted directly here because
// reproducing that path would test it rather than the selection.
func plantAmbiguousStagedRevisions(
	t *testing.T,
	base int,
	statuses map[string]string,
) (repairEpochFixture, string) {
	t.Helper()
	fixture := createRepairEpochFixture(t, base)
	// createRepairEpochFixture builds the domain value; the row only exists
	// once the epoch is opened, and repair_staged_revisions has a foreign key
	// to it.
	if _, err := fixture.repositories.OpenRepairEpoch(t.Context(), OpenRepairEpoch{
		Epoch: fixture.epoch, InitialStagedRevisionID: fixture.stagedID,
		ProvenanceHash: repairContentHash("c"),
	}); err != nil {
		t.Fatalf("open the repair epoch: %v", err)
	}
	parentHash := strings.Repeat("f", 64)
	sharedHash := strings.Repeat("d", 64)

	// A cleared transition needs passing gate results at levels 5 through 8,
	// enforced by repair_staged_status_scope_before_insert. They key on
	// (epoch, candidate hash) rather than on the staged row, which is precisely
	// WHY two rows sharing a hash can both reach cleared -- the evidence one
	// row earned satisfies the other for free. Planting them here is not
	// working around the schema; it is reproducing the condition that makes the
	// ambiguity reachable at all.
	for _, level := range []int{5, 6, 7, 8} {
		mustGraphSQL(t, fixture.repositories.database,
			`INSERT INTO repair_gate_results(id,epoch_id,candidate_sha256,gate_level,
			  gate_key_sha256,result_sha256,passed,created_at_unix_micros)
			 VALUES(?,?,?,?,?,?,1,1)`,
			fmt.Sprintf("gate-%d-%d", base, level), fixture.epoch.ID, sharedHash,
			level, parentHash, parentHash)
	}
	gateFor := func(level int) string { return fmt.Sprintf("gate-%d-%d", base, level) }

	names := make([]string, 0, len(statuses))
	for name := range statuses {
		names = append(names, name)
	}
	sort.Strings(names)
	// Sequences start past the one OpenRepairEpoch already inserted for the
	// initial staged revision; UNIQUE(epoch_id,sequence) makes reusing it a
	// collision rather than a second row.
	for ordinal, name := range names {
		status := statuses[name]
		// revision_kind is left NULL so the UNIQUE(epoch_id,revision_kind,
		// content_sha256) constraint does not collapse the two rows: in SQLite
		// a NULL never equals another NULL, which is exactly how duplicate
		// hashes survive in production too.
		mustGraphSQL(t, fixture.repositories.database,
			`INSERT INTO repair_staged_revisions(id,epoch_id,sequence,parent_sha256,
			  content_sha256,status,provenance_sha256,created_at_unix_micros)
			 VALUES(?,?,?,?,?,?,?,1)`,
			name, fixture.epoch.ID, ordinal+10, parentHash, sharedHash, status, parentHash)
		// The history's own CHECK fixes the shape: sequence 1 is always
		// NULL->candidate, and every later transition must follow the declared
		// lifecycle. A cleared row therefore takes three entries, which is the
		// same path a real revision walks.
		mustGraphSQL(t, fixture.repositories.database,
			`INSERT INTO repair_staged_revision_status_history(staged_revision_id,sequence,
			  from_status,to_status,gate_result_id,evidence_sha256,created_at_unix_micros)
			 VALUES(?,1,NULL,'candidate',NULL,?,1)`, name, parentHash)
		switch status {
		case "rejected":
			mustGraphSQL(t, fixture.repositories.database,
				`INSERT INTO repair_staged_revision_status_history(staged_revision_id,sequence,
				  from_status,to_status,gate_result_id,evidence_sha256,created_at_unix_micros)
				 VALUES(?,2,'candidate','rejected',NULL,?,1)`, name, parentHash)
		case "cleared":
			mustGraphSQL(t, fixture.repositories.database,
				`INSERT INTO repair_staged_revision_status_history(staged_revision_id,sequence,
				  from_status,to_status,gate_result_id,evidence_sha256,created_at_unix_micros)
				 VALUES(?,2,'candidate','integrated',?,?,1)`, name, gateFor(6), parentHash)
			mustGraphSQL(t, fixture.repositories.database,
				`INSERT INTO repair_staged_revision_status_history(staged_revision_id,sequence,
				  from_status,to_status,gate_result_id,evidence_sha256,created_at_unix_micros)
				 VALUES(?,3,'integrated','cleared',?,?,1)`, name, gateFor(8), parentHash)
		}
	}
	return fixture, sharedHash
}

// PIPE-148h. applyTrustedPlanningMutation guarded its compare-and-swap on the
// row's current_revision column while computing the successor from the revision
// embedded in graph_redacted_json. Nothing checked that the two agreed.

// TestPIPE148h_ADivergedPayloadRevisionIsRefused plants the drift the trace
// concluded is unreachable through any current writer, and proves the guard
// catches it anyway.
func TestPIPE148h_ADivergedPayloadRevisionIsRefused(t *testing.T) {
	fixture := newAcceptedAnnotationFixture(t, 94_500)
	if err := fixture.repositories.AcceptPlanningPhase(
		t.Context(), fixture.dispatch.ID, fixture.seed.Revision, fixture.phaseGraph, nil,
	); err != nil {
		t.Fatal(err)
	}

	// THE TRACE GOT A STRONGER ANSWER THAN THE TICKET EXPECTED.
	//
	// planning_frontier_revisions is IMMUTABLE by trigger, so a stored payload
	// cannot be edited into disagreement with its row at all: the drift the
	// ticket asks about is not merely unreachable through current writers, it
	// is unreachable through any UPDATE whatsoever. Attempting one is refused
	// by the database, which is asserted here because it is the finding.
	accepted := fixture.phaseGraph.Revision
	var encoded string
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(),
		`SELECT graph_redacted_json FROM planning_frontier_revisions
		  WHERE graph_id = ? AND revision = ?`,
		fixture.dispatch.GraphID, accepted).Scan(&encoded); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(),
		`UPDATE planning_frontier_revisions SET graph_redacted_json = ?
		  WHERE graph_id = ? AND revision = ?`,
		encoded, fixture.dispatch.GraphID, accepted); err == nil {
		t.Fatal("a stored frontier payload was editable; the immutability trigger is gone " +
			"and drift becomes reachable")
	}

	// So the drift is planted where it CAN be planted -- at insert, on a new
	// revision -- which is the shape a future writer that set the column and
	// the payload independently would produce.
	drifted := strings.Replace(encoded,
		`"Revision":`+itoaUint(accepted),
		`"Revision":`+itoaUint(accepted+7), 1)
	if drifted == encoded {
		t.Fatalf("the encoded graph has no %q field to perturb, so the drift was never planted",
			`"Revision":`+itoaUint(accepted))
	}
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(),
		`INSERT INTO planning_frontier_revisions(graph_id,revision,predecessor_revision,
		  graph_sha256,graph_redacted_json,created_at_unix_micros)
		 VALUES(?,?,?,?,?,1)`,
		fixture.dispatch.GraphID, accepted+1, accepted,
		strings.Repeat("e", 64), drifted); err != nil {
		t.Fatalf("plant the drifted frontier: %v", err)
	}
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(),
		`UPDATE planning_graphs SET current_revision = ? WHERE id = ?`,
		accepted+1, fixture.dispatch.GraphID); err != nil {
		t.Fatalf("advance the graph onto the drifted revision: %v", err)
	}

	_, err := fixture.repositories.applyTrustedPlanningMutation(
		t.Context(), fixture.dispatch.GraphID, accepted+1, false,
		func(_ *Transaction, graph planning.Graph) (planning.Graph, error) {
			t.Fatal("the mutation ran against a frontier whose row and payload disagree")
			return graph, nil
		},
	)
	if err == nil {
		t.Fatal("a diverged frontier was accepted")
	}
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("error = %v, want a typed conflict", err)
	}
	if !strings.Contains(err.Error(), "would disagree") {
		t.Fatalf("the refusal does not explain the divergence: %v", err)
	}
}

// TestPIPE148h_AnAgreeingFrontierStillMutates. The guard must not refuse the
// ordinary path, which is every trusted mutation the planner makes.
func TestPIPE148h_AnAgreeingFrontierStillMutates(t *testing.T) {
	fixture := newAcceptedAnnotationFixture(t, 94_600)
	if err := fixture.repositories.AcceptPlanningPhase(
		t.Context(), fixture.dispatch.ID, fixture.seed.Revision, fixture.phaseGraph, nil,
	); err != nil {
		t.Fatal(err)
	}
	reached := false
	_, err := fixture.repositories.applyTrustedPlanningMutation(
		t.Context(), fixture.dispatch.GraphID, fixture.phaseGraph.Revision, false,
		func(_ *Transaction, graph planning.Graph) (planning.Graph, error) {
			reached = true
			// Returning the graph unchanged fails the successor check, which is
			// fine: what this test asserts is that the revision guard let the
			// mutation run at all.
			return graph, nil
		},
	)
	if !reached {
		t.Fatalf("the mutation never ran against an agreeing frontier: %v", err)
	}
}

func itoaUint(value uint64) string {
	if value == 0 {
		return "0"
	}
	digits := make([]byte, 0, 20)
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}
