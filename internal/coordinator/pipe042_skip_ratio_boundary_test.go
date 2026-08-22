package coordinator

import (
	"context"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// flowRecordsAllInState builds one storage.PipelineStageRecord per stage in
// pipeline.Flow (including the skip-audit stage's own row, exactly as a real
// ledger read would return it), every one carrying the given state.
//
// It is a boundary-test helper rather than a happy-path fixture: driving
// ComputeSkipAudit and checkSkipAudit across the two extremes -- every stage
// established something, and every stage established nothing -- is what
// PIPE-042's headline-figure requirement actually rests on. A ratio formula
// that is only ever exercised in the middle of its range can still be wrong
// at either end without any existing test noticing.
func flowRecordsAllInState(state pipeline.State) []storage.PipelineStageRecord {
	records := make([]storage.PipelineStageRecord, 0, len(pipeline.Flow))
	for _, stage := range pipeline.Flow {
		records = append(records, storage.PipelineStageRecord{
			Stage: stage.Number, Name: stage.Name, State: state,
			DetailRedacted: "boundary fixture",
		})
	}
	return records
}

// TestPIPE042_ZeroSkipsAcrossTheFullFlowReportsZeroRatioNotBlank is the lower
// boundary requirement 3 asks for: a run where every stage established
// something must report the ratio as an explicit 0, not as an empty or
// missing figure that could be misread as "not computed".
//
// Proven to discriminate: a caller that special-cased "no declines" by
// leaving SkipRatio unset, or by returning an empty Detail string when
// Skipped+NotImplemented is zero, would fail the assertions below -- SkipRatio
// must equal exactly 0.0 (not merely be falsy) and Detail must still name the
// "0%" figure a reader would otherwise have to infer from an absence.
func TestPIPE042_ZeroSkipsAcrossTheFullFlowReportsZeroRatioNotBlank(t *testing.T) {
	records := flowRecordsAllInState(pipeline.StateSatisfied)

	result, err := ComputeSkipAudit(records, pipeline.StageSkipAudit, pipeline.ProfileDefault)
	if err != nil {
		t.Fatalf("a fully satisfied ledger must not refuse computation: %v", err)
	}
	wantTotal := len(pipeline.Flow) - 1 // self excluded
	if result.TotalStages != wantTotal {
		t.Fatalf("TotalStages = %d, want %d", result.TotalStages, wantTotal)
	}
	if result.Skipped != 0 || result.NotImplemented != 0 {
		t.Fatalf("Skipped/NotImplemented = %d/%d, want 0/0", result.Skipped, result.NotImplemented)
	}
	if result.SkipRatio != 0.0 {
		t.Fatalf("SkipRatio = %v, want exactly 0.0", result.SkipRatio)
	}
	if len(result.Entries) != 0 {
		t.Fatalf("Entries has %d rows, want 0 for a run that declined nothing", len(result.Entries))
	}

	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatalf("mint a task id: %v", err)
	}
	store := fakeSkipAuditStore{records: records}
	outcome := checkSkipAudit(context.Background(), store, taskID, 1)
	if !outcome.Held {
		t.Fatalf("a computable zero-skip audit must be Held, got %+v", outcome)
	}
	if strings.TrimSpace(outcome.Detail) == "" {
		t.Fatal("a zero-skip run must still report a headline detail, not a blank one")
	}
	if !strings.Contains(outcome.Detail, "0 of ") || !strings.Contains(outcome.Detail, "0% skip ratio") {
		t.Errorf("detail does not name the explicit 0%% headline: %q", outcome.Detail)
	}
	ratio, ok := outcome.Evidence["skip_ratio"].(float64)
	if !ok {
		t.Fatalf("evidence skip_ratio is %T, want float64", outcome.Evidence["skip_ratio"])
	}
	if ratio != 0.0 {
		t.Errorf("evidence skip_ratio = %v, want exactly 0.0", ratio)
	}
	entries, ok := outcome.Evidence["entries"].([]map[string]any)
	if !ok {
		t.Fatalf("entries evidence is %T, want []map[string]any", outcome.Evidence["entries"])
	}
	if len(entries) != 0 {
		t.Errorf("entries evidence carries %d rows, want 0", len(entries))
	}
}

