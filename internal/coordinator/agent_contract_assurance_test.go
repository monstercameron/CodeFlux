package coordinator

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/planning"
)

func TestDecisionTelemetryDoesNotPromoteIncompleteContracts(t *testing.T) {
	decision := stageDecisionTelemetry(pipeline.StageContracts,
		pipeline.StateSatisfied, "agreement held", map[string]any{
			"implementation_agreement_checked": true,
			"task_intent_consistency":          "not-checked",
			"semantic_completeness":            "not-checked",
			"declared_count":                   2,
			"undeclared_count":                 2,
		}, "terra-low")
	if decision.AssuranceStrength != "closure" {
		t.Fatalf("incomplete contract assurance = %q", decision.AssuranceStrength)
	}
	if decision.Claims[0] != "stage:contracts:implementation-agreement" {
		t.Fatalf("contract claim overstates its scope: %v", decision.Claims)
	}
	breadth := decision.Reproducibility["evidence_breadth"].(map[string]any)
	if breadth["semantic_completeness"] != "not-checked" {
		t.Fatalf("completeness qualification disappeared: %v", breadth)
	}
}

func TestReviewedFileOwnershipDoesNotMasqueradeAsFunctionSemanticIdentity(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod":   "module codeflux.test/contract-binding\n\ngo 1.26.0\n",
		"value.go": "package value\nfunc Read(value int) int { return value }\n",
	})
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatal(err)
	}
	plan := &planning.CompiledPlan{
		GraphID: "planning-task-run", GraphRevision: 7,
		Units: []planning.ExecutionUnit{{
			ID: "unit-value", Path: "value.go",
			ObligationIDs:   []string{"obligation-read"},
			VerificationIDs: []string{"verification-read"},
		}},
	}
	if _, err := deriveAtomDocumentationFromPlan(worktree, functions, plan); err != nil {
		t.Fatal(err)
	}
	outcome := describeContracts(worktree)
	if !outcome.Held {
		t.Fatalf("contract fixture failed: %s", outcome.Detail)
	}
	if got := outcome.Evidence["planning_semantic_binding"]; got != "unbound" {
		t.Fatalf("file ownership was laundered into semantic identity: %v", got)
	}
	contracts := outcome.Evidence["contracts"].(map[string]any)
	read := contracts["Read"].(map[string]any)
	if binding := read["planning_execution_file_binding"]; binding != nil {
		t.Fatalf("file ownership entered function semantics: %v", binding)
	}
}

func TestContractRepairShowsTheExactAcceptedSchema(t *testing.T) {
	instruction := contractRepairInstruction(stageOutcome{
		Detail: "run has no source-declared semantic contract",
		Evidence: map[string]any{
			"required_undeclared": []string{"run"},
		},
	}, true)
	for _, required := range []string{
		"//codeflux:atom", "Purpose:", "Effects:",
		"Complexity and limits:", "Retrieval concepts:",
		"do not invent extra field labels",
	} {
		if !strings.Contains(instruction, required) {
			t.Fatalf("contract repair omitted %q:\n%s", required, instruction)
		}
	}
}

func TestContractEvidenceDoesNotClaimAnUnmappedPlanningBinding(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod":   "module codeflux.test/contract-binding\n\ngo 1.26.0\n",
		"value.go": "package value\nfunc Read(value int) int { return value }\n",
	})
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := deriveAtomDocumentation(worktree, functions); err != nil {
		t.Fatal(err)
	}
	outcome := describeContracts(worktree)
	if !outcome.Held {
		t.Fatalf("contract fixture failed: %s", outcome.Detail)
	}
	if got := outcome.Evidence["planning_semantic_binding"]; got != "unbound" {
		t.Fatalf("unmapped planning semantics reported as %v", got)
	}
	if outcome.Evidence["task_intent_consistency"] != "not-checked" ||
		outcome.Evidence["semantic_completeness"] != "not-checked" {
		t.Fatalf("source contract inherited whole-plan assurance: %v", outcome.Evidence)
	}
}

func TestReviewedBehaviorUnitsBindExactlyOnceToDeclarations(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/behavior-binding\n\ngo 1.26.0\n",
		"value.go": `package value
// codeflux:behavior-unit unit-parse
func Parse(value int) int { return value }
// codeflux:behavior-unit unit-compute
func Compute(value int) int { return value + 1 }
`,
	})
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := deriveAtomDocumentation(worktree, functions); err != nil {
		t.Fatal(err)
	}
	plan := &planning.CompiledPlan{Units: []planning.ExecutionUnit{{Path: "value.go", Role: planning.FileProductionSource}}, Implementation: planning.ImplementationContext{
		BehaviorUnits: []planning.BehaviorUnit{{ID: "unit-parse"}, {ID: "unit-compute"}},
	}}
	outcome := describeContractsWithPlan(worktree, plan)
	if !outcome.Held {
		t.Fatalf("exact declaration binding failed: %s", outcome.Detail)
	}
	if got := outcome.Evidence["planning_semantic_binding"]; got != "reviewed-behavior-unit-production-declaration-binding/v1" {
		t.Fatalf("binding = %v", got)
	}
}

func TestReviewedBehaviorUnitBindingRejectsMissingDuplicateAndUnknown(t *testing.T) {
	functions := []producedFunction{
		{Name: "First", File: "main.go", PlanningBehaviorUnitIDs: []string{"unit-a", "unit-foreign"}},
		{Name: "Second", File: "main.go", PlanningBehaviorUnitIDs: []string{"unit-a"}},
	}
	plan := &planning.CompiledPlan{Units: []planning.ExecutionUnit{{Path: "main.go", Role: planning.FileProductionSource}}, Implementation: planning.ImplementationContext{
		BehaviorUnits: []planning.BehaviorUnit{{ID: "unit-a"}, {ID: "unit-b"}},
	}}
	state, problems := planningDeclarationBinding(functions, nil, plan)
	if state != "invalid-reviewed-behavior-unit-declaration-binding/v1" {
		t.Fatalf("state = %q", state)
	}
	joined := strings.Join(problems, "\n")
	for _, want := range []string{"duplicate unit-a", "missing unit-b", "unknown unit-foreign"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("problems omitted %q: %v", want, problems)
		}
	}
}

