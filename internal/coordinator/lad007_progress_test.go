package coordinator

import (
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

func TestLAD007_ProgressSelectsLatestFinishedStage(t *testing.T) {
	now := time.Now()
	recorded := []storage.PipelineStageRecord{
		{Stage: 38, Name: "acceptance-oracle", State: pipeline.StateSatisfied,
			FinishedAt: now.Add(-time.Second)},
		{Stage: 4, Name: "decomposition-coverage", State: pipeline.StateFailed,
			FinishedAt: now},
	}
	latest := latestLadderStage(recorded)
	if latest == nil || latest.Stage != 4 || latest.State != pipeline.StateFailed {
		t.Fatalf("latest stage = %#v", latest)
	}
}

func TestLAD007_ProgressFormatContainsOnlyBoundedOperationalFields(t *testing.T) {
	stage := storage.PipelineStageRecord{
		Stage: 4, Name: "decomposition-coverage", State: pipeline.StateSatisfied,
		DetailRedacted: "must not appear", EvidenceJSON: `{"secret":"must not appear"}`,
	}
	formatted := formatLadderProgress(ladderProgressSnapshot{
		ticket: "rung-3", elapsed: 16 * time.Second,
		taskState: domain.TaskStateRunning, revision: 4,
		attempt: 2, stageCount: 5, latestStage: &stage,
	})
	want := "[ladder progress] ticket=rung-3 elapsed=16s state=running revision=4 " +
		"attempt=2 stages=5 latest=4:decomposition-coverage=satisfied"
	if formatted != want {
		t.Fatalf("progress = %q, want %q", formatted, want)
	}
	if strings.Contains(formatted, "must not appear") {
		t.Fatalf("progress leaked stage detail or evidence: %s", formatted)
	}
}