// TestPIPE042_EveryStageSkippedReportsTheFullOneHundredPercentRatio is the
// upper boundary: a run that established nothing anywhere reports a ratio of
// exactly 1.0 (100%), every non-audit stage appears in Entries classified,
// and the audit itself is still Held -- reporting a bad headline is what the
// audit is for; it must not itself read as failed or skipped because the
// news it carries is bad.
func TestPIPE042_EveryStageSkippedReportsTheFullOneHundredPercentRatio(t *testing.T) {
	records := flowRecordsAllInState(pipeline.StateSkipped)

	result, err := ComputeSkipAudit(records, pipeline.StageSkipAudit, pipeline.ProfileDefault)
	if err != nil {
		t.Fatalf("an all-skipped ledger must not refuse computation: %v", err)
	}
	wantTotal := len(pipeline.Flow) - 1
	if result.TotalStages != wantTotal {
		t.Fatalf("TotalStages = %d, want %d", result.TotalStages, wantTotal)
	}
	if result.Skipped != wantTotal {
		t.Fatalf("Skipped = %d, want %d (every non-audit stage)", result.Skipped, wantTotal)
	}
	if result.SkipRatio != 1.0 {
		t.Fatalf("SkipRatio = %v, want exactly 1.0", result.SkipRatio)
	}
	if len(result.Entries) != wantTotal {
		t.Fatalf("Entries has %d rows, want %d (one per declined stage)", len(result.Entries), wantTotal)
	}
	for _, entry := range result.Entries {
		if entry.Classification == "" {
			t.Errorf("stage %d classified with an empty classification", entry.Stage)
		}
	}

	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatalf("mint a task id: %v", err)
	}
	store := fakeSkipAuditStore{records: records}
	outcome := checkSkipAudit(context.Background(), store, taskID, 1)
	if !outcome.Held {
		t.Fatalf("a computable all-skipped audit must still be Held (it reported the ratio honestly), got %+v", outcome)
	}
	if !strings.Contains(outcome.Detail, "100% skip ratio") {
		t.Errorf("detail does not name the full 100%% headline: %q", outcome.Detail)
	}
	ratio, ok := outcome.Evidence["skip_ratio"].(float64)
	if !ok || ratio != 1.0 {
		t.Errorf("evidence skip_ratio = %v (ok=%v), want exactly 1.0", outcome.Evidence["skip_ratio"], ok)
	}
}

// TestPIPE042_EveryStageNotImplementedAlsoReportsTheFullRatio is the same
// upper boundary reached through the other declining state: not-implemented,
// not skipped. The two states are counted identically toward the ratio
// (requirement 3), so this must agree with the all-skipped boundary above
// rather than being a second, silently different code path.
func TestPIPE042_EveryStageNotImplementedAlsoReportsTheFullRatio(t *testing.T) {
	records := flowRecordsAllInState(pipeline.StateNotImplemented)

	result, err := ComputeSkipAudit(records, pipeline.StageSkipAudit, pipeline.ProfileDefault)
	if err != nil {
		t.Fatalf("an all-not-implemented ledger must not refuse computation: %v", err)
	}
	wantTotal := len(pipeline.Flow) - 1
	if result.NotImplemented != wantTotal {
		t.Fatalf("NotImplemented = %d, want %d", result.NotImplemented, wantTotal)
	}
	if result.Skipped != 0 {
		t.Fatalf("Skipped = %d, want 0 (every stage recorded not-implemented, not skipped)", result.Skipped)
	}
	if result.SkipRatio != 1.0 {
		t.Fatalf("SkipRatio = %v, want exactly 1.0", result.SkipRatio)
	}
	if len(result.Entries) != wantTotal {
		t.Fatalf("Entries has %d rows, want %d", len(result.Entries), wantTotal)
	}
}
