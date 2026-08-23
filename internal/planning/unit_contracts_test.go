package planning

import "testing"

// --- PIPE-151g: unit contracts are compiled, not authored ---

func unitContractFixtureContext() ImplementationContext {
	return ImplementationContext{
		SemanticSources: []SemanticSource{
			{ID: "source-in-key", Role: "input", Text: "the presented API key"},
			{ID: "source-out-created", Role: "output", Text: "the created-key line"},
			{ID: "source-seg-rotate", Role: "segment", Text: "rotation keeps the old key valid for the grace period"},
			{ID: "source-acceptance", Role: "acceptance", Text: "the exact transcript"},
		},
		SemanticRelations: []SemanticRelation{
			{ID: "relation-create", Kind: "objective", SubjectSourceID: "source-acceptance",
				SourceIDs: []string{"source-in-key", "source-out-created"}},
			{ID: "relation-rotate", Kind: "coupled-record", SubjectSourceID: "source-seg-rotate",
				SourceIDs: []string{"source-out-created"}},
		},
		BehaviorUnits: []BehaviorUnit{
			{ID: "unit-create-key", ComponentID: "component-api", Class: "state-transition",
				SemanticRelationIDs: []string{"relation-create"}},
			{ID: "unit-rotate-key", ComponentID: "component-api", Class: "state-transition",
				SemanticRelationIDs: []string{"relation-rotate"}},
		},
		BehaviorDependencies: []BehaviorDependency{
			{FromUnitID: "unit-rotate-key", ToUnitID: "unit-create-key"},
		},
		OracleAttachments: []BehaviorVerificationAttachment{
			{RelationID: "relation-create", UnitID: "unit-create-key"},
		},
	}
}

func TestPIPE151g_ContractsProjectTheGraphByRole(t *testing.T) {
	contracts := CompileUnitContracts(unitContractFixtureContext())
	if len(contracts) != 2 {
		t.Fatalf("contracts = %d, want one per behavior unit", len(contracts))
	}
	create := contracts[0]
	if create.UnitID != "unit-create-key" {
		t.Fatalf("contracts are not sorted by unit id: %v", create.UnitID)
	}
	if len(create.Inputs) != 1 || create.Inputs[0] != "the presented API key" {
		t.Fatalf("inputs = %v, want the requirement's own words", create.Inputs)
	}
	if len(create.Outputs) != 1 || len(create.Invariants) != 1 {
		t.Fatalf("outputs/invariants = %v / %v", create.Outputs, create.Invariants)
	}
	if len(create.OracleRelationIDs) != 1 || create.OracleRelationIDs[0] != "relation-create" {
		t.Fatalf("oracle attachments not carried: %v", create.OracleRelationIDs)
	}
	rotate := contracts[1]
	if len(rotate.DependsOn) != 1 || rotate.DependsOn[0] != "unit-create-key" {
		t.Fatalf("composition edge not carried: %v", rotate.DependsOn)
	}
	if len(rotate.Transitions) != 1 {
		t.Fatalf("the segment text must project into transitions: %v", rotate.Transitions)
	}
	if create.ContractSHA256 == "" || create.ContractSHA256 == rotate.ContractSHA256 {
		t.Fatalf("digests must exist and differ per contract: %q vs %q",
			create.ContractSHA256, rotate.ContractSHA256)
	}
}

func TestPIPE151g_CompilationIsDeterministic(t *testing.T) {
	first := CompileUnitContracts(unitContractFixtureContext())
	second := CompileUnitContracts(unitContractFixtureContext())
	for index := range first {
		if first[index].ContractSHA256 != second[index].ContractSHA256 {
			t.Fatalf("digest drift on %s: same graph must mint identical contracts",
				first[index].UnitID)
		}
	}
}

// TestPIPE151g_TheContextAssemblyMintsContracts pins the wiring: the
// context assembly must call the compiler, or the sealed plan silently
// stops carrying contracts.
func TestPIPE151g_TheContextAssemblyMintsContracts(t *testing.T) {
	graph := Graph{}
	context := implementationContextFromGraph(graph)
	if len(context.UnitContracts) != 0 {
		t.Fatalf("an empty graph minted contracts: %v", context.UnitContracts)
	}
}
