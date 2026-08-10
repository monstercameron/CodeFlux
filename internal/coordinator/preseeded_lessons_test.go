package coordinator

import (
	"strings"
	"testing"
)

func TestPreseededLessonsUseTheGovernedMemoryPath(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	scope.requirement = "parse structured integer input and aggregate it safely"
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	if flight.considered != len(preseededPreventiveLessons) {
		t.Fatalf("considered %d preseeded lessons, want %d: %#v",
			flight.considered, len(preseededPreventiveLessons), flight)
	}
	if len(flight.presented) == 0 || len(flight.presented) > maximumLessonsInContext {
		t.Fatalf("bounded preseed presentation = %#v", flight.presented)
	}
	if flight.quarantined != 0 ||
		flight.omittedByLimit != len(preseededPreventiveLessons)-maximumLessonsInContext {
		t.Fatalf("bounded omission was mislabeled: %#v", flight)
	}
	for _, audit := range flight.audit {
		if audit.State == "quarantined" {
			t.Fatalf("manifest-backed preseed was quarantined: %#v", flight.audit)
		}
	}
	evidence := flight.evidence()
	presented := evidence["presented"].([]map[string]string)
	for _, item := range presented {
		if item["basis"] != "versioned-preseeded-coding-policy" {
			t.Fatalf("preseed provenance disappeared: %#v", presented)
		}
	}

	// Startup is idempotent: it reconfirms the same versioned facts rather than
	// creating a second pack.
	execution.ensurePreseededLessons(t.Context(), scope)
	again := execution.loadPreventiveLessons(t.Context(), scope)
	if again.considered != len(preseededPreventiveLessons) {
		t.Fatalf("second seed duplicated memory: %#v", again)
	}
	context := again.contextItemsForSurface(memorySurfaceImplementation, scope.requirement)
	if len(context) != 1 || !strings.Contains(context[0].ContentRedacted,
		"current requirements and verification remain authoritative") {
		t.Fatalf("preseed context lost advisory boundary: %#v", context)
	}
	if context[0].Path != "verified-preventive-constraints/implementation" {
		t.Fatalf("memory exposure surface was not recorded in context: %#v", context)
	}
	if items := again.contextItemsForSurface(memorySurfaceIndependent, scope.requirement); len(items) != 0 {
		t.Fatalf("independent verification inherited synthesis memory: %#v", items)
	}
	if policy := llmMemoryPolicies[memorySurfaceIndependent]; !policy.PreserveIndependence {
		t.Fatalf("independent surface does not state its isolation invariant: %#v", policy)
	}
	if evidence := llmMemoryPolicyEvidence(); evidence["routing"]["inject"] != false ||
		evidence["repair"]["inject"] != true {
		t.Fatalf("memory surface policy evidence = %#v", evidence)
	}
}

func TestPreventiveLessonsAreRerankedForTheRepairSurface(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	scope.requirement = "render a report"
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	items := flight.contextItemsForSurface(memorySurfaceRepair,
		"atom-complexity requires benchmarks for sorting growth")
	if len(items) != 1 || items[0].Path != "verified-preventive-constraints/repair" {
		t.Fatalf("repair memory surface = %#v", items)
	}
	if !strings.Contains(items[0].ContentRedacted, "opaque library work such as sorting") {
		t.Fatalf("repair did not rerank complexity memory against the active gate: %s",
			items[0].ContentRedacted)
	}
}

func TestPreseededExecutionLessonsReachRelevantImplementationStages(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	scope.requirement = "write a multi-file command-line program with a runner that returns errors"
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	items := flight.contextItemsForSurface(memorySurfaceImplementation, scope.requirement)
	if len(items) != 1 {
		t.Fatalf("implementation memory context = %#v", items)
	}
	for _, wanted := range []string{
		"exact planned file path",
		"never discard an error returned by the program runner",
	} {
		if !strings.Contains(items[0].ContentRedacted, wanted) {
			t.Fatalf("relevant preseed %q was omitted:\n%s", wanted, items[0].ContentRedacted)
		}
	}
}

func TestCheckedArithmeticPreseedRanksIntoNumericImplementationContext(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	scope.requirement = "compute the integer mean and maximum of command-line arguments"
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	items := flight.contextItemsForSurface(memorySurfaceImplementation, scope.requirement)
	if len(items) != 1 || !strings.Contains(items[0].ContentRedacted,
		"integer sum, mean, average, accumulation, or aggregation") {
		t.Fatalf("numeric task omitted checked-arithmetic memory: %#v", items)
	}
}

func TestCheckedArithmeticPreseedNormalizesTotalsAndAggregates(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	scope.requirement = "return per-name totals and the overall total from entries"
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	items := flight.contextItemsForSurface(memorySurfaceImplementation, scope.requirement)
	if len(items) != 1 || !strings.Contains(items[0].ContentRedacted,
		"integer sum, mean, average, accumulation, or aggregation") {
		t.Fatalf("total/aggregate vocabulary omitted arithmetic memory: %#v", items)
	}
}
