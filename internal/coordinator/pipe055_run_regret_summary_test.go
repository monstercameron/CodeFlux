package coordinator

import (
	"context"
	"database/sql"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"

	_ "modernc.org/sqlite"
)

// TestPIPE055_CombineRunRegretSkipSummaryCarriesBothFiguresTogether covers
// the pure combinator directly: given an already-computed SkipAuditResult
// (skip_audit.go's own exported type, unmodified by this ticket) and a
// storage.ReuseRegretMeasurement, the combined RunRegretSkipSummary must
// carry both the skip ratio AND the regret count -- and its own Detail()
// string must state both, together, which is the literal ticket text
// ("report the run's regret count beside the skip ratio").
func TestPIPE055_CombineRunRegretSkipSummaryCarriesBothFiguresTogether(t *testing.T) {
	skipAudit := SkipAuditResult{
		TotalStages: 10, Satisfied: 6, Skipped: 3, NotImplemented: 1,
		SkipRatio: 0.4,
	}
	regret := storage.ReuseRegretMeasurement{RecallMisses: 2, RegistryGaps: 5}

	summary := CombineRunRegretSkipSummary(skipAudit, regret)
	if summary.SkipRatio != 0.4 {
		t.Fatalf("SkipRatio = %v, want 0.4", summary.SkipRatio)
	}
	if summary.RegretCount != 7 {
		t.Fatalf("RegretCount = %d, want 7 (2 recall-miss + 5 registry-gap)", summary.RegretCount)
	}
	if summary.RecallMisses != 2 || summary.RegistryGaps != 5 {
		t.Fatalf("summary = %+v, want RecallMisses=2 RegistryGaps=5", summary)
	}

	detail := summary.Detail()
	if !containsSubstring(detail, "skip ratio") || !containsSubstring(detail, "regret count") {
		t.Fatalf("detail %q does not name both the skip ratio and the regret count", detail)
	}

	evidence := summary.Evidence()
	for _, key := range []string{
		"skip_ratio", "total_stages", "skipped", "not_implemented",
		"reuse_regret_count", "reuse_regret_recall_misses", "reuse_regret_registry_gaps",
	} {
		if _, present := evidence[key]; !present {
			t.Errorf("evidence carries no %q", key)
		}
	}
	if evidence["reuse_regret_count"] != 7 {
		t.Errorf("evidence reuse_regret_count = %v, want 7", evidence["reuse_regret_count"])
	}
}

// TestPIPE055_CombineRunRegretSkipSummaryZeroRegretsIsStillReported proves
// the combinator does not conflate "zero regrets" with "no data": a run
// that reused everything it needed reports RegretCount 0 explicitly,
// alongside whatever its skip ratio is, rather than omitting the figure.
func TestPIPE055_CombineRunRegretSkipSummaryZeroRegretsIsStillReported(t *testing.T) {
	skipAudit := SkipAuditResult{TotalStages: 4, Satisfied: 4, SkipRatio: 0}
	regret := storage.ReuseRegretMeasurement{}

	summary := CombineRunRegretSkipSummary(skipAudit, regret)
	if summary.RegretCount != 0 {
		t.Fatalf("RegretCount = %d, want 0", summary.RegretCount)
	}
	if _, present := summary.Evidence()["reuse_regret_count"]; !present {
		t.Fatal("a zero regret count must still appear in evidence, not be omitted")
	}
}

