package coordinator

import (
	"context"
	"errors"
	"fmt"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// RunRegretSkipSummary is PIPE-055's own "report the run's regret count
// beside the skip ratio" requirement made a first-class, testable value.
//
// Before this file, the two figures lived in two separate places a reader
// had to correlate by hand: the skip ratio in StageSkipAudit's own ledger
// row (skip_audit.go, PIPE-042/PIPE-044, not owned by this ticket -- see
// SkipAuditResult), and the regret count in StageRecall's own evidence
// blob (agent_stage_recall.go's classifyReuseRegret/recordReuseRegrets,
// MEM-036/PIPE-054/PIPE-055). This type puts both in one place without
// recomputing or duplicating either: it is a pure combinator over
// SkipAuditResult's own exported fields and storage.ReuseRegretMeasurement,
// both computed elsewhere by their own owners.
type RunRegretSkipSummary struct {
	// SkipRatio, TotalStages, Skipped, and NotImplemented are
	// SkipAuditResult's own headline figures, carried through unchanged.
	SkipRatio      float64
	TotalStages    int
	Skipped        int
	NotImplemented int
	// RegretCount, RecallMisses, and RegistryGaps are this run's own
	// reuse-regret classification counts (storage.ReuseRegretMeasurement,
	// scoped to one run rather than one project -- see
	// storage.MeasureReuseRegretForRun).
	RegretCount  int
	RecallMisses int
	RegistryGaps int
}

// Detail renders both figures on one line, so a reader sees the regret
// count beside the skip ratio rather than having to open two ledger rows
// and correlate them by hand -- the literal thing PIPE-055 asks for.
func (summary RunRegretSkipSummary) Detail() string {
	return fmt.Sprintf(
		"%d of %d stage(s) established nothing (%.0f%% skip ratio); "+
			"this run's reuse regret count is %d (%d recall-miss, %d registry-gap)",
		summary.Skipped+summary.NotImplemented, summary.TotalStages, summary.SkipRatio*100,
		summary.RegretCount, summary.RecallMisses, summary.RegistryGaps)
}

// Evidence renders the summary into the ledger's snake_case evidence
// vocabulary, matching skipAuditEvidence's own key-naming convention
// (skip_audit.go) so a presentation layer reading both blobs sees a
// consistent shape.
func (summary RunRegretSkipSummary) Evidence() map[string]any {
	return map[string]any{
		"skip_ratio":                 summary.SkipRatio,
		"total_stages":               summary.TotalStages,
		"skipped":                    summary.Skipped,
		"not_implemented":            summary.NotImplemented,
		"reuse_regret_count":         summary.RegretCount,
		"reuse_regret_recall_misses": summary.RecallMisses,
		"reuse_regret_registry_gaps": summary.RegistryGaps,
	}
}

// CombineRunRegretSkipSummary is the pure combinator: it decides nothing
// about either input, only carries both into one value. Kept separate from
// BuildRunRegretSkipSummary below so the combination itself is testable
// without a database.
func CombineRunRegretSkipSummary(
	skipAudit SkipAuditResult,
	regret storage.ReuseRegretMeasurement,
) RunRegretSkipSummary {
	return RunRegretSkipSummary{
		SkipRatio: skipAudit.SkipRatio, TotalStages: skipAudit.TotalStages,
		Skipped: skipAudit.Skipped, NotImplemented: skipAudit.NotImplemented,
		RegretCount:  regret.Total(),
		RecallMisses: regret.RecallMisses, RegistryGaps: regret.RegistryGaps,
	}
}

// BuildRunRegretSkipSummary reads real durable data for one run and
// combines it: ComputeSkipAudit (skip_audit.go's own exported, pure
// function -- not modified by this ticket) fed by
// storage.Repositories.ListPipelineStagesForRun, and
// storage.MeasureReuseRegretForRun (this ticket's new per-run rollup,
// memory_reuse_regret_run_query.go). Neither read mutates anything; this is
// a report a caller can build after a run finishes, not a stage the run
// itself must decide.
func BuildRunRegretSkipSummary(
	ctx context.Context,
	repositories *storage.Repositories,
	taskID domain.TaskID,
	runID domain.RunID,
	attempt uint64,
	profile pipeline.RunProfile,
) (RunRegretSkipSummary, error) {
	if repositories == nil {
		return RunRegretSkipSummary{}, errors.New("no repositories attached to build a run regret/skip summary")
	}
	if taskID.IsZero() || runID.IsZero() {
		return RunRegretSkipSummary{}, errors.New("task ID and run ID must not be empty")
	}
	records, err := repositories.ListPipelineStagesForRun(ctx, taskID, runID.String(), attempt)
	if err != nil {
		return RunRegretSkipSummary{}, err
	}
	skipAudit, err := ComputeSkipAudit(records, pipeline.StageSkipAudit, profile)
	if err != nil {
		return RunRegretSkipSummary{}, err
	}
	regret, err := repositories.MeasureReuseRegretForRun(ctx, taskID, runID)
	if err != nil {
		return RunRegretSkipSummary{}, err
	}
	return CombineRunRegretSkipSummary(skipAudit, regret), nil
}
