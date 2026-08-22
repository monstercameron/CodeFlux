package planning

import (
	"errors"
	"testing"
)

func TestR38PROV002_SameFrontierThroughSameRuleIsByteIdenticalAcrossRuns(t *testing.T) {
	frontier := CompileFrontier{Graph: compilablePlanningGraph(), Options: compileOptions()}
	firstOutput, firstHashes, err := ExecuteRegisteredRule[CompileFrontier, CompiledPlan](CompilePlanRuleID, frontier)
	if err != nil {
		t.Fatalf("first execution: %v", err)
	}
	secondOutput, secondHashes, err := ExecuteRegisteredRule[CompileFrontier, CompiledPlan](CompilePlanRuleID, frontier)
	if err != nil {
		t.Fatalf("second execution: %v", err)
	}
	if firstOutput.PlanSHA256 != secondOutput.PlanSHA256 {
		t.Fatalf("outputs diverged: %s vs %s", firstOutput.PlanSHA256, secondOutput.PlanSHA256)
	}
	if firstHashes != secondHashes {
		t.Fatalf("hashes diverged: %+v vs %+v", firstHashes, secondHashes)
	}
	if firstHashes.InputHash == "" || firstHashes.OutputHash == "" || firstHashes.RuleHash == "" {
		t.Fatalf("a hash was left empty: %+v", firstHashes)
	}
}

func TestR38PROV002_DifferentFrontierProducesDifferentInputAndOutputHash(t *testing.T) {
	frontier := CompileFrontier{Graph: compilablePlanningGraph(), Options: compileOptions()}
	_, firstHashes, err := ExecuteRegisteredRule[CompileFrontier, CompiledPlan](CompilePlanRuleID, frontier)
	if err != nil {
		t.Fatalf("first execution: %v", err)
	}
	frontier.Options.RoutePolicyID = "test-route-policy-v2"
	_, secondHashes, err := ExecuteRegisteredRule[CompileFrontier, CompiledPlan](CompilePlanRuleID, frontier)
	if err != nil {
		t.Fatalf("second execution: %v", err)
	}
	if firstHashes.InputHash == secondHashes.InputHash {
		t.Fatal("distinct frontiers produced the same input hash")
	}
	if firstHashes.OutputHash == secondHashes.OutputHash {
		t.Fatal("distinct frontiers produced the same output hash")
	}
	if firstHashes.RuleHash != secondHashes.RuleHash {
		t.Fatal("the same rule identity produced different rule hashes")
	}
}

func TestR38PROV002_UnregisteredRuleCannotExecute(t *testing.T) {
	unknown := RegisteredRuleID{ID: "does-not-exist", Version: "v1"}
	_, _, err := ExecuteRegisteredRule[struct{}, struct{}](unknown, struct{}{})
	if !errors.Is(err, ErrRuleNotRegistered) {
		t.Fatalf("got %v, want ErrRuleNotRegistered", err)
	}
}

func TestR38PROV002_RegistryEnumeratesEveryRegisteredRule(t *testing.T) {
	ids := RegisteredRuleIDs()
	want := []RegisteredRuleID{CompilePlanRuleID, PromoteVerificationRuleID, ResolveInterfaceChoicesRuleID, ApplyTrustedScreeningsRuleID}
	for _, id := range want {
		found := false
		for _, present := range ids {
			if present == id {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("registry does not enumerate %q", id.String())
		}
	}
}

func TestR38PROV002_DuplicateRuleIdentityIsRefused(t *testing.T) {
	_, err := RegisterRuleSafe(RegisteredRuleID{ID: "compile-plan", Version: "v1"},
		func(CompileFrontier) (CompiledPlan, error) { return CompiledPlan{}, nil })
	if !errors.Is(err, ErrRuleAlreadyRegistered) {
		t.Fatalf("got %v, want ErrRuleAlreadyRegistered", err)
	}
}

func TestR38PROV002_EmptyRuleIdentityIsRefused(t *testing.T) {
	if _, err := RegisterRuleSafe(RegisteredRuleID{}, func(struct{}) (struct{}, error) { return struct{}{}, nil }); err == nil {
		t.Fatal("an empty rule identity was accepted")
	}
}

func TestR38PROV002_PurityHoldsForARealRegisteredRuleAcrossUnrelatedAmbientChange(t *testing.T) {
	frontier := CompileFrontier{Graph: compilablePlanningGraph(), Options: compileOptions()}
	ambient := 0
	pure, err := AssertRulePurity[CompileFrontier, CompiledPlan](CompilePlanRuleID, frontier, func() { ambient++ })
	if err != nil {
		t.Fatalf("assert purity: %v", err)
	}
	if !pure {
		t.Fatal("compile-plan disagreed with itself across an unrelated ambient-state change")
	}
	if ambient != 1 {
		t.Fatalf("disturb was not invoked exactly once: ambient = %d", ambient)
	}
}

// impurityTestCounter exists only so
// TestR38PROV002_PurityDetectorCatchesARuleThatReadsAmbientState can register
// a deliberately impure rule and prove the detector actually discriminates,
// rather than trivially reporting every rule pure.
var impurityTestCounter int

func TestR38PROV002_PurityDetectorCatchesARuleThatReadsAmbientState(t *testing.T) {
	id, err := RegisterRuleSafe(RegisteredRuleID{ID: "test-only-impure-counter-rule", Version: "v1"},
		func(struct{}) (int, error) { return impurityTestCounter, nil })
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	pure, err := AssertRulePurity[struct{}, int](id, struct{}{}, func() { impurityTestCounter++ })
	if err != nil {
		t.Fatalf("assert purity: %v", err)
	}
	if pure {
		t.Fatal("purity detector failed to catch a rule that reads package-level ambient state outside its frontier")
	}
}
