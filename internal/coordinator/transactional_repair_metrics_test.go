package coordinator

import (
	"slices"
	"strings"
	"testing"
)

func TestRepairMetricProjectionKeepsUnknownDistinctFromZero(t *testing.T) {
	metrics := projectRepairMetrics(repairEpochMeasurements{
		UndeclaredWritesAccepted: 0,
		FailedGOODPromotions:     0,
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
	input := repairEpochMeasurements{ClosedFindings: 3, AcceptedPatches: 4}
	if err := validateRepairCorrectnessMetrics(projectRepairMetrics(input)); err != nil {
		t.Fatalf("zero correctness observations failed: %v", err)
	}
	input.UndeclaredWritesAccepted = 1
	err := validateRepairCorrectnessMetrics(projectRepairMetrics(input))
	if err == nil || !strings.Contains(err.Error(), "undeclared_write_acceptance") {
		t.Fatalf("undeclared write did not fail the gate: %v", err)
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
