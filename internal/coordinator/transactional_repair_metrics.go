package coordinator

import (
	"fmt"
	"sort"
)

// repairMetricValue distinguishes an observed zero from a metric that the
// repair epoch could not measure. Treating unavailable telemetry as zero would
// turn missing evidence into a passing correctness claim.
type repairMetricValue struct {
	Known bool
	Value float64
}

func knownRepairMetric(value float64) repairMetricValue {
	return repairMetricValue{Known: true, Value: value}
}

// repairEpochMeasurements is the lossless input to the stable PIPE-145aj
// projection. Optional measurements remain unknown in the projection.
//
// UndeclaredWritesAccepted and FailedGOODPromotions are *uint64, not uint64,
// even though both carry a CorrectnessFloor in projectRepairMetrics. That is
// deliberate: every other correctness-floor field defaulted to a Go zero
// value whenever no caller populated it, which the projection could not
// distinguish from a real "measured, and the count is zero" -- exactly the
// "0 because nothing measured it" failure this ticket exists to close.
// Making them pointers forces every caller (assembleRepairEpochMeasurements
// included) to say explicitly which one it means: nil is "no data source",
// a pointer to 0 is "queried real data and it was genuinely empty".
type repairEpochMeasurements struct {
	ClosedFindings             uint64
	RecurringClosedFindings    uint64
	AcceptedPatches            uint64
	UndeclaredWritesAccepted   *uint64
	Promotions                 uint64
	FailedGOODPromotions       *uint64
	Patches                    uint64
	AdversarialReviews         uint64
	Phases                     uint64
	WholeArtifactGenerations   uint64
	PatchPromptTokens          *uint64
	PatchOutputTokens          *uint64
	DeterministicChecks        uint64
	CachedDeterministicChecks  uint64
	PatchRetries               uint64
	ParallelizableGroups       uint64
	ConcurrentlyExecutedGroups uint64
	ClearedEpochLatencyMillis  *uint64
	ProviderCostMinorUnits     *uint64
	AcceptedFrontiers          uint64
	FrontierRevisions          uint64
}

type repairMetric struct {
	Name             string
	Unit             string
	Value            repairMetricValue
	CorrectnessFloor *float64
}

func (metric repairMetric) ViolatesCorrectnessFloor() bool {
	return metric.CorrectnessFloor != nil &&
		(!metric.Value.Known || metric.Value.Value != *metric.CorrectnessFloor)
}

// projectRepairMetrics returns a name-sorted, stable metric vocabulary. Ratios
// are unknown when their denominator or underlying observation is unavailable.
func projectRepairMetrics(input repairEpochMeasurements) []repairMetric {
	zero := 0.0
	metrics := []repairMetric{
		{Name: "closed_finding_recurrence", Unit: "ratio", Value: repairRatio(input.RecurringClosedFindings, input.ClosedFindings), CorrectnessFloor: &zero},
		{Name: "undeclared_write_acceptance", Unit: "count", Value: optionalRepairMetric(input.UndeclaredWritesAccepted), CorrectnessFloor: &zero},
		{Name: "failed_good_promotions", Unit: "count", Value: optionalRepairMetric(input.FailedGOODPromotions), CorrectnessFloor: &zero},
		{Name: "patches_per_adversarial_review", Unit: "ratio", Value: repairRatio(input.Patches, input.AdversarialReviews)},
		{Name: "adversarial_reviews_per_phase", Unit: "ratio", Value: repairRatio(input.AdversarialReviews, input.Phases)},
		{Name: "whole_artifact_repair_generations", Unit: "count", Value: knownRepairMetric(float64(input.WholeArtifactGenerations)), CorrectnessFloor: &zero},
		{Name: "patch_prompt_tokens", Unit: "tokens", Value: optionalRepairMetric(input.PatchPromptTokens)},
		{Name: "patch_output_tokens", Unit: "tokens", Value: optionalRepairMetric(input.PatchOutputTokens)},
		{Name: "cached_deterministic_checks", Unit: "ratio", Value: repairRatio(input.CachedDeterministicChecks, input.DeterministicChecks)},
		{Name: "patch_retry_rate", Unit: "ratio", Value: repairRatio(input.PatchRetries, input.Patches)},
		{Name: "parallel_group_utilization", Unit: "ratio", Value: repairRatio(input.ConcurrentlyExecutedGroups, input.ParallelizableGroups)},
		{Name: "cleared_epoch_latency", Unit: "milliseconds", Value: optionalRepairMetric(input.ClearedEpochLatencyMillis)},
		{Name: "provider_cost_per_accepted_frontier", Unit: "minor_units", Value: optionalRepairRatio(input.ProviderCostMinorUnits, input.AcceptedFrontiers)},
		{Name: "frontier_revisions_per_phase", Unit: "ratio", Value: repairRatio(input.FrontierRevisions, input.Phases)},
	}
	sort.Slice(metrics, func(i, j int) bool { return metrics[i].Name < metrics[j].Name })
	return metrics
}

func repairRatio(numerator, denominator uint64) repairMetricValue {
	if denominator == 0 {
		return repairMetricValue{}
	}
	return knownRepairMetric(float64(numerator) / float64(denominator))
}

func optionalRepairRatio(numerator *uint64, denominator uint64) repairMetricValue {
	if numerator == nil || denominator == 0 {
		return repairMetricValue{}
	}
	return knownRepairMetric(float64(*numerator) / float64(denominator))
}

func optionalRepairMetric(value *uint64) repairMetricValue {
	if value == nil {
		return repairMetricValue{}
	}
	return knownRepairMetric(float64(*value))
}

func validateRepairCorrectnessMetrics(metrics []repairMetric) error {
	for _, metric := range metrics {
		if metric.ViolatesCorrectnessFloor() {
			if !metric.Value.Known {
				return fmt.Errorf("repair correctness metric %s is unknown", metric.Name)
			}
			return fmt.Errorf("repair correctness metric %s is %.6g, want %.6g", metric.Name, metric.Value.Value, *metric.CorrectnessFloor)
		}
	}
	return nil
}
