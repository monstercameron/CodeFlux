package coordinator

import (
	"slices"
	"testing"
)

func TestCandidateDefectRootFrontierExcludesBlockedAndInfrastructure(t *testing.T) {
	nodes := []repairFrontierNode{
		{Name: "compile", Class: repairFailureInfrastructure, Failed: true},
		{Name: "contracts", Class: repairFailureCandidateDefect, Failed: true},
		{Name: "property", Class: repairFailureBlocked, Failed: true, Requires: []string{"contracts"}},
		{Name: "coverage", Class: repairFailureCandidateDefect, Failed: true},
	}
	if got, want := candidateDefectRootFrontier(nodes), []int{1, 3}; !slices.Equal(got, want) {
		t.Fatalf("root frontier = %v, want %v", got, want)
	}
}

func TestCandidateDefectRootFrontierRemovesTransitiveFailedDescendants(t *testing.T) {
	nodes := []repairFrontierNode{
		{Name: "contracts", Class: repairFailureCandidateDefect, Failed: true},
		{Name: "properties", Class: repairFailureCandidateDefect, Failed: true, Requires: []string{"contracts"}},
		{Name: "mutation", Class: repairFailureCandidateDefect, Failed: true, Requires: []string{"properties"}},
		{Name: "hostile-input", Class: repairFailureCandidateDefect, Failed: true},
	}
	if got, want := candidateDefectRootFrontier(nodes), []int{0, 3}; !slices.Equal(got, want) {
		t.Fatalf("root frontier = %v, want %v", got, want)
	}
}

func TestCandidateDefectRootFrontierSuppressesDescendantOfInfrastructureFailure(t *testing.T) {
	nodes := []repairFrontierNode{
		{Name: "runner", Class: repairFailureInfrastructure, Failed: true},
		{Name: "candidate", Class: repairFailureCandidateDefect, Failed: true, Requires: []string{"runner"}},
	}
	if got := candidateDefectRootFrontier(nodes); len(got) != 0 {
		t.Fatalf("infrastructure descendant entered root frontier: %v", got)
	}
}

func TestCandidateRepairCategoryRootsUsesDeclaredDependencies(t *testing.T) {
	categories := []string{
		"contracts", "atom-property-tests", "atom-optimization",
		"atom-complexity", "adversarial",
	}
	if got, want := candidateRepairCategoryRoots(categories), []int{0}; !slices.Equal(got, want) {
		t.Fatalf("category roots = %v, want %v", got, want)
	}
}

func TestSemanticFrontierAllowsNewlyExecutableDescendantAfterRootCloses(t *testing.T) {
	previous := outstanding{
		instruction:           "repair the declared contracts",
		blockingCategories:    1,
		blockingCategoryNames: []string{"contracts"},
		blockingCategoryDebt:  map[string]int{"contracts": 1},
	}
	candidate := outstanding{
		instruction:           "add the missing property test",
		blockingCategories:    1,
		blockingCategoryNames: []string{"atom-property-tests"},
		blockingCategoryDebt:  map[string]int{"atom-property-tests": 1},
	}
	if reasons := semanticFrontierRegression(previous, candidate); len(reasons) != 0 {
		t.Fatalf("newly executable descendant was treated as regression: %v", reasons)
	}
}

func TestSemanticFrontierStillRejectsUnrelatedFailureAfterRootCloses(t *testing.T) {
	previous := outstanding{
		instruction:           "repair the declared contracts",
		blockingCategories:    1,
		blockingCategoryNames: []string{"contracts"},
	}
	candidate := outstanding{
		instruction:           "repair unrelated hostile input",
		blockingCategories:    1,
		blockingCategoryNames: []string{"failure-handling"},
	}
	if reasons := semanticFrontierRegression(previous, candidate); len(reasons) == 0 {
		t.Fatal("unrelated new failure was accepted as dependency progress")
	}
}

func TestCandidateDefectRootFrontierRejectsAmbiguousDuplicateIdentity(t *testing.T) {
	nodes := []repairFrontierNode{
		{Name: "contracts", Class: repairFailureCandidateDefect, Failed: true},
		{Name: "contracts", Class: repairFailureCandidateDefect, Failed: true},
		{Name: "property", Class: repairFailureCandidateDefect, Failed: true, Requires: []string{"contracts"}},
	}
	if got := candidateDefectRootFrontier(nodes); len(got) != 0 {
		t.Fatalf("ambiguous duplicate entered root frontier: %v", got)
	}
}

func TestCandidateDefectRootFrontierHandlesSharedDiamondAncestor(t *testing.T) {
	nodes := []repairFrontierNode{
		{Name: "c", Class: repairFailureCandidateDefect},
		{Name: "a", Class: repairFailureCandidateDefect, Requires: []string{"c"}},
		{Name: "b", Class: repairFailureCandidateDefect, Requires: []string{"c"}},
		{Name: "x", Class: repairFailureCandidateDefect, Failed: true, Requires: []string{"a", "b"}},
	}
	if got, want := candidateDefectRootFrontier(nodes), []int{3}; !slices.Equal(got, want) {
		t.Fatalf("diamond root frontier = %v, want %v", got, want)
	}
}
