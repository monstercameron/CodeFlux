package coordinator

import (
	"context"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// TestLAD005_LadderReadsTheFinishingAttempt reproduces the live rung-2 gap:
// attempt one contains only early rows while the attempt that finished carries
// the verdicts the ladder exists to judge.
func TestLAD005_LadderReadsTheFinishingAttempt(t *testing.T) {
	repositories := pipelineAttemptRepositories(t)
	taskID, _ := pipelineAttemptScope(t, repositories)

	recordAttemptStage(t, repositories, taskID, 1, "incomplete first attempt")
	if _, err := repositories.RecordPipelineStageResult(t.Context(),
		storage.RecordPipelineStage{
			TaskID: taskID, Attempt: 2, Stage: pipeline.StageAdversarial,
			State: pipeline.StateFailed, DetailRedacted: "final failure",
		}); err != nil {
		t.Fatal(err)
	}

	attempt, records, err := ladderFinishingStages(
		context.Background(), repositories, taskID)
	if err != nil {
		t.Fatal(err)
	}
	if attempt != 2 {
		t.Fatalf("ladder read attempt %d, want finishing attempt 2", attempt)
	}
	if len(records) != 1 || records[0].Stage != pipeline.StageAdversarial ||
		records[0].State != pipeline.StateFailed {
		t.Fatalf("ladder did not expose the final failed verdict: %+v", records)
	}
}

// TestLAD005_ReuseReadsTheFinishingAttempt proves noteReuse cannot silently
// miss recall merely because a run needed more than one implementation attempt.
func TestLAD005_ReuseReadsTheFinishingAttempt(t *testing.T) {
	repositories := pipelineAttemptRepositories(t)
	taskID, _ := pipelineAttemptScope(t, repositories)

	recordAttemptStage(t, repositories, taskID, 1, "incomplete first attempt")
	if _, err := repositories.RecordPipelineStageResult(t.Context(),
		storage.RecordPipelineStage{
			TaskID: taskID, Attempt: 2, Stage: pipeline.StageRecall,
			State: pipeline.StateSatisfied,
			Evidence: map[string]any{
				"artifacts_searched": 2,
				"functions_needed":   1,
				"already_in_project": []string{"existing.Sum"},
			},
		}); err != nil {
		t.Fatal(err)
	}

	run := &ladder{}
	run.noteReuse(t, engineFixture{repositories: repositories}, taskID)
	if run.searched != 2 || run.offered != 1 || len(run.names) != 1 ||
		run.names[0] != "existing.Sum" {
		t.Fatalf("reuse ignored finishing-attempt evidence: %+v", run)
	}
}