// TestPIPE055_BuildRunRegretSkipSummaryReadsRealStorage drives
// BuildRunRegretSkipSummary end to end over a real SQLite database: it
// seeds a real pipeline-stage ledger for one (task, run, attempt) and a
// real reuse-regret record for the SAME (task, run), through the same
// storage.RecordPipelineStageResult and storage.RecordReuseRegrets calls
// production code uses, and proves the summary this function returns
// reports the exact skip ratio ComputeSkipAudit would compute from those
// rows AND the exact regret count MeasureReuseRegretForRun would compute
// from those rows -- together, in one value.
func TestPIPE055_BuildRunRegretSkipSummaryReadsRealStorage(t *testing.T) {
	repositories, _ := mustOpenRetrievalRepositories(t)
	projectID, repositoryID := mustCreateForecastFixtureProjectAndRepository(t, repositories)
	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	mustCreateForecastFixtureTask(t, repositories, projectID, repositoryID, taskID)
	runID, err := domain.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	// The stage ledger and the regret record both FOREIGN KEY runs(id)
	// (migrations 000030 and 000058), so the run this summary is ABOUT has
	// to exist. Production reaches a run through the whole preflight chain;
	// this fixture follows the sanctioned raw-SQL pattern (mustSetTaskState,
	// MEM-001a) for a row no exported method mints in isolation.
	mustInsertBareRun(t, repositories, taskID, runID)

	// Three stages besides the audit itself: one satisfied, one skipped, one
	// not-implemented -- 2 of 3 established nothing, a 66.7% (2/3) skip
	// ratio, matching TestPIPE042_CheckSkipAuditRecordsHeldWithTheFullBreakdown
	// WhenItCan's own fixture shape.
	for _, seed := range []struct {
		stage pipeline.Number
		state pipeline.State
	}{
		{pipeline.StageInstructions, pipeline.StateSatisfied},
		{pipeline.StageAtomOptimization, pipeline.StateSkipped},
		{pipeline.StageHumanAcceptance, pipeline.StateNotImplemented},
	} {
		if _, err := repositories.RecordPipelineStageResult(context.Background(), storage.RecordPipelineStage{
			TaskID: taskID, RunID: &runID, Attempt: 1, Stage: seed.stage, State: seed.state,
			DetailRedacted: "pipe055 run summary fixture",
		}); err != nil {
			t.Fatalf("seed pipeline stage %d: %v", seed.stage, err)
		}
	}

	if err := repositories.RecordReuseRegrets(context.Background(), storage.RecordReuseRegrets{
		ProjectID: projectID, TaskID: taskID, RunID: runID,
		Regrets: map[string]storage.ReuseRegretClassification{
			"GenuinelyNovelWork":            storage.ReuseRegretRegistryGap,
			"RebuildsTheRegisteredContract": storage.ReuseRegretRecallMiss,
		},
	}); err != nil {
		t.Fatalf("seed reuse regrets: %v", err)
	}

	summary, err := BuildRunRegretSkipSummary(
		context.Background(), repositories, taskID, runID, 1, pipeline.ProfileDefault)
	if err != nil {
		t.Fatalf("build run regret/skip summary: %v", err)
	}
	if summary.TotalStages != 3 {
		t.Fatalf("TotalStages = %d, want 3", summary.TotalStages)
	}
	if summary.Skipped != 1 || summary.NotImplemented != 1 {
		t.Fatalf("Skipped=%d NotImplemented=%d, want 1 and 1", summary.Skipped, summary.NotImplemented)
	}
	wantRatio := 2.0 / 3.0
	if diff := summary.SkipRatio - wantRatio; diff > 1e-9 || diff < -1e-9 {
		t.Fatalf("SkipRatio = %v, want %v", summary.SkipRatio, wantRatio)
	}
	if summary.RegretCount != 2 {
		t.Fatalf("RegretCount = %d, want 2", summary.RegretCount)
	}
	if summary.RecallMisses != 1 || summary.RegistryGaps != 1 {
		t.Fatalf("RecallMisses=%d RegistryGaps=%d, want 1 and 1", summary.RecallMisses, summary.RegistryGaps)
	}

	// Both figures appear TOGETHER in the one rendered line -- the run
	// summary the ticket asks for, not two separate reports a reader must
	// correlate by hand.
	detail := summary.Detail()
	if !containsSubstring(detail, "66%") && !containsSubstring(detail, "67%") {
		t.Errorf("detail %q does not state the skip ratio", detail)
	}
	if !containsSubstring(detail, "regret count is 2") {
		t.Errorf("detail %q does not state the regret count", detail)
	}
}

