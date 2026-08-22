package coordinator

import (
	"slices"
	"strings"
	"testing"
)

func TestRepairMetricProjectionKeepsUnknownDistinctFromZero(t *testing.T) {
	zero := uint64(0)
	metrics := projectRepairMetrics(repairEpochMeasurements{
		UndeclaredWritesAccepted: &zero,
		FailedGOODPromotions:     &zero,
		WholeArtifactGenerations: 0,
	})
	metric := func(name string) repairMetric {
		index := slices.IndexFunc(metrics, func(candidate repairMetric) bool { return candidate.Name == name })
		if index < 0 {
			t.Fatalf("metric %q missing", name)
		}
		return metrics[index]
	}
	if got := metric("patch_prompt_tokens"); got.Value.Known {
		t.Fatalf("unmeasured prompt tokens projected as known: %+v", got)
	}
	if got := metric("undeclared_write_acceptance"); !got.Value.Known || got.Value.Value != 0 {
		t.Fatalf("observed zero was not retained: %+v", got)
	}
	for index := 1; index < len(metrics); index++ {
		if metrics[index-1].Name >= metrics[index].Name {
			t.Fatalf("projection is not stably sorted: %q before %q", metrics[index-1].Name, metrics[index].Name)
		}
	}
}

func TestRepairCorrectnessMetricsGateAtZero(t *testing.T) {
	zero := uint64(0)
	input := repairEpochMeasurements{ClosedFindings: 3, AcceptedPatches: 4, UndeclaredWritesAccepted: &zero, FailedGOODPromotions: &zero}
	if err := validateRepairCorrectnessMetrics(projectRepairMetrics(input)); err != nil {
		t.Fatalf("zero correctness observations failed: %v", err)
	}
	one := uint64(1)
	input.UndeclaredWritesAccepted = &one
	err := validateRepairCorrectnessMetrics(projectRepairMetrics(input))
	if err == nil || !strings.Contains(err.Error(), "undeclared_write_acceptance") {
		t.Fatalf("undeclared write did not fail the gate: %v", err)
	}
}

func TestRepairCorrectnessMetricsGateFailsClosedWhenUnmeasured(t *testing.T) {
	// A correctness-floor metric with no data source at all (nil, never
	// queried) must fail the gate exactly like a measured violation --
	// never pass as if it were a measured, compliant zero. This is the
	// PIPE-145aj discrimination: a metric reporting 0 because nothing
	// measured it is worse than one reporting unmeasured.
	zero := uint64(0)
	input := repairEpochMeasurements{ClosedFindings: 3, UndeclaredWritesAccepted: &zero, FailedGOODPromotions: nil}
	err := validateRepairCorrectnessMetrics(projectRepairMetrics(input))
	if err == nil || !strings.Contains(err.Error(), "failed_good_promotions is unknown") {
		t.Fatalf("unmeasured failed_good_promotions did not fail closed: %v", err)
	}
}

func TestClosedFindingRecurrenceRequiresADenominator(t *testing.T) {
	err := validateRepairCorrectnessMetrics(projectRepairMetrics(repairEpochMeasurements{}))
	if err == nil || !strings.Contains(err.Error(), "closed_finding_recurrence is unknown") {
		t.Fatalf("missing recurrence population did not fail closed: %v", err)
	}
	metrics := projectRepairMetrics(repairEpochMeasurements{ClosedFindings: 4, RecurringClosedFindings: 1})
	err = validateRepairCorrectnessMetrics(metrics)
	if err == nil || !strings.Contains(err.Error(), "closed_finding_recurrence") {
		t.Fatalf("nonzero recurrence did not fail: %v", err)
	}
}

func TestProviderCostPerAcceptedFrontierIsDerivedOnlyWhenObserved(t *testing.T) {
	cost := uint64(75)
	metrics := projectRepairMetrics(repairEpochMeasurements{ProviderCostMinorUnits: &cost, AcceptedFrontiers: 3})
	index := slices.IndexFunc(metrics, func(candidate repairMetric) bool { return candidate.Name == "provider_cost_per_accepted_frontier" })
	if index < 0 || !metrics[index].Value.Known || metrics[index].Value.Value != 25 {
		t.Fatalf("cost projection = %+v", metrics[index])
	}
}
