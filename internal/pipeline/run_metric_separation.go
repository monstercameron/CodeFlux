package pipeline

import "fmt"

// R38-METRIC-001. A run report has historically had one place to put "an
// event happened during this run", and seven structurally different events
// have been sharing it: a new candidate revision being proposed, a physical
// call reaching a provider, a value the compiler derived deterministically
// with no provider involved, a verifier taking a snapshot of tree state, a
// repair cycle running, a rollback undoing one, and a recovery transition
// moving a run out of an interrupted state. Conflating them under one count
// makes "how much did this run cost" and "how much did this run actually
// attempt" indistinguishable -- a run that derived forty values
// deterministically and called a provider once reads identically to a run
// that called a provider forty-one times, if both only ever increment one
// counter.
//
// MetricCounters keeps the seven separate. Composition notes, because none
// of the seven is invented from nothing:
//
//   - ProviderCalls counts PHYSICAL provider calls, the same granularity
//     providers/accounting.go's AttemptAccountingSummary.AttemptCount uses
//     for physical retries. It is deliberately not a count of logical
//     requests or terminal settlements -- R39-ECON-001 already owns "one
//     logical request, every physical retry, one terminal settlement" as
//     the durable accounting model, and this counter does not redefine or
//     duplicate it. Many physical calls counted here can settle under one
//     logical request there; this field answers "how many times did a
//     provider actually run", not "how much is owed for it".
//   - RepairCycles, together with MeasureRepairCycle below, composes with
//     the rung/tier recording in storage/pipe084_rung_ladder_progression_
//     repository.go and storage/pipe090_unit_tier_outcome_repository.go: a
//     rung escalation or a tier outcome may span several repair cycles, and
//     this counter is the finer-grained tally underneath those durable
//     records, not a replacement for them.
//
// The zero value is a valid, empty ledger.
type MetricCounters struct {
	CandidateRevisions       int
	ProviderCalls            int
	DeterministicDerivations int
	VerifierSnapshots        int
	RepairCycles             int
	Rollbacks                int
	RecoveryTransitions      int
}

// RecordCandidateRevision records one new candidate revision being
// proposed.
func (counters *MetricCounters) RecordCandidateRevision() { counters.CandidateRevisions++ }

// RecordProviderCall records one physical call reaching a provider. See
// this file's package doc comment for why this is physical-attempt
// granularity, not logical-request or settlement granularity.
func (counters *MetricCounters) RecordProviderCall() { counters.ProviderCalls++ }

// RecordDeterministicDerivation records one value a pure, registered rule
// computed from an explicit frontier with no provider call -- the
// R38-PROV-002 category this counter is named for.
func (counters *MetricCounters) RecordDeterministicDerivation() { counters.DeterministicDerivations++ }

// RecordVerifierSnapshot records one verifier evaluation captured against a
// tree's exact within-run identity, whether it ran fresh or was reused from
// R39-CACHE-002's stage-evaluation store.
func (counters *MetricCounters) RecordVerifierSnapshot() { counters.VerifierSnapshots++ }

// RecordRepairCycle records one repair cycle running. Pair with
// MeasureRepairCycle when the cycle's before/after scores and frontier
// counts are available, so the cycle is measured as well as counted.
func (counters *MetricCounters) RecordRepairCycle() { counters.RepairCycles++ }

// RecordRollback records one rollback undoing a prior write or candidate.
func (counters *MetricCounters) RecordRollback() { counters.Rollbacks++ }

// RecordRecoveryTransition records one transition moving a run out of an
// interrupted, paused, or recovery-required lifecycle state.
func (counters *MetricCounters) RecordRecoveryTransition() { counters.RecoveryTransitions++ }

// Total sums all seven categories. It exists for a single "how much
// happened" display figure and is documented as exactly that: a raw count
// of heterogeneous events, not a cost, not an attempt count, and not
// comparable across runs with different ladders or repair budgets.
func (counters MetricCounters) Total() int {
	return counters.CandidateRevisions + counters.ProviderCalls + counters.DeterministicDerivations +
		counters.VerifierSnapshots + counters.RepairCycles + counters.Rollbacks + counters.RecoveryTransitions
}

