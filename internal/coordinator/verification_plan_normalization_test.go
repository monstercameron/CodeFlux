package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/planning"
)

func verificationUniverse() (map[string]bool, map[string]bool) {
	return map[string]bool{
			"architecture-obligation-program": true,
			"interface-obligation-inventory":  true,
			"behavior-obligation-program":     true,
		}, map[string]bool{
			"component-store":  true,
			"component-domain": true,
		}
}

func TestVerificationAuthorityDropsGeneralBytePolicyWhileTerminatorIsOpen(t *testing.T) {
	graph := planning.Graph{
		Nodes: []planning.Node{
			{
				State: planning.NodeAccepted,
				Interface: &planning.InterfaceSpecification{
					Surfaces: []planning.InterfaceSurface{
						{
							ID: "if-cli",
							Unresolved: []planning.InterfaceUnresolved{
								{
									ID:         "unresolved-output-terminator",
									ScopeID:    "if-cli",
									PolicyKind: "output-terminator",
									Class:      planning.ResolutionImplementationChoice,
								},
							},
						},
					},
				},
			},
		},
	}
	answer := verificationPhaseAnswer{ContractAssertions: []verificationContractAssertionAnswer{
		{ID: "verify-lf", Statement: "every successful output ends with exactly one LF", TestMethod: "assert newline byte 0x0a"},
		{ID: "verify-stack", Statement: "RPN evaluation uses the reviewed stack semantics", TestMethod: "exercise operand order"},
	}}
	normalized, annotations := normalizeVerificationAssertionAuthority(graph, answer)
	if len(normalized.ContractAssertions) != 1 || normalized.ContractAssertions[0].ID != "verify-stack" || len(annotations) != 1 {
		t.Fatalf("verification authority normalization failed: answer=%#v annotations=%#v", normalized, annotations)
	}
}

func assertion(id string, obligations, artifacts []string) verificationContractAssertionAnswer {
	return verificationContractAssertionAnswer{
		ID:            id,
		Kind:          "persistence",
		Statement:     "the address column carries a unique index",
		TestMethod:    "inspect the applied schema",
		ObligationIDs: obligations,
		ArtifactIDs:   artifacts,
	}
}

func assertionIDs(answer verificationPhaseAnswer) []string {
	var ids []string
	for _, one := range answer.ContractAssertions {
		ids = append(ids, one.ID)
	}
	return ids
}

func TestPIPE149d_ASoundPlanIsLeftAlone(t *testing.T) {
	obligations, artifacts := verificationUniverse()
	answer := verificationPhaseAnswer{ContractAssertions: []verificationContractAssertionAnswer{
		assertion("verify-store", []string{"architecture-obligation-program"}, []string{"component-store"}),
	}}
	normalized, annotations := normalizeVerificationAssertions(answer, obligations, artifacts)
	if len(annotations) != 0 {
		t.Fatalf("a sound plan must produce no annotations, got %+v", annotations)
	}
	if len(normalized.ContractAssertions) != 1 {
		t.Fatalf("a sound plan must survive intact, got %v", assertionIDs(normalized))
	}
}

// The defect rung 151's 2026-08-22 pass 1 lost a verification attempt to: one
// assertion named an artifact the sealed graph did not contain, and the whole
// plan was refused.
func TestPIPE149d_AnUnknownArtifactIsPrunedAndTheAssertionSurvives(t *testing.T) {
	obligations, artifacts := verificationUniverse()
	answer := verificationPhaseAnswer{ContractAssertions: []verificationContractAssertionAnswer{
		assertion("verify-address-unique-index",
			[]string{"architecture-obligation-program"},
			[]string{"component-store", "index-address-unique"}),
	}}
	normalized, annotations := normalizeVerificationAssertions(answer, obligations, artifacts)
	if len(normalized.ContractAssertions) != 1 {
		t.Fatalf("an assertion with one good artifact must survive, got %v", assertionIDs(normalized))
	}
	if got := normalized.ContractAssertions[0].ArtifactIDs; len(got) != 1 || got[0] != "component-store" {
		t.Fatalf("only the artifact that exists may remain, got %v", got)
	}
	if len(annotations) != 1 || annotations[0].Gate != "verification-unknown-artifact" {
		t.Fatalf("the prune must be recorded, got %+v", annotations)
	}
	if !strings.Contains(annotations[0].Before, "index-address-unique") {
		t.Fatalf("the annotation must say what was removed, got %q", annotations[0].Before)
	}
}

