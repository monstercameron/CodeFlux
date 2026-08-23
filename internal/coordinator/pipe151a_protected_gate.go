package coordinator

import (
	"context"
	"fmt"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// Protected gating (PIPE-151a, from the operator's rung-151 audit).
//
// The rung-151 run was risk=protected, its protected stages (42 and above:
// threat model, concurrency model and verification, security verification,
// independent review, and their kin) were almost entirely NOT-IMPLEMENTED —
// and nothing stood between that state and automatic acceptance. A protected
// task must be structurally unable to hand itself over while the assurance
// its own risk class demands does not exist.
//
// The strict path therefore blocks acceptance and delivery outright when a
// protected task's protected profile is unestablished. Essential-only
// refinement — the operator's harness-finetuning mode — may still proceed,
// but the acceptance decision carries a named annotation stating exactly
// which protected assurance is missing: demotion to visibility, never to
// silence, the same rule the quality stages follow.

// protectedProfileFloor is the first protected-profile stage number. Stages
// at or above it are the appended protected assurance stages the audit
// names as 42-65.
const protectedProfileFloor = pipeline.StageDifficultyRating

// protectedProfileGap reports how many protected-profile stages are
// unestablished for this attempt, and a bounded, named summary. A stage is
// established only by a satisfied record or an authorized profile skip; a
// blocked, failed, not-implemented, or absent row is a gap — absence of
// evidence is the gap the audit found, not evidence of absence.
func (execution *AgentExecution) protectedProfileGap(
	ctx context.Context,
	taskID domain.TaskID,
	attempt uint64,
) (int, string) {
	recorded, err := execution.repositories.ListPipelineStages(ctx, taskID, attempt)
	if err != nil {
		return len(protectedProfileStages()),
			"the protected stage record could not be read: " + err.Error()
	}
	states := map[pipeline.Number]storage.PipelineStageRecord{}
	for _, record := range recorded {
		states[record.Stage] = record
	}
	var missing []string
	for _, stage := range protectedProfileStages() {
		record, present := states[stage.Number]
		if present && record.State == pipeline.StateSatisfied {
			continue
		}
		if present && record.State == pipeline.StateSkipped &&
			authorizedProfileSkip(record) {
			continue
		}
		missing = append(missing, stage.Name)
	}
	if len(missing) == 0 {
		return 0, ""
	}
	shown := missing
	const bound = 6
	if len(shown) > bound {
		shown = append(append([]string{}, shown[:bound]...), "…")
	}
	return len(missing), fmt.Sprintf(
		"%d protected-profile stage(s) are unestablished: %s",
		len(missing), strings.Join(shown, ", "))
}

// protectedProfileStages enumerates the flow's protected-profile stages.
func protectedProfileStages() []pipeline.Stage {
	var stages []pipeline.Stage
	for _, stage := range pipeline.Flow {
		if stage.Number >= protectedProfileFloor {
			stages = append(stages, stage)
		}
	}
	return stages
}
