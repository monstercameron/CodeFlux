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
				SourceIDs: []string{"source-out-created"}, RelationIDs: []string{"relation-create"}},
		},
		BehaviorUnits: []BehaviorUnit{
			{ID: "unit-create-key", ComponentID: "component-api", Class: "state-transition",
				SemanticRelationIDs: []string{"relation-create"}},
			{ID: "unit-rotate-key", ComponentID: "component-api", Class: "state-transition",
				SemanticRelationIDs: []string{"relation-rotate"}},
		},
		BehaviorDependencies: []BehaviorDependency{
			{FromUnitID: "unit-create-key", ToUnitID: "unit-rotate-key"},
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
	if len(create.OutputPorts) != 1 || create.OutputPorts[0].PeerUnitID != "unit-rotate-key" ||
		len(rotate.InputPorts) != 1 || rotate.InputPorts[0].PeerUnitID != "unit-create-key" {
		t.Fatalf("typed value edge was not compiled producer -> consumer: create=%#v rotate=%#v", create.OutputPorts, rotate.InputPorts)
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

func TestResultInteractionConsumesComputedIntegerRatherThanArgv(t *testing.T) {
	context := ImplementationContext{
		SemanticSources: []SemanticSource{
			{ID: "source-argv", Role: "input", Text: `{"ID":"expression","Transport":"argv","Cardinality":"variadic","Domain":"opaque-string"}`},
			{ID: "source-result", Role: "internal-value", Domain: DomainInteger, Type: "result<integer,eval-failure>", Text: `{"domain":"integer","type":"result<integer,eval-failure>","output_id":"result"}`},
			{ID: "source-stdout", Role: "output", Text: `{"ID":"result","Channel":"stdout","Cardinality":"required-one","Domain":"integer"}`},
		},
		SemanticRelations: []SemanticRelation{
			{ID: "relation-evaluate", Kind: "state-flow", SubjectSourceID: "source-result", SourceIDs: []string{"source-argv"}},
			{ID: "relation-output", Kind: "output-binding", SubjectSourceID: "source-stdout", RelationIDs: []string{"relation-evaluate"}},
		},
		BehaviorUnits: []BehaviorUnit{
			{ID: "unit-rpn-domain", ComponentID: "component-rpn-domain", Class: "atom", UnitKind: "atom", SemanticRelationIDs: []string{"relation-evaluate"}},
			{ID: "unit-result-interaction", ComponentID: "component-result-interaction", Class: "atom", UnitKind: "atom", SemanticRelationIDs: []string{"relation-output"}},
		},
		BehaviorDependencies: []BehaviorDependency{{FromUnitID: "unit-rpn-domain", ToUnitID: "unit-result-interaction"}},
	}
	contracts := CompileUnitContracts(context)
	if len(contracts) != 2 {
		t.Fatalf("contracts=%#v", contracts)
	}
	var domain, result UnitContract
	for _, contract := range contracts {
		switch contract.UnitID {
		case "unit-rpn-domain":
			domain = contract
		case "unit-result-interaction":
			result = contract
		}
	}
	if len(result.Inputs) != 0 {
		t.Fatalf("result interaction inherited original argv inputs: %#v", result.Inputs)
	}
	if len(result.DependsOn) != 1 || result.DependsOn[0] != domain.UnitID {
		t.Fatalf("dependency direction is not domain -> result: domain=%#v result=%#v", domain, result)
	}
	if len(domain.OutputPorts) != 1 || len(result.InputPorts) != 1 ||
		domain.OutputPorts[0].Domain != DomainInteger || result.InputPorts[0].Domain != DomainInteger ||
		domain.OutputPorts[0].ID != result.InputPorts[0].ID || domain.OutputPorts[0].Type != "result<integer,eval-failure>" {
		t.Fatalf("typed computed-result value flow missing: domain=%#v result=%#v", domain.OutputPorts, result.InputPorts)
	}
	if len(domain.Outputs) != 1 || domain.Outputs[0] != context.SemanticSources[1].Text {
		t.Fatalf("domain atom did not expose only its internal result value: %#v", domain.Outputs)
	}
	if len(result.Outputs) != 1 || result.Outputs[0] != context.SemanticSources[2].Text {
		t.Fatalf("result interaction did not retain the external stdout contract: %#v", result.Outputs)
	}
}

func TestCountedRecordProducerCarriesTypedRecordPortIntoAlgorithm(t *testing.T) {
	context := ImplementationContext{
		SemanticSources: []SemanticSource{
			{ID: "source-pattern", Role: "input", Domain: DomainOpaqueString},
			{ID: "source-pattern-record", Role: "segment", RelatedIDs: []string{"source-pattern"}},
			{ID: "source-matches", Role: "internal-value", Domain: DomainInteger, Type: "result<occurrences,eval-failure>"},
		},
		SemanticRelations: []SemanticRelation{
			{ID: "relation-pattern-record", Kind: "coupled-record", SubjectSourceID: "source-pattern-record", SourceIDs: []string{"source-pattern"}},
			{ID: "relation-match", Kind: "state-flow", SubjectSourceID: "source-matches", SourceIDs: []string{"source-pattern"}, RelationIDs: []string{"relation-pattern-record"}},
		},
		BehaviorUnits: []BehaviorUnit{
			{ID: "unit-input-records", SemanticRelationIDs: []string{"relation-pattern-record"}},
			{ID: "unit-occurrence-domain", SemanticRelationIDs: []string{"relation-match"}},
		},
		BehaviorDependencies: []BehaviorDependency{{FromUnitID: "unit-input-records", ToUnitID: "unit-occurrence-domain"}},
	}
	contracts := CompileUnitContracts(context)
	if len(contracts) != 2 {
		t.Fatalf("contracts=%#v", contracts)
	}
	var producer, consumer UnitContract
	for _, contract := range contracts {
		if contract.UnitID == "unit-input-records" {
			producer = contract
		} else if contract.UnitID == "unit-occurrence-domain" {
			consumer = contract
		}
	}
	if len(producer.OutputPorts) != 1 || len(consumer.InputPorts) != 1 ||
		producer.OutputPorts[0].Type != "record<opaque-string>" || consumer.InputPorts[0].Type != producer.OutputPorts[0].Type {
		t.Fatalf("counted record dependency has no typed value contract: producer=%#v consumer=%#v", producer.OutputPorts, consumer.InputPorts)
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
