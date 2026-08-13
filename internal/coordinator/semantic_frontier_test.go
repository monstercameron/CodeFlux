package coordinator

import (
	"strings"
	"testing"
)

func TestRepairSlicePrioritizesCompatibleSemanticDebt(t *testing.T) {
	categories := []string{
		"atom-case-synthesis", "atom-complexity", "path-coverage",
		"failure-handling", "adversarial",
	}
	indices := selectCompatibleRepairParts(categories)
	var selected []string
	for _, index := range indices {
		selected = append(selected, categories[index])
	}
	if strings.Join(selected, ",") != "failure-handling,adversarial" {
		t.Fatalf("repair slice = %v, want compatible semantic debt first", selected)
	}
}

func TestSemanticFrontierRejectsCoverageExpansionAndNewCategories(t *testing.T) {
	previous := outstanding{
		instruction:           "cover the two preserved branches",
		summary:               "2 changed lines are uncovered",
		blockingCategories:    1,
		blockingCategoryNames: []string{"path-coverage"},
		coverageFingerprint:   "main.go:10\x00main.go:11",
	}
	expanded := previous
	expanded.summary = "3 changed lines are uncovered"
	expanded.coverageFingerprint = "main.go:10\x00main.go:11\x00main.go:20"
	if reasons := semanticFrontierRegression(previous, expanded); len(reasons) == 0 {
		t.Fatal("a larger uncovered-location set replaced the better checkpoint")
	}

	reopened := previous
	reopened.blockingCategories = 2
	reopened.blockingCategoryNames = []string{"path-coverage", "integration-tests"}
	if reasons := semanticFrontierRegression(previous, reopened); len(reasons) == 0 {
		t.Fatal("a newly reopened gate replaced the better checkpoint")
	}
}

func TestSemanticFrontierAcceptsStrictProgress(t *testing.T) {
	previous := outstanding{
		instruction:           "close the frontier",
		blockingCategories:    2,
		blockingCategoryNames: []string{"contracts", "path-coverage"},
		coverageFingerprint:   "main.go:10\x00main.go:11\x00main.go:20",
		owedCases:             3,
	}
	better := outstanding{
		instruction:           "close the remaining frontier",
		blockingCategories:    1,
		blockingCategoryNames: []string{"path-coverage"},
		coverageFingerprint:   "main.go:10\x00main.go:11",
		owedCases:             0,
	}
	if reasons := semanticFrontierRegression(previous, better); len(reasons) != 0 {
		t.Fatalf("strictly smaller frontier was rejected: %v", reasons)
	}
	if reasons := semanticFrontierRegression(better, outstanding{}); len(reasons) != 0 {
		t.Fatalf("closed frontier was rejected: %v", reasons)
	}
}

func TestSemanticFrontierAcceptsStableCoverageCountWhenCategoryCloses(t *testing.T) {
	previous := outstanding{
		instruction:           "close contracts and coverage",
		blockingCategories:    2,
		blockingCategoryNames: []string{"contracts", "path-coverage"},
		coverageFingerprint:   "main.go:10\x00main.go:11",
	}
	candidate := outstanding{
		instruction:           "cover the remaining generated lines",
		blockingCategories:    1,
		blockingCategoryNames: []string{"path-coverage"},
		coverageFingerprint:   "main.go:30\x00main.go:31",
	}
	if reasons := semanticFrontierRegression(previous, candidate); len(reasons) != 0 {
		t.Fatalf("category-closing Pareto improvement was rejected: %v", reasons)
	}

	sideways := candidate
	sideways.coverageFingerprint = "main.go:40\x00main.go:41"
	if reasons := semanticFrontierRegression(candidate, sideways); len(reasons) == 0 {
		t.Fatal("coverage-only location substitution replaced the better checkpoint")
	}
}

func TestSemanticFrontierAcceptsDebtReductionWithStableCoverage(t *testing.T) {
	previous := outstanding{
		instruction:           "repair two findings and cover one line",
		blockingCategories:    2,
		blockingCategoryNames: []string{"failure-handling", "path-coverage"},
		blockingCategoryDebt:  map[string]int{"failure-handling": 2, "path-coverage": 1},
		coverageFingerprint:   "eval.go:230",
	}
	candidate := outstanding{
		instruction:           "repair the last finding and cover one line",
		blockingCategories:    2,
		blockingCategoryNames: []string{"failure-handling", "path-coverage"},
		blockingCategoryDebt:  map[string]int{"failure-handling": 1, "path-coverage": 1},
		coverageFingerprint:   "eval.go:231",
	}

	if reasons := semanticFrontierRegression(previous, candidate); len(reasons) != 0 {
		t.Fatalf("within-category Pareto improvement was rejected: %v", reasons)
	}
}

