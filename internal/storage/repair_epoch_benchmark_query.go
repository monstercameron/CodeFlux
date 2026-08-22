package storage

import (
	"context"
	"errors"

	"codeflux.dev/codeflux/internal/domain"
)

// PIPE-145aj ("Record closed-finding recurrence, ... and the other
// repair-epoch measurements"). coordinator.transactional_repair_metrics.go
// already carries the metric vocabulary (repairEpochMeasurements,
// projectRepairMetrics) but nothing feeds it real data.
// ClosedFindingRecurrenceCountsForProject (repair_finding_recurrence_query.go)
// is the ready-made feed for "closed_finding_recurrence". This file is the
// second real feed: every other repair-epoch count this schema can honestly
// answer with a genuine SQL aggregate over retained history, for one
// project, across every epoch -- never a Go-level zero value standing in
// for "not measured".
//
// What this file deliberately does NOT attempt, and why, is recorded beside
// the coordinator wiring that assembles repairEpochMeasurements
// (internal/coordinator/transactional_repair_metrics_wiring.go's
// repairMetricsWithoutDataSource): patch/output tokens and provider cost
// (provider_attempt_accounting, migration 000009, is keyed by task/run, not
// by repair epoch/group/attempt -- no join path back to a specific epoch
// exists), deterministic-check cache hit/miss (no durable counter table),
// group concurrency (fanout is disabled; nothing distinguishes "not
// measured" from "measured, always sequential"), cleared-epoch latency
// (only reachable once an epoch has cleared PromoteRepairEpoch's full
// barrier, which this ticket's scope did not stand up a fixture for), and
// undeclared-write acceptance (repair_patch_proposals stores only content
// hashes of the predicted/scheduled/observed write sets, never the decoded
// path lists a subset-vs-violation comparison would need).
type RepairEpochBenchmarkCounts struct {
	// Patches is every patch proposal recorded against any epoch of this
	// project, regardless of outcome.
	Patches uint64
	// AcceptedPatches is the subset of Patches whose outcome is 'applied'.
	AcceptedPatches uint64
	// AdversarialReviews is every sealed repair_epoch_reviews row -- cleared
	// or blocked -- across the project's epochs.
	AdversarialReviews uint64
	// PatchRetries is every repair_group_attempts row beyond a group's first
	// attempt (attempt > 1), i.e. an attempt that only exists because an
	// earlier one did not produce a promotable result.
	PatchRetries uint64
	// AcceptedFrontiers is every repair_promotions row whose status is
	// 'promoted'.
	AcceptedFrontiers uint64
	// FrontierRevisions is the count of distinct planning-frontier revisions
	// that a repair epoch has been opened against for this project.
	FrontierRevisions uint64
}

// RepairEpochBenchmarkCountsForProject computes RepairEpochBenchmarkCounts
// across every epoch in one project. Like
// ClosedFindingRecurrenceCountsForProject, this is a pure read: a fresh
// project with no repair activity yet gets an honest all-zero result
// because the queries below genuinely found nothing, not because a field
// was left at its Go zero value by a caller that forgot to set it.
func (repositories *Repositories) RepairEpochBenchmarkCountsForProject(
	ctx context.Context,
	projectID domain.ProjectID,
) (RepairEpochBenchmarkCounts, error) {
	if projectID.IsZero() {
		return RepairEpochBenchmarkCounts{}, errors.New("repair epoch benchmark counts: project ID is required")
	}
	var counts RepairEpochBenchmarkCounts
	err := repositories.database.sql.QueryRowContext(ctx, `
		SELECT
		  (SELECT count(*) FROM repair_patch_proposals p JOIN repair_epochs e ON e.id=p.epoch_id WHERE e.project_id=?),
		  (SELECT count(*) FROM repair_patch_proposals p JOIN repair_epochs e ON e.id=p.epoch_id WHERE e.project_id=? AND p.outcome='applied'),
		  (SELECT count(*) FROM repair_epoch_reviews r JOIN repair_epochs e ON e.id=r.epoch_id WHERE e.project_id=?),
		  (SELECT count(*) FROM repair_group_attempts a JOIN repair_groups g ON g.id=a.group_id JOIN repair_epochs e ON e.id=g.epoch_id WHERE e.project_id=? AND a.attempt>1),
		  (SELECT count(*) FROM repair_promotions pr JOIN repair_epochs e ON e.id=pr.epoch_id WHERE e.project_id=? AND pr.status='promoted'),
		  (SELECT count(DISTINCT e.frontier_revision) FROM repair_epochs e WHERE e.project_id=?)`,
		projectID, projectID, projectID, projectID, projectID, projectID,
	).Scan(&counts.Patches, &counts.AcceptedPatches, &counts.AdversarialReviews, &counts.PatchRetries, &counts.AcceptedFrontiers, &counts.FrontierRevisions)
	if err != nil {
		return RepairEpochBenchmarkCounts{}, classify("repair epoch benchmark counts", err)
	}
	return counts, nil
}