// WorkerOutcome is what happened to the worker process or agent loop
// executing a run step: whether it ran to completion at all, independent of
// whether what it produced was any good. See ArtifactOutcome for the
// separate question, and RunOutcomeSeparation for why the two are kept as
// one validated pair rather than two independent fields a caller could set
// inconsistently.
type WorkerOutcome string

const (
	// WorkerCompleted means the worker ran to completion and returned
	// control normally. This is the only WorkerOutcome under which an
	// ArtifactOutcome other than ArtifactUnproduced is meaningful: a worker
	// that did not complete produced nothing for a verifier to judge.
	WorkerCompleted WorkerOutcome = "worker-completed"
	// WorkerCrashed means the worker process or agent loop terminated
	// abnormally (a panic, a killed subprocess, an unhandled exception at
	// the provider boundary).
	WorkerCrashed WorkerOutcome = "worker-crashed"
	// WorkerTimedOut means the worker was still running when its budget
	// (HostileTimeoutSeconds, SuiteBudgetSeconds, or an equivalent bound)
	// expired and it was stopped.
	WorkerTimedOut WorkerOutcome = "worker-timed-out"
	// WorkerCancelled means the worker was stopped deliberately -- a user
	// cancellation, a budget refusal, or a supervising process shutting the
	// run down -- rather than failing on its own.
	WorkerCancelled WorkerOutcome = "worker-cancelled"
)

var workerOutcomes = []WorkerOutcome{WorkerCompleted, WorkerCrashed, WorkerTimedOut, WorkerCancelled}

// Valid reports whether outcome is one of the four recognized worker
// outcomes.
func (outcome WorkerOutcome) Valid() bool {
	for _, candidate := range workerOutcomes {
		if candidate == outcome {
			return true
		}
	}
	return false
}

// ArtifactOutcome is what happened to the artifact (code, plan, or other
// produced content) a completed worker handed to the run, independent of
// whether the worker itself ran cleanly. See WorkerOutcome above.
type ArtifactOutcome string

const (
	// ArtifactAccepted means a produced artifact passed the gates that
	// govern its kind (hard gates, verification, or an explicit human
	// acceptance, depending on what stage this outcome is reported for).
	ArtifactAccepted ArtifactOutcome = "artifact-accepted"
	// ArtifactRejected means a produced artifact was judged and failed --
	// a hard gate, a verifier, or an explicit human rejection.
	ArtifactRejected ArtifactOutcome = "artifact-rejected"
	// ArtifactUnproduced means no artifact reached judgment at all. This is
	// the only ArtifactOutcome consistent with a WorkerOutcome other than
	// WorkerCompleted -- see RunOutcomeSeparation.Validate.
	ArtifactUnproduced ArtifactOutcome = "artifact-unproduced"
)

var artifactOutcomes = []ArtifactOutcome{ArtifactAccepted, ArtifactRejected, ArtifactUnproduced}

// Valid reports whether outcome is one of the three recognized artifact
// outcomes.
func (outcome ArtifactOutcome) Valid() bool {
	for _, candidate := range artifactOutcomes {
		if candidate == outcome {
			return true
		}
	}
	return false
}

// RunOutcomeSeparation pairs a WorkerOutcome and an ArtifactOutcome for one
// run step, and is the R38-METRIC-001 answer to "report worker outcome
// separately from artifact outcome": the two fields are separate types with
// separate value sets rather than one combined status, so "the worker
// crashed" and "the artifact was rejected" can never be collapsed into the
// same reported value the way a single enum would force -- a rejected
// artifact says the work ran and was judged wanting; a crashed worker says
// no judgment happened at all, and treating those the same throws away
// exactly the distinction a reader needs to tell "the model produced a bad
// answer" from "the run infrastructure fell over".
type RunOutcomeSeparation struct {
	Worker   WorkerOutcome
	Artifact ArtifactOutcome
}