func TestSemanticFrontierRejectsDebtGrowth(t *testing.T) {
	previous := outstanding{
		instruction:           "repair one finding",
		blockingCategories:    1,
		blockingCategoryNames: []string{"failure-handling"},
		blockingCategoryDebt:  map[string]int{"failure-handling": 1},
	}
	candidate := previous
	candidate.blockingCategoryDebt = map[string]int{"failure-handling": 2}

	if reasons := semanticFrontierRegression(previous, candidate); len(reasons) == 0 {
		t.Fatal("growing concrete debt replaced the better checkpoint")
	}
}

func TestSemanticFrontierAcceptsFuzzTargetBecomingAReproducibleDefect(t *testing.T) {
	previous := outstanding{
		instruction:           "write a fuzz target",
		blockingCategories:    1,
		blockingCategoryNames: []string{"atom-fuzz-target"},
	}
	candidate := outstanding{
		instruction:           "repair the reproducible fuzz failure",
		blockingCategories:    1,
		blockingCategoryNames: []string{"atom-fuzz-repair"},
	}

	if reasons := semanticFrontierRegression(previous, candidate); len(reasons) != 0 {
		t.Fatalf("stronger executable fuzz evidence was rejected: %v", reasons)
	}
}

func TestSemanticFrontierRetainsCategoryClosuresBesideFuzzStrengthening(t *testing.T) {
	previous := outstanding{
		blockingCategories: 5,
		blockingCategoryNames: []string{
			"contracts", "atom-complexity", "atom-fuzz-target",
			"completeness", "path-coverage",
		},
		coverageFingerprint: "sat.go:27\x00sat.go:28\x00sat.go:40\x00sat.go:41",
	}
	candidate := outstanding{
		blockingCategories:    2,
		blockingCategoryNames: []string{"atom-fuzz-repair", "path-coverage"},
		coverageFingerprint:   "sat.go:130\x00sat.go:131",
	}
	if reasons := semanticFrontierRegression(previous, candidate); len(reasons) != 0 {
		t.Fatalf("category closures plus stronger fuzz evidence were rejected: %v", reasons)
	}
}

func TestSemanticFrontierRejectsNewFuzzFailureWithoutTargetTransition(t *testing.T) {
	previous := outstanding{
		instruction:           "cover a branch",
		blockingCategories:    1,
		blockingCategoryNames: []string{"path-coverage"},
	}
	candidate := outstanding{
		instruction:           "repair fuzz and coverage",
		blockingCategories:    2,
		blockingCategoryNames: []string{"path-coverage", "atom-fuzz-repair"},
	}

	if reasons := semanticFrontierRegression(previous, candidate); len(reasons) == 0 {
		t.Fatal("a fuzz regression with no prior target obligation replaced the checkpoint")
	}
}

func TestSemanticFrontierAcceptsFirstDeferredMutationEvidence(t *testing.T) {
	previous := outstanding{
		instruction:           "finish cheaper deterministic debt",
		blockingCategories:    2,
		blockingCategoryNames: []string{"contracts", "path-coverage"},
	}
	candidate := outstanding{
		instruction:           "kill the surviving mutant",
		blockingCategories:    1,
		blockingCategoryNames: []string{"atom-mutation"},
	}

	if reasons := semanticFrontierRegression(previous, candidate); len(reasons) != 0 {
		t.Fatalf("first deferred mutation evidence was rejected: %v", reasons)
	}
}

func TestFrontierRegressionInstructionCarriesThePreservedSet(t *testing.T) {
	instruction := semanticFrontierRegressionInstruction(
		[]string{"changed-line coverage debt did not shrink as a set"},
		"8 lines are uncovered", "cover main.go:10 and main.go:11")
	for _, wanted := range []string{
		"non-monotonic", "8 lines", "prior verified frontier",
		"main.go:10", "main.go:11",
	} {
		if !strings.Contains(instruction, wanted) {
			t.Fatalf("instruction omitted %q: %s", wanted, instruction)
		}
	}
}

func TestRejectedSemanticRefinementKeepsTheSurvivingGateAndRoutingReason(t *testing.T) {
	best := outstanding{
		gate:        "path-coverage",
		because:     "2 changed line(s) no test executes",
		instruction: "cover main.go:257 and main.go:258",
		summary:     "2 changed line(s) no test executes",
	}

	got := rejectedSemanticRefinement(
		best,
		"new contracts and benchmark obligations",
		[]string{"new obligation category contracts", "blocking categories grew from 1 to 4"},
		"\ncheckpoint restored",
	)

	if got.gate != best.gate {
		t.Fatalf("gate = %q, want preserved %q", got.gate, best.gate)
	}
	if got.because != best.because {
		t.Fatalf("because = %q, want preserved %q", got.because, best.because)
	}
	for _, wanted := range []string{
		"new obligation category contracts",
		"new contracts and benchmark obligations",
		"cover main.go:257 and main.go:258",
		"checkpoint restored",
	} {
		if !strings.Contains(got.instruction, wanted) {
			t.Fatalf("instruction omitted %q: %s", wanted, got.instruction)
		}
	}
}
