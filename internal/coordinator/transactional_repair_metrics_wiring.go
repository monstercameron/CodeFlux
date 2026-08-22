package coordinator

import (
	"context"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

// PIPE-145aj wiring. transactional_repair_metrics.go already carries the
// metric vocabulary (repairEpochMeasurements, projectRepairMetrics) but
// nothing fed it real data -- projectRepairMetrics had no caller anywhere in
// the tree. This file is that caller: it assembles repairEpochMeasurements
// from retained storage for one project and reports, by name, every
// measurement this schema still cannot honestly source.
//
// repairMetricsRepository is the narrow read surface this file needs from
// *storage.Repositories, named independently rather than accepting the
// concrete type so a metrics-only test can substitute a fixture without
// standing up a full repair-epoch write path (the pattern
// transactional_repair_staging_test.go's capturedRepairStagingStore already
// uses for the same reason). *storage.Repositories satisfies it directly.
type repairMetricsRepository interface {
	ClosedFindingRecurrenceCountsForProject(ctx context.Context, projectID domain.ProjectID) (storage.ClosedFindingRecurrenceCounts, error)
	RepairEpochBenchmarkCountsForProject(ctx context.Context, projectID domain.ProjectID) (storage.RepairEpochBenchmarkCounts, error)
}

// repairMetricsWithoutDataSource names every PIPE-145aj measurement this
// schema cannot honestly derive today, and why, so a reader of a repair
// epoch benchmark never mistakes a metric's absence from the "wired" set
// for a silent zero. Each reason was verified against the actual schema
// (migrations through 000093) and the actual call graph, not assumed:
//
//   - undeclared_write_acceptance: repair_patch_proposals stores only
//     content hashes of the predicted/scheduled/observed write sets, never
//     the decoded path lists a subset-vs-violation comparison needs. Hash
//     equality is the wrong test (a compliant patch's observed writes can
//     be a proper subset of what was scheduled, which differs from it
//     byte-for-byte and would false-positive), so no honest query exists.
//   - failed_good_promotions: repair_group_attempts.failure_classification
//     has a 'good-regression' value that looks like a plausible source, but
//     "an attempt failed on a GOOD regression" and "a promotion failed
//     because of GOOD" are not verified to be the same claim from the
//     schema alone -- reporting a metric under a name it might not actually
//     mean is worse than reporting it unmeasured.
//   - patch_prompt_tokens / patch_output_tokens / provider_cost_per_accepted_frontier:
//     provider_attempt_accounting (migration 000009) is keyed by task/run
//     through provider_logical_requests, not by repair epoch, group, or
//     patch attempt -- no join path back to a specific epoch exists in the
//     current schema.
//   - cached_deterministic_checks: PIPE-145ab's cache records
//     (transactional_repair_cache.go) are content-addressed, but no durable
//     hit/miss counter exists to aggregate into a ratio.
//   - parallel_group_utilization: fanout is disabled (PIPE-145bd's "keep
//     fanout disabled until sequential recovery/promotion E2E passes"), and
//     no table distinguishes "not measured" from "measured, always
//     sequential".
//   - cleared_epoch_latency: only reachable once an epoch has cleared
//     PromoteRepairEpoch's full barrier (every finding closed, gates 7-9
//     passed, a sealed L9 review) -- the query itself would be a trivial
//     AVG over repair_epochs timestamps, but standing up a fixture that
//     legitimately reaches repair_epochs.state='promoted' is out of this
//     ticket's scope.
var repairMetricsWithoutDataSource = map[string]string{
	"undeclared_write_acceptance":         "repair_patch_proposals records only write-set content hashes, not decoded paths; hash (in)equality cannot distinguish a scope violation from a compliant subset",
	"failed_good_promotions":              "repair_group_attempts.failure_classification='good-regression' is a plausible but unverified proxy; reporting a metric under a name it might not mean is worse than reporting it unmeasured",
	"patch_prompt_tokens":                 "provider_attempt_accounting is keyed by task/run (provider_logical_requests), with no join path to a repair epoch, group, or patch attempt",
	"patch_output_tokens":                 "provider_attempt_accounting is keyed by task/run (provider_logical_requests), with no join path to a repair epoch, group, or patch attempt",
	"provider_cost_per_accepted_frontier": "provider_attempt_accounting is keyed by task/run (provider_logical_requests), with no join path to a repair epoch, group, or patch attempt",
	"cached_deterministic_checks":         "PIPE-145ab's cache records are content-addressed but no durable check hit/miss counter exists to aggregate",
	"parallel_group_utilization":          "fanout is disabled (PIPE-145bd); no table distinguishes not-measured from measured-and-always-sequential",
	"cleared_epoch_latency":               "only reachable once an epoch has cleared PromoteRepairEpoch's full barrier; standing up that fixture is out of this ticket's scope",
}

// assembleRepairEpochMeasurements feeds repairEpochMeasurements from real
// retained storage for one project. Every field it sets comes from a real
// SQL aggregate (storage.ClosedFindingRecurrenceCountsForProject,
// storage.RepairEpochBenchmarkCountsForProject); every field it leaves
// unset is either WholeArtifactGenerations (see the inline comment: always
// and only zero by schema construction, not by omission) or one of the
// measurements named in repairMetricsWithoutDataSource, which stays at its
// honest nil/zero-value "unmeasured" default rather than borrowing a
// fabricated 0 from a field this function never touches.
func assembleRepairEpochMeasurements(ctx context.Context, repositories repairMetricsRepository, projectID domain.ProjectID) (repairEpochMeasurements, error) {
	recurrence, err := repositories.ClosedFindingRecurrenceCountsForProject(ctx, projectID)
	if err != nil {
		return repairEpochMeasurements{}, err
	}
	counts, err := repositories.RepairEpochBenchmarkCountsForProject(ctx, projectID)
	if err != nil {
		return repairEpochMeasurements{}, err
	}
	return repairEpochMeasurements{
		ClosedFindings:          recurrence.ClosedFindings,
		RecurringClosedFindings: recurrence.RecurringClosedFindings,
		AcceptedPatches:         counts.AcceptedPatches,
		Patches:                 counts.Patches,
		AdversarialReviews:      counts.AdversarialReviews,
		PatchRetries:            counts.PatchRetries,
		AcceptedFrontiers:       counts.AcceptedFrontiers,
		FrontierRevisions:       counts.FrontierRevisions,
		// WholeArtifactGenerations is honestly always zero: migration
		// 000077's repair_staged_revisions.revision_kind CHECK admits only
		// 'root'/'patch'/'integration', so no code path through this schema
		// can ever record a whole-artifact regeneration inside an epoch.
		// That is a schema-level proof of zero, not a field nobody set --
		// see TestPIPE145ajWholeArtifactRevisionKindIsSchemaForbidden.
		WholeArtifactGenerations: 0,
	}, nil
}

// repairEpochBenchmark is PIPE-145aj's full output for one project: the
// stable metric projection, whether the correctness floor holds, and which
// measurements this run could not source at all (as opposed to sourced and
// legitimately zero).
type repairEpochBenchmark struct {
	Metrics                       []repairMetric
	CorrectnessError              error
	MeasurementsWithoutDataSource map[string]string
}

// buildRepairEpochBenchmark is PIPE-145aj's entry point: assemble real
// measurements, project them through the existing vocabulary, and run the
// existing correctness gate. Nothing in this tree calls it yet --
// AgentExecution.Run (agent_execution.go) is reserved for the single wiring
// packet per the fan-out rules, so wiring a live benchmark run into the
// coordinator's execution path is BLOCKED on that packet, not on this one.
// What this function proves is that once that wiring lands, running it
// against a project with real repair history correctly fails the
// correctness gate today -- CorrectnessError will name
// failed_good_promotions and undeclared_write_acceptance as unknown, because
// this schema genuinely cannot measure them yet, and the gate must refuse to
// pass rather than report a fabricated 0 for either. That refusal is the
// honest state of the BENCH GATE ticket's Verify clause: the plumbing is
// real, and the measurement is correctly reported as blocked rather than
// faked.
func buildRepairEpochBenchmark(ctx context.Context, repositories repairMetricsRepository, projectID domain.ProjectID) (repairEpochBenchmark, error) {
	measurements, err := assembleRepairEpochMeasurements(ctx, repositories, projectID)
	if err != nil {
		return repairEpochBenchmark{}, err
	}
	metrics := projectRepairMetrics(measurements)
	return repairEpochBenchmark{
		Metrics:                       metrics,
		CorrectnessError:              validateRepairCorrectnessMetrics(metrics),
		MeasurementsWithoutDataSource: repairMetricsWithoutDataSource,
	}, nil
}