// Validate enforces the one structural rule the pairing must never violate:
// an artifact outcome other than ArtifactUnproduced requires WorkerCompleted,
// because a worker that crashed, timed out, or was cancelled produced
// nothing for a verifier to accept or reject. This is the discriminating
// check a caller cannot route around by only ever setting one field.
func (separation RunOutcomeSeparation) Validate() error {
	if !separation.Worker.Valid() {
		return fmt.Errorf("%q is not a recognized worker outcome", separation.Worker)
	}
	if !separation.Artifact.Valid() {
		return fmt.Errorf("%q is not a recognized artifact outcome", separation.Artifact)
	}
	if separation.Worker != WorkerCompleted && separation.Artifact != ArtifactUnproduced {
		return fmt.Errorf(
			"worker outcome %q cannot pair with artifact outcome %q: a worker that did not complete produced no artifact to judge",
			separation.Worker, separation.Artifact)
	}
	return nil
}

// FrontierReduction is how much a repair or verification cycle changed the
// count of open (unresolved) obligations, acceptance cases, or other
// frontier items.
type FrontierReduction struct {
	OpenBefore int
	OpenAfter  int
	// Reduced is OpenBefore-OpenAfter. Positive means the frontier shrank;
	// negative means it grew (a repair can reopen obligations, and that is
	// a real, reportable outcome rather than one this type refuses to
	// represent).
	Reduced int
	// RatioReduced is Reduced/OpenBefore, or 0 when OpenBefore is 0 --
	// there was nothing open to reduce, so a divide-by-zero ratio is
	// reported as no reduction rather than refused or left as NaN, which
	// would poison any aggregate a caller sums this into.
	RatioReduced float64
}

// ComputeFrontierReduction measures one cycle's effect on the open-item
// count.
func ComputeFrontierReduction(openBefore, openAfter int) (FrontierReduction, error) {
	if openBefore < 0 || openAfter < 0 {
		return FrontierReduction{}, fmt.Errorf(
			"frontier counts must not be negative: before=%d after=%d", openBefore, openAfter)
	}
	reduction := FrontierReduction{OpenBefore: openBefore, OpenAfter: openAfter, Reduced: openBefore - openAfter}
	if openBefore > 0 {
		reduction.RatioReduced = float64(reduction.Reduced) / float64(openBefore)
	}
	return reduction, nil
}

// ComputeRepairRegret is how much worse a repair cycle's resulting score is
// than the best score already established before that cycle ran, bounded to
// never go below zero: a repair that matches or improves on the prior best
// has no regret, and "how much better" is a different question (frontier
// reduction, or the score itself) than "how much was lost by running this
// repair cycle at all". Scores are percentages in [0, 100], matching
// MutationScore.Percent's own range in internal/planning.
func ComputeRepairRegret(bestScoreBeforeRepair, scoreAfterRepair float64) (float64, error) {
	if bestScoreBeforeRepair < 0 || bestScoreBeforeRepair > 100 ||
		scoreAfterRepair < 0 || scoreAfterRepair > 100 {
		return 0, fmt.Errorf(
			"repair regret scores must be within [0, 100]: before=%v after=%v",
			bestScoreBeforeRepair, scoreAfterRepair)
	}
	regret := bestScoreBeforeRepair - scoreAfterRepair
	if regret < 0 {
		regret = 0
	}
	return regret, nil
}

// RepairCycleMeasurement is one repair cycle's regret and frontier
// reduction together, so a caller measuring a cycle records both in one
// call rather than risking one without the other.
type RepairCycleMeasurement struct {
	Regret   float64
	Frontier FrontierReduction
}

// MeasureRepairCycle computes a repair cycle's RepairCycleMeasurement from
// its before/after scores and open-item counts.
func MeasureRepairCycle(
	bestScoreBeforeRepair, scoreAfterRepair float64,
	openBefore, openAfter int,
) (RepairCycleMeasurement, error) {
	regret, err := ComputeRepairRegret(bestScoreBeforeRepair, scoreAfterRepair)
	if err != nil {
		return RepairCycleMeasurement{}, err
	}
	frontier, err := ComputeFrontierReduction(openBefore, openAfter)
	if err != nil {
		return RepairCycleMeasurement{}, err
	}
	return RepairCycleMeasurement{Regret: regret, Frontier: frontier}, nil
}