func TestReviewedBehaviorUnitBindingRejectsTestAndUnownedFileMarkers(t *testing.T) {
	plan := &planning.CompiledPlan{
		Units: []planning.ExecutionUnit{
			{Path: "main.go", Role: planning.FileProductionSource},
			{Path: "main_test.go", Role: planning.FileTestSource},
		},
		Implementation: planning.ImplementationContext{BehaviorUnits: []planning.BehaviorUnit{{ID: "unit-run"}}},
	}
	for _, fixture := range []producedFunction{
		{Name: "TestRun", File: "main_test.go", IsTest: true, PlanningBehaviorUnitIDs: []string{"unit-run"}},
		{Name: "helper", File: "extra.go", PlanningBehaviorUnitIDs: []string{"unit-run"}},
	} {
		state, problems := planningDeclarationBinding([]producedFunction{fixture}, nil, plan)
		if state != "invalid-reviewed-behavior-unit-declaration-binding/v1" ||
			!strings.Contains(strings.Join(problems, "\n"), "ineligible owner") {
			t.Fatalf("fixture %+v accepted: state=%s problems=%v", fixture, state, problems)
		}
	}
	state, problems := planningDeclarationBinding([]producedFunction{{
		Name: "run", File: "main.go", PlanningBehaviorUnitIDs: []string{"unit-run"},
	}}, nil, plan)
	if state != "reviewed-behavior-unit-production-declaration-binding/v1" || len(problems) != 0 {
		t.Fatalf("exact production owner rejected: state=%s problems=%v", state, problems)
	}
}

// TestReviewedBehaviorUnitBindingAcceptsNamedTypeOwners pins type
// declarations as eligible owners. A reviewed component like a domain record
// IS a type; demanding a function owner forced rung 144's model to decline
// fifteen explicit instructions to hang a domain identity on the nearest
// function, and the run burned a window on a binding that was semantically
// right and mechanically invisible.
func TestReviewedBehaviorUnitBindingAcceptsNamedTypeOwners(t *testing.T) {
	plan := &planning.CompiledPlan{
		Units: []planning.ExecutionUnit{{Path: "main.go", Role: planning.FileProductionSource}},
		Implementation: planning.ImplementationContext{BehaviorUnits: []planning.BehaviorUnit{
			{ID: "unit-domain"}, {ID: "unit-output"},
		}},
	}
	state, problems := planningDeclarationBinding(
		[]producedFunction{{Name: "run", File: "main.go", PlanningBehaviorUnitIDs: []string{"unit-output"}}},
		[]typeDeclarationBinding{{File: "main.go", Name: "Event", IDs: []string{"unit-domain"}}},
		plan)
	if state != "reviewed-behavior-unit-production-declaration-binding/v1" || len(problems) != 0 {
		t.Fatalf("type-owned binding rejected: state=%s problems=%v", state, problems)
	}
	// A type in a non-production file is as ineligible as a function there.
	state, problems = planningDeclarationBinding(nil,
		[]typeDeclarationBinding{{File: "extra.go", Name: "Event", IDs: []string{"unit-domain"}}},
		plan)
	if state != "invalid-reviewed-behavior-unit-declaration-binding/v1" ||
		!strings.Contains(strings.Join(problems, "\n"), "ineligible owner") {
		t.Fatalf("non-production type owner accepted: state=%s problems=%v", state, problems)
	}
}

// TestTypeBehaviorUnitBindingsReadsRealSource proves the worktree scan finds
// a marker on the ordinary single-spec `type X struct` shape, where the doc
// group hangs on the GenDecl, and ignores test files.
func TestTypeBehaviorUnitBindingsReadsRealSource(t *testing.T) {
	worktree := t.TempDir()
	source := "package main\n\n" +
		"//codeflux:behavior-unit unit-domain\n" +
		"// Event identifies a delivered event.\n" +
		"type Event struct{}\n"
	if err := os.WriteFile(filepath.Join(worktree, "main.go"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worktree, "main_test.go"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	bindings := typeBehaviorUnitBindings(worktree, []string{"main.go", "main_test.go"})
	if len(bindings) != 1 || bindings[0].Name != "Event" ||
		len(bindings[0].IDs) != 1 || bindings[0].IDs[0] != "unit-domain" {
		t.Fatalf("bindings = %+v, want Event bound to unit-domain from main.go only", bindings)
	}
}

func TestCompiledExecutionRequiresExactBehaviorUnitMarkers(t *testing.T) {
	plan := planning.CompiledPlan{GraphID: "graph", GraphRevision: 3,
		Units:          []planning.ExecutionUnit{{ID: "prod", Path: "main.go", Role: planning.FileProductionSource}},
		Implementation: planning.ImplementationContext{BehaviorUnits: []planning.BehaviorUnit{{ID: "unit-output"}, {ID: "unit-input"}}},
	}
	steps := executionStepsFromCompiledPlan(plan)
	if len(steps) < 1 {
		t.Fatal("compiled execution has no production step")
	}
	for _, want := range []string{"//codeflux:behavior-unit <id>", "unit-input, unit-output"} {
		if !strings.Contains(steps[0].SummaryRedacted, want) {
			t.Fatalf("production step omitted %q: %s", want, steps[0].SummaryRedacted)
		}
	}
}
