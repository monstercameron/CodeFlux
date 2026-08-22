package coordinator

import (
	"context"
	"slices"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

// fakeRepairMetricsRepository is a canned repairMetricsRepository -- the
// same "fake a narrow storage interface" pattern
// transactional_repair_staging_test.go's capturedRepairStagingStore already
// uses. The real SQL aggregates this data would come from
// (ClosedFindingRecurrenceCountsForProject,
// RepairEpochBenchmarkCountsForProject) are proven against real SQLite in
// internal/storage; what these tests prove is that
// assembleRepairEpochMeasurements/buildRepairEpochBenchmark thread canned,
// known values into the right repairEpochMeasurements fields without
// fabricating the ones they were never given.
type fakeRepairMetricsRepository struct {
	recurrence storage.ClosedFindingRecurrenceCounts
	counts     storage.RepairEpochBenchmarkCounts
	err        error
}

func (fake fakeRepairMetricsRepository) ClosedFindingRecurrenceCountsForProject(context.Context, domain.ProjectID) (storage.ClosedFindingRecurrenceCounts, error) {
	if fake.err != nil {
		return storage.ClosedFindingRecurrenceCounts{}, fake.err
	}
	return fake.recurrence, nil
}

func (fake fakeRepairMetricsRepository) RepairEpochBenchmarkCountsForProject(context.Context, domain.ProjectID) (storage.RepairEpochBenchmarkCounts, error) {
	if fake.err != nil {
		return storage.RepairEpochBenchmarkCounts{}, fake.err
	}
	return fake.counts, nil
}

func testRepairMetricsProjectID(t *testing.T) domain.ProjectID {
	t.Helper()
	id, err := domain.ParseProjectID("prj_018f0c12-3456-7abc-8def-0123456789ab")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// TestPIPE145ajAssembleRepairEpochMeasurementsFeedsRealCountsNotZeroDefaults
// is the discrimination proof at the coordinator layer: a metric this
// function was given a nonzero real count for must project as that real
// value, never as the Go zero value a forgetful caller would produce.
func TestPIPE145ajAssembleRepairEpochMeasurementsFeedsRealCountsNotZeroDefaults(t *testing.T) {
	fake := fakeRepairMetricsRepository{
		recurrence: storage.ClosedFindingRecurrenceCounts{ClosedFindings: 4, RecurringClosedFindings: 1},
		counts: storage.RepairEpochBenchmarkCounts{
			Patches: 6, AcceptedPatches: 3, AdversarialReviews: 2, PatchRetries: 1, AcceptedFrontiers: 1, FrontierRevisions: 2,
		},
	}
	measurements, err := assembleRepairEpochMeasurements(t.Context(), fake, testRepairMetricsProjectID(t))
	if err != nil {
		t.Fatal(err)
	}
	if measurements.ClosedFindings != 4 || measurements.RecurringClosedFindings != 1 {
		t.Fatalf("closed finding recurrence not threaded: %+v", measurements)
	}
	if measurements.Patches != 6 || measurements.AdversarialReviews != 2 {
		t.Fatalf("patches/reviews not threaded: %+v", measurements)
	}
	if measurements.PatchRetries != 1 || measurements.AcceptedFrontiers != 1 || measurements.FrontierRevisions != 2 {
		t.Fatalf("retries/frontiers not threaded: %+v", measurements)
	}
	// UndeclaredWritesAccepted and FailedGOODPromotions have no honest
	// source (repairMetricsWithoutDataSource) and must stay nil, never a
	// fabricated 0, regardless of what real activity the fake reports.
	if measurements.UndeclaredWritesAccepted != nil || measurements.FailedGOODPromotions != nil {
		t.Fatalf("sourceless correctness metrics were fabricated: %+v", measurements)
	}

	metrics := projectRepairMetrics(measurements)
	metric := func(name string) repairMetric {
		index := slices.IndexFunc(metrics, func(candidate repairMetric) bool { return candidate.Name == name })
		if index < 0 {
			t.Fatalf("metric %q missing", name)
		}
		return metrics[index]
	}
	if got := metric("closed_finding_recurrence"); !got.Value.Known || got.Value.Value != 0.25 {
		t.Fatalf("closed_finding_recurrence = %+v, want known 0.25", got.Value)
	}
	if got := metric("patches_per_adversarial_review"); !got.Value.Known || got.Value.Value != 3 {
		t.Fatalf("patches_per_adversarial_review = %+v, want known 3", got.Value)
	}
	if got := metric("undeclared_write_acceptance"); got.Value.Known {
		t.Fatalf("undeclared_write_acceptance reported known with no data source: %+v", got.Value)
	}
}

// TestPIPE145ajAssembleRepairEpochMeasurementsFreshProjectIsAllZeroNotFabricated
// proves the flip side: when the real query genuinely found nothing (a
// fresh project), the projection reports real, measured zeros for the
// metrics it can source, distinguishing that from the metrics it never
// could.
func TestPIPE145ajAssembleRepairEpochMeasurementsFreshProjectIsAllZeroNotFabricated(t *testing.T) {
	measurements, err := assembleRepairEpochMeasurements(t.Context(), fakeRepairMetricsRepository{}, testRepairMetricsProjectID(t))
	if err != nil {
		t.Fatal(err)
	}
	metrics := projectRepairMetrics(measurements)
	index := slices.IndexFunc(metrics, func(candidate repairMetric) bool { return candidate.Name == "closed_finding_recurrence" })
	// 0 closed findings makes the ratio's own denominator 0, which is
	// unknown by repairRatio's own rule -- distinct from "measured, 0
	// patches" below.
	if metrics[index].Value.Known {
		t.Fatalf("closed_finding_recurrence known with a zero denominator: %+v", metrics[index].Value)
	}
	index = slices.IndexFunc(metrics, func(candidate repairMetric) bool { return candidate.Name == "whole_artifact_repair_generations" })
	if !metrics[index].Value.Known || metrics[index].Value.Value != 0 {
		t.Fatalf("whole_artifact_repair_generations = %+v, want known 0 (schema-forbidden, not omitted)", metrics[index].Value)
	}
}

// TestPIPE145ajBuildRepairEpochBenchmarkReportsTheGateBlockedNotFaked is the
// GATE half of this ticket: PIPE-145aj's Verify clause wants a recorded
// measurement from a real run, and this schema cannot yet source two of the
// four correctness-floor metrics (undeclared_write_acceptance,
// failed_good_promotions). buildRepairEpochBenchmark must report that
// honestly -- CorrectnessError non-nil naming one of them -- rather than
// passing the gate on fabricated zeros.
func TestPIPE145ajBuildRepairEpochBenchmarkReportsTheGateBlockedNotFaked(t *testing.T) {
	fake := fakeRepairMetricsRepository{
		recurrence: storage.ClosedFindingRecurrenceCounts{ClosedFindings: 2, RecurringClosedFindings: 0},
		counts:     storage.RepairEpochBenchmarkCounts{Patches: 1, AdversarialReviews: 1},
	}
	benchmark, err := buildRepairEpochBenchmark(t.Context(), fake, testRepairMetricsProjectID(t))
	if err != nil {
		t.Fatal(err)
	}
	if benchmark.CorrectnessError == nil {
		t.Fatal("correctness gate passed despite two unsourced correctness metrics")
	}
	if !strings.Contains(benchmark.CorrectnessError.Error(), "is unknown") {
		t.Fatalf("gate failure was not reported as unknown: %v", benchmark.CorrectnessError)
	}
	for _, name := range []string{"undeclared_write_acceptance", "failed_good_promotions"} {
		if _, named := benchmark.MeasurementsWithoutDataSource[name]; !named {
			t.Fatalf("%s missing from MeasurementsWithoutDataSource", name)
		}
	}
	if len(benchmark.Metrics) == 0 {
		t.Fatal("benchmark produced no metrics at all")
	}
}

// TestPIPE145ajAssembleRepairEpochMeasurementsPropagatesStorageError proves
// a storage failure surfaces rather than silently producing an empty,
// zero-looking benchmark.
func TestPIPE145ajAssembleRepairEpochMeasurementsPropagatesStorageError(t *testing.T) {
	fake := fakeRepairMetricsRepository{err: context.DeadlineExceeded}
	if _, err := assembleRepairEpochMeasurements(t.Context(), fake, testRepairMetricsProjectID(t)); err == nil {
		t.Fatal("storage error swallowed")
	}
	if _, err := buildRepairEpochBenchmark(t.Context(), fake, testRepairMetricsProjectID(t)); err == nil {
		t.Fatal("storage error swallowed by buildRepairEpochBenchmark")
	}
}
