package coordinator

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRepairSlicePrioritizesCompatibleSemanticDebt(t *testing.T) {
	categories := []string{
		"atom-case-synthesis", "atom-complexity", "path-coverage",
		"failure-handling", "adversarial",
	}
	indices := selectCompatibleRepairParts(categories, nil)
	var selected []string
	for _, index := range indices {
		selected = append(selected, categories[index])
	}
	if strings.Join(selected, ",") != "failure-handling,adversarial" {
		t.Fatalf("repair slice = %v, want compatible semantic debt first", selected)
	}
}

// TestRepairSliceRotatesInsteadOfStarvingLaterBandCategories pins the
// fairness rule: within the winning band, the categories presented the
// fewest times go first. Fixed order alone let two regenerating categories
// monopolize every round while a third — known since attempt one — was
// re-collected and never once shown to the model, so its round-gated
// backstops never engaged and the run exhausted its ceiling on it.
func TestRepairSliceRotatesInsteadOfStarvingLaterBandCategories(t *testing.T) {
	categories := []string{"contracts", "failure-handling", "arithmetic-safety"}
	presented := map[string]int{"contracts": 2, "failure-handling": 2}
	indices := selectCompatibleRepairParts(categories, presented)
	var selected []string
	for _, index := range indices {
		selected = append(selected, categories[index])
	}
	if len(selected) != 2 || selected[1] != "arithmetic-safety" {
		t.Fatalf("repair slice = %v, want the never-presented category included", selected)
	}
	// Ties keep the band's declared order.
	untouched := selectCompatibleRepairParts(categories, map[string]int{})
	if len(untouched) != 2 || categories[untouched[0]] != "contracts" ||
		categories[untouched[1]] != "failure-handling" {
		t.Fatalf("tied rotation = %v, want declared order preserved", untouched)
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

// TestCoverageDebtIdentitySurvivesInsertionsAbove pins the content-based
// identity: an uncovered line keeps its debt identity when a doc comment is
// inserted above it. Keyed on file:line, the shifted set read as "did not
// shrink", the monotonicity rule discarded the compliant refinement, and
// rung 144's demanded doc blocks were silently reverted for seven windows.
func TestCoverageDebtIdentitySurvivesInsertionsAbove(t *testing.T) {
	before := t.TempDir()
	after := t.TempDir()
	source := "package main\n\nfunc a() int {\n\treturn 1\n}\n\nfunc b() int {\n\treturn 2\n}\n"
	shifted := "package main\n\n// a returns one.\n//codeflux:atom\n// Codeflux atom documentation (schema v1):\n//   Purpose:\n//     One.\nfunc a() int {\n\treturn 1\n}\n\nfunc b() int {\n\treturn 2\n}\n"
	if err := os.WriteFile(filepath.Join(before, "main.go"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(after, "main.go"), []byte(shifted), 0o644); err != nil {
		t.Fatal(err)
	}
	// The same uncovered statement — b's return — sits at line 8 before the
	// insertion and line 13 after it.
	first := coverageDebtFingerprint(coverageDebtIdentity(before, []string{"main.go:8"}))
	second := coverageDebtFingerprint(coverageDebtIdentity(after, []string{"main.go:13"}))
	if first == "" || first != second {
		t.Fatalf("identity changed across an insertion above the line:\n%q\n%q",
			first, second)
	}
	// A genuinely different uncovered line is a different identity.
	other := coverageDebtFingerprint(coverageDebtIdentity(before, []string{"main.go:4"}))
	if other == first {
		t.Fatal("distinct uncovered lines collapsed to one identity")
	}
	// Unparseable locations keep their raw identity rather than vanishing.
	raw := coverageDebtIdentity(before, []string{"not-a-location"})
	if len(raw) != 1 || raw[0] != "not-a-location" {
		t.Fatalf("raw fallback = %v", raw)
	}
}

// TestSemanticFrontierAllowsSanctionedCategoryGrowth pins the count rule to
// the per-category judgment: when every new category passes its
// evidence-strengthening escape (here, categories made newly examinable by a
// closed ancestor), a raw count comparison must not re-brand the sanctioned
// growth as regression. Rung 144's model closed contracts by writing all
// three demanded doc blocks plus the fuzz target; "blocking categories grew
// from 1 to 3" discarded the lot and the run rewrote the same compliance
// forever.
func TestSemanticFrontierAllowsSanctionedCategoryGrowth(t *testing.T) {
	previous := outstanding{
		instruction:           "declare the three contracts",
		blockingCategories:    1,
		blockingCategoryNames: []string{"contracts"},
		blockingCategoryDebt:  map[string]int{"contracts": 3},
	}
	// Contracts closed; the newly documented and fuzzed work surfaced two
	// downstream categories that depend on contracts per the pipeline edges.
	candidate := outstanding{
		instruction:           "repair the surfaced findings",
		blockingCategories:    2,
		blockingCategoryNames: []string{"anti-patterns", "atom-mutation"},
	}
	if reasons := semanticFrontierRegression(previous, candidate); len(reasons) != 0 {
		t.Fatalf("sanctioned category growth was rejected: %v", reasons)
	}
	// Growth through a genuinely disallowed category still fires both rules.
	rogue := outstanding{
		instruction:           "unrelated regressions",
		blockingCategories:    2,
		blockingCategoryNames: []string{"contracts", "integration-tests"},
	}
	if reasons := semanticFrontierRegression(previous, rogue); len(reasons) == 0 {
		t.Fatal("disallowed category growth was accepted")
	}
}