// TestPIPE055_ChangedContractHashClassifiesAsRegistryGapNotRecallMiss covers
// the ambiguous case the ticket names explicitly: a deposit exists in the
// registry under the SAME declared function name, but under a CHANGED
// contract (a different parameter list, hence a different contract hash).
//
// The decision: this classifies as registry-gap, not recall-miss.
// classifyReuseRegret's registry lookup is keyed by CONTRACT HASH
// (recallkey.ComputeContractHash), never by name -- loadRegisteredContractIndex's
// own doc comment states the index is "indexed by contract hash". A
// same-named registry entry whose contract no longer matches is therefore
// simply absent under the CURRENT contract's hash: nothing usable for THIS
// exact contract was ever deposited anywhere recall could have looked, which
// is exactly what registry-gap means. Conflating it with recall-miss would
// wrongly point the repair at recall's own search surface instead of at
// capture -- the registry was never asked to admit this exact contract in
// the first place, so widening the search would find nothing there either.
func TestPIPE055_ChangedContractHashClassifiesAsRegistryGapNotRecallMiss(t *testing.T) {
	execution, seedScope := recallFixture(t)
	execution.redactor = registrationTestRedactionPipeline(t)
	seedScope.revision = "pipe055-ambiguous-seed-revision"

	seedWorktree := recallWorktree(t, atomRegistrationFixtureSource)
	seedUnitVerificationProvenBy(t, execution, seedScope, "ReserveFundsForCheckout")
	seedOutcome, _ := execution.recallKnownAtoms(context.Background(), seedScope, seedWorktree)
	if !seedOutcome.Held {
		t.Fatalf("seed recall did not hold: %s", seedOutcome.Detail)
	}
	if registered, _ := seedOutcome.Evidence["atoms_registered"].(int); registered != 1 {
		t.Fatalf("expected the seed run to register one atom, got %v (full evidence: %#v)", seedOutcome.Evidence["atoms_registered"], seedOutcome.Evidence)
	}

	secondScope := seedScope
	newTaskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	secondScope.taskID = newTaskID

	// Same declared name, same schema-v1 documentation shape, but a
	// genuinely different contract: an added `currency string` parameter.
	// This is deliberately NOT the same fixture used to seed the registry,
	// so its contract hash differs from what the registry admitted.
	changedContractSource := `package reserve

// ReserveFundsForCheckout reserves an amount against an account without
// capturing it.
//
//codeflux:atom
// Codeflux atom documentation (schema v1):
//   Purpose:
//     Hold a requested amount in a specific currency against an account
//     balance so it cannot be spent by a second concurrent operation before
//     capture.
//   Use when:
//     A caller needs a short-lived, currency-aware hold before payment
//     capture completes.
//   Do not use when:
//     The caller wants a permanent balance decrement; capture the hold
//     instead once the amount is actually charged.
//   Semantics:
//     Reserves the requested amount, in the given currency, atomically and
//     returns a reservation identity; an uncaptured reservation expires
//     after its configured lifetime.
//   Inputs:
//     - Amount is the requested hold amount in the account's minor unit; it
//       must be a positive integer.
//     - Currency is the ISO 4217 code the hold is denominated in.
//   Outputs:
//     - The reservation identity, required by the matching capture or
//       release call.
//   Preconditions:
//     - The account must exist and hold sufficient available balance in the
//       requested currency.
//   Postconditions:
//     - On success, the reserved amount is subtracted from the available
//       balance until released, captured, or expired.
//   Effects:
//     - None: pure atom for this fixture's purposes.
//   Failure semantics:
//     - Insufficient balance is a safe, retryable outcome.
//   Determinism:
//     Deterministic given the same account state; the generated
//     reservation identity is not deterministic across retries.
//   Idempotency and retry:
//     Logical identity is the account, amount, and currency triple; a retry
//     with the same triple returns the existing hold for its configured
//     key lifetime.
//   Reconciliation and compensation:
//     An expired, uncaptured hold is released automatically; no manual
//     compensation step exists for this atom.
//   Security and privacy:
//     The account identity is a capability-scoped reference and is never
//     logged alongside balance details.
//   Dependencies and bindings:
//     None: this fixture depends on nothing external.
//   Complexity and limits:
//     Bounded to one hold per call; no loop, no recursion.
//   Examples:
//     - Reserving 500 minor units in USD against an account with sufficient
//       balance is the representative use.
//     - Reserving zero is a non-example; the caller must request at least
//       one minor unit.
//   Verification:
//     Covered by a real-storage integration test asserting exactly one
//     hold row per account under concurrent reservation attempts.
//   Retrieval concepts:
//     Funds hold, balance reservation, checkout lock, currency.
func ReserveFundsForCheckout(amount int, currency string) (string, error) {
	return "reservation", nil
}
`
	worktree := recallWorktree(t, changedContractSource)

	outcome, _ := execution.recallKnownAtoms(context.Background(), secondScope, worktree)
	if !outcome.Held {
		t.Fatalf("recall did not hold: %s", outcome.Detail)
	}
	decisions, ok := outcome.Evidence["decisions"].(map[string]recallDecision)
	if !ok || decisions["ReserveFundsForCheckout"].Decision != "write" {
		t.Fatalf("expected a write decision for the changed contract (the registry's OLD "+
			"contract must not be treated as a match), got %+v", decisions["ReserveFundsForCheckout"])
	}

	regrets, ok := outcome.Evidence["reuse_regrets"].(map[string]string)
	if !ok {
		t.Fatalf("evidence carries no reuse_regrets map: %v", outcome.Evidence)
	}
	classification, present := regrets["ReserveFundsForCheckout"]
	if !present {
		t.Fatalf("ReserveFundsForCheckout carries no regret classification: %v", regrets)
	}
	if classification != "registry-gap" {
		t.Fatalf("ReserveFundsForCheckout classified %q, want registry-gap "+
			"(a same-named but differently-contracted registry entry is not a match)", classification)
	}
	if classification == "recall-miss" {
		t.Fatal("a changed-contract same-named registry entry must never read as recall-miss")
	}
}

// mustInsertBareRun writes the one runs row a per-run fixture needs, through
// the repositories' own database handle. Raw SQL on purpose and per
// precedent: the exported path to a run is the full preflight chain, and a
// summary test re-running that chain would be testing preflight, not the
// summary.
func mustInsertBareRun(
	t *testing.T,
	repositories *storage.Repositories,
	taskID domain.TaskID,
	runID domain.RunID,
) {
	t.Helper()
	handle, err := sql.Open("sqlite", "file:"+repositories.DatabasePath()+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer handle.Close()
	if _, err := handle.ExecContext(context.Background(),
		`INSERT INTO runs (
			id, task_id, state, attempt, task_revision, idempotency_key,
			created_at_unix_micros, updated_at_unix_micros, revision
		) VALUES (?, ?, 'running', 1, 1, ?, 1, 1, 0)`,
		runID, taskID, "pipe055-run-"+runID.String()); err != nil {
		t.Fatal(err)
	}
}
