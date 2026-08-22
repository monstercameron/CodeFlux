package planning

import (
	"strings"
	"testing"
)

// PIPE-149d. Under-coverage stops refusing and keeps reporting; over-coverage
// and every claim about a thing that does not exist keep refusing.
//
// The companion tests in pipe146av_verification_scope_test.go still hold: they
// exercise verificationRequirementAssertionsDefect, which is unchanged and is
// what makes the shortfall reportable. Only the graph validator's decision
// about which half of that diagnostic is fatal has moved.

func coverageFixture(covered []string) []VerificationRequirementAssertion {
	return []VerificationRequirementAssertion{{
		ID: "verify-storage", Kind: "persistence",
		Statement: "state persists", TestMethod: "restart the process",
		ObligationIDs: covered,
		ArtifactIDs:   []string{"component-storage"},
	}}
}

func coverageUniverse(ids ...string) map[string]bool {
	universe := map[string]bool{}
	for _, id := range ids {
		universe[id] = true
	}
	return universe
}

func TestPIPE149d_UnderCoverageNoLongerBlocks(t *testing.T) {
	owed := []string{
		"architecture-obligation-program",
		"interface-obligation-inventory",
		"behavior-obligation-program",
		"semantics-obligation-program",
	}
	defect := verificationRequirementAssertionsBlockingDefect(
		coverageFixture([]string{"architecture-obligation-program", "interface-obligation-inventory"}),
		owed,
		coverageUniverse(owed...),
		coverageUniverse("component-storage"),
		true,
	)
	if defect != "" {
		t.Fatalf("a plan that covers a proper subset of what it owes must be admitted, got %q", defect)
	}
}

// The shortfall must still be nameable, or the demotion trades a stall for a
// silence.
func TestPIPE149d_TheShortfallIsStillReportable(t *testing.T) {
	owed := []string{
		"architecture-obligation-program",
		"behavior-obligation-program",
		"semantics-obligation-program",
	}
	missing := VerificationCoverageShortfall(
		coverageFixture([]string{"architecture-obligation-program"}), owed)
	if len(missing) != 2 ||
		missing[0] != "behavior-obligation-program" ||
		missing[1] != "semantics-obligation-program" {
		t.Fatalf("the shortfall must name every uncovered obligation, sorted; got %v", missing)
	}
	if got := VerificationCoverageShortfall(coverageFixture(owed), owed); len(got) != 0 {
		t.Fatalf("a complete plan has no shortfall, got %v", got)
	}
}

func TestPIPE149d_OverCoverageStillBlocks(t *testing.T) {
	defect := verificationRequirementAssertionsBlockingDefect(
		coverageFixture([]string{"architecture-obligation-program", "behavior-obligation-program"}),
		[]string{"architecture-obligation-program"},
		coverageUniverse("architecture-obligation-program", "behavior-obligation-program"),
		coverageUniverse("component-storage"),
		true,
	)
	if !strings.Contains(defect, "extra=[behavior-obligation-program]") {
		t.Fatalf("a plan claiming an obligation it does not own must still refuse, got %q", defect)
	}
}

// A shortfall alongside an over-claim still refuses: the over-claim is the
// blocking half and it must not be masked by the demoted half.
func TestPIPE149d_AShortfallDoesNotMaskAnOverClaim(t *testing.T) {
	defect := verificationRequirementAssertionsBlockingDefect(
		coverageFixture([]string{"behavior-obligation-program"}),
		[]string{"architecture-obligation-program"},
		coverageUniverse("architecture-obligation-program", "behavior-obligation-program"),
		coverageUniverse("component-storage"),
		true,
	)
	if defect == "" {
		t.Fatal("an over-claim must refuse even when the same plan also under-covers")
	}
	if !strings.Contains(defect, "extra=[behavior-obligation-program]") {
		t.Fatalf("the refusal must name the over-claim, got %q", defect)
	}
}

func TestPIPE149d_StructuralDefectsStillBlock(t *testing.T) {
	owed := []string{"architecture-obligation-program"}
	for name, assertions := range map[string][]VerificationRequirementAssertion{
		"unknown artifact": coverageFixture(owed),
		"empty statement": {{
			ID: "verify-a", Kind: "persistence", Statement: " ", TestMethod: "inspect",
			ObligationIDs: owed, ArtifactIDs: []string{"component-storage"},
		}},
		"unsupported kind": {{
			ID: "verify-a", Kind: "vibes", Statement: "s", TestMethod: "inspect",
			ObligationIDs: owed, ArtifactIDs: []string{"component-storage"},
		}},
	} {
		artifacts := coverageUniverse("component-storage")
		if name == "unknown artifact" {
			artifacts = coverageUniverse("component-other")
		}
		defect := verificationRequirementAssertionsBlockingDefect(
			assertions, owed, coverageUniverse(owed...), artifacts, true)
		if defect == "" {
			t.Fatalf("%s must still refuse", name)
		}
	}
}

func TestPIPE149d_TheExportedUniverseMatchesTheValidators(t *testing.T) {
	graph := Graph{
		Obligations: []Obligation{
			{ID: "architecture-obligation-program", State: ObligationActive},
			{ID: "superseded-obligation", State: ObligationSuperseded},
		},
		Nodes: []Node{
			{
				ID: "node-architecture", State: NodeAccepted, Phase: PhaseArchitecture,
				Architecture: &ArchitectureSpecification{
					Components: []ArchitectureComponent{{ID: "component-store"}},
					Boundaries: []ArchitectureBoundary{{ID: "boundary-pure"}},
				},
			},
			{ID: "node-invalidated", State: NodeInvalidated, Phase: PhaseArchitecture,
				Architecture: &ArchitectureSpecification{
					Components: []ArchitectureComponent{{ID: "component-ghost"}},
				}},
		},
	}
	obligations, artifacts := VerificationScopeUniverse(graph)
	if !obligations["architecture-obligation-program"] {
		t.Fatal("an active obligation must be bindable")
	}
	if obligations["superseded-obligation"] {
		t.Fatal("a superseded obligation must not be bindable")
	}
	for _, want := range []string{"node-architecture", "component-store", "boundary-pure"} {
		if !artifacts[want] {
			t.Fatalf("%q must be a bindable artifact", want)
		}
	}
	if artifacts["component-ghost"] || artifacts["node-invalidated"] {
		t.Fatal("an invalidated node contributes no bindable artifact")
	}
}