func TestPIPE149d_AnAssertionLeftBindingNothingIsDropped(t *testing.T) {
	obligations, artifacts := verificationUniverse()
	answer := verificationPhaseAnswer{ContractAssertions: []verificationContractAssertionAnswer{
		assertion("verify-good", []string{"architecture-obligation-program"}, []string{"component-store"}),
		assertion("verify-phantom", []string{"obligation-that-never-was"}, []string{"component-store"}),
	}}
	normalized, annotations := normalizeVerificationAssertions(answer, obligations, artifacts)
	got := assertionIDs(normalized)
	if len(got) != 1 || got[0] != "verify-good" {
		t.Fatalf("only the bound assertion may survive, got %v", got)
	}
	if len(annotations) != 1 || annotations[0].Gate != "verification-assertion-unbound" {
		t.Fatalf("the drop must be recorded, got %+v", annotations)
	}
	if annotations[0].Class != interfaceGateAdvisoryAnnotate {
		t.Fatalf("a dropped assertion is advisory, got %q", annotations[0].Class)
	}
}

// Pruning must never invent a binding, and must never promote an assertion to
// cover an obligation the model did not name.
func TestPIPE149d_PruningNeverAddsABinding(t *testing.T) {
	obligations, artifacts := verificationUniverse()
	answer := verificationPhaseAnswer{ContractAssertions: []verificationContractAssertionAnswer{
		assertion("verify-store", []string{"architecture-obligation-program", "ghost"}, []string{"component-store"}),
	}}
	normalized, _ := normalizeVerificationAssertions(answer, obligations, artifacts)
	got := normalized.ContractAssertions[0].ObligationIDs
	if len(got) != 1 || got[0] != "architecture-obligation-program" {
		t.Fatalf("pruning must only remove, got %v", got)
	}
}

// PIPE-149d's other half: under-coverage is accepted, and recorded.
func TestPIPE149d_UnderCoverageIsAnnotatedRatherThanRefused(t *testing.T) {
	assertions := []planning.VerificationContractAssertion{{
		ID: "verify-store", ObligationIDs: []string{"architecture-obligation-program"},
	}}
	input := []string{
		"architecture-obligation-program",
		"behavior-obligation-program",
		"semantics-obligation-program",
	}
	annotations := annotateVerificationCoverageShortfall("verification-properties-r7", assertions, input)
	if len(annotations) != 1 {
		t.Fatalf("a shortfall must produce exactly one annotation, got %+v", annotations)
	}
	if annotations[0].After != "behavior-obligation-program,semantics-obligation-program" {
		t.Fatalf("the annotation must name every uncovered obligation in order, got %q", annotations[0].After)
	}
	if annotations[0].Class != interfaceGateAdvisoryAnnotate {
		t.Fatalf("a shortfall is advisory, got %q", annotations[0].Class)
	}
}

func TestPIPE149d_TotalCoverageIsNotAnnotated(t *testing.T) {
	assertions := []planning.VerificationContractAssertion{{
		ID:            "verify-all",
		ObligationIDs: []string{"architecture-obligation-program", "behavior-obligation-program"},
	}}
	input := []string{"architecture-obligation-program", "behavior-obligation-program"}
	if got := annotateVerificationCoverageShortfall("node", assertions, input); len(got) != 0 {
		t.Fatalf("a complete plan must produce no shortfall annotation, got %+v", got)
	}
}
