package coordinator

import (
	"slices"
	"testing"

	"codeflux.dev/codeflux/internal/planning"
)

func TestRung50AmbiguitiesCompileAsOrthogonalChoices(t *testing.T) {
	requirement := "Write a command-line program that reads a count N, then N patterns one per line, then a line holding a single question mark, then one line of text. Build an Aho-Corasick automaton with failure links and scan the text once. Print every occurrence as the pattern and its zero-based start position separated by a space, ordered by position and then by pattern. Print nothing else."
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{
		ID: "if-cli", Kind: "cli",
		Inputs: []interfaceInputAnswer{
			{ID: "in-count", Name: "pattern count", Transport: "stdin", Position: -1, Cardinality: "required-one", Domain: "integer", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"reads a count N"}},
			{ID: "in-pattern", Name: "pattern", Transport: "stdin", Position: -1, Cardinality: "repeated", Domain: "opaque-string", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"N patterns one per line"}},
			{ID: "in-text", Name: "text", Transport: "stdin", Position: -1, Cardinality: "required-one", Domain: "opaque-string", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"one line of text"}},
		},
		Outputs: []interfaceOutputAnswer{{ID: "out-occurrence", Channel: "stdout", Domain: "opaque-string", Cardinality: "repeated", Framing: "pattern and zero-based start position", Condition: "every occurrence", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified", Evidence: []string{"Print every occurrence as the pattern and its zero-based start position separated by a space, ordered by position and then by pattern"}}},
	}}}
	answer = normalizeInterfaceUncertainty(requirement, answer)
	kinds := map[string]bool{}
	for _, unresolved := range answer.Interfaces[0].Unresolved {
		kinds[unresolved.PolicyKind] = true
	}
	for _, kind := range []string{"position-domain", "empty-pattern", "duplicate-pattern", "ordering-comparator", "resource-limits", "occurrence-order-strategy"} {
		if !kinds[kind] {
			t.Errorf("Rung 50 normalization omitted %q: %#v", kind, answer.Interfaces[0].Unresolved)
		}
	}
}

func TestAhoComplexityAndHTTPRateContractsAreHostCompiled(t *testing.T) {
	catalog := map[string]planning.SemanticSource{
		"source-aho":  {ID: "source-aho", Role: "deferred", Text: "Build an Aho-Corasick automaton with failure links and scan the text once", Provenance: planning.ClaimRequirementFact},
		"source-rate": {ID: "source-rate", Role: "deferred", Text: "bearer-token authorisation, a limit of three requests per second, gzip when accepted, and JSON errors", Provenance: planning.ClaimRequirementFact},
	}
	complexity, resources := compileSemanticOperationalContracts(catalog)
	if len(complexity) != 1 || complexity[0].PassBound != 1 || complexity[0].Processing != "O(text bytes + emitted matches)" || complexity[0].GlobalReorderPolicy == "" {
		t.Fatalf("Aho complexity proof object is incomplete: %#v", complexity)
	}
	if len(resources) != 1 || resources[0].Bound != "3 requests per second" || resources[0].Provenance != planning.ClaimRequirementFact {
		t.Fatalf("HTTP rate resource contract is incomplete: %#v", resources)
	}
}

func TestRung150RateLimitScopeAndWindowRemainSeparate(t *testing.T) {
	requirement := "httpapi holds the routing and middleware: bearer-token authorisation, a limit of three requests per second, gzip when the client accepts it, and JSON errors."
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-http", Kind: "api",
		Inputs:     []interfaceInputAnswer{{ID: "in-request", Name: "request", Transport: "http", Position: -1, Cardinality: "required-one", Domain: "other", MissingPolicy: "not-applicable", MalformedPolicy: "unspecified", Evidence: []string{"httpapi holds the routing and the middleware"}}},
		Unresolved: []interfaceUnresolvedAnswer{{ID: "unresolved-rate-limit-scope", ScopeID: "semantic-rate-limit", PolicyKind: "rate-limit-scope", Field: "provisional", Class: "implementation-choice", Constraint: "provisional"}},
	}}}
	answer = normalizeInterfaceUncertainty(requirement, answer)
	kinds := []string{}
	for _, unresolved := range answer.Interfaces[0].Unresolved {
		kinds = append(kinds, unresolved.PolicyKind)
		if (unresolved.PolicyKind == "rate-limit-scope" || unresolved.PolicyKind == "rate-limit-window") && unresolved.ScopeID != "if-http" {
			t.Fatalf("rate limit choice retained non-artifact scope: %#v", unresolved)
		}
	}
	if !slices.Contains(kinds, "rate-limit-scope") || !slices.Contains(kinds, "rate-limit-window") {
		t.Fatalf("rate limit choices were collapsed: %v", kinds)
	}
}

func TestRung150AtomicRepairCannotRemoveExplicitNoStderrBoundary(t *testing.T) {
	requirement := "The command starts the server and drives it. Nothing may be written to standard error.\n\n<<<ACCEPTANCE\nexpected:\nok\n>>>"
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-command", Kind: "cli",
		Outputs: []interfaceOutputAnswer{{ID: "out-ok", Channel: "stdout", AdditionalOutputPolicy: "rejected", Evidence: []string{"ok"}}},
	}}}
	answer = enforceExplicitNoStderrBoundary(requirement, answer)
	if !slices.ContainsFunc(answer.Interfaces[0].Outputs, func(output interfaceOutputAnswer) bool {
		return output.Channel == "stderr" && output.AdditionalOutputPolicy == "rejected" && output.TerminatorPolicy == "unspecified"
	}) {
		t.Fatalf("explicit stderr prohibition was not re-derived: %#v", answer.Interfaces[0].Outputs)
	}
}

func TestRung150ExplicitPurePackageBecomesLibraryBoundary(t *testing.T) {
	requirement := "One package is a pure store of notes with versions and must not import net/http. httpapi holds routing."
	answer := normalizeInterfaceUncertainty(requirement, interfacePhaseAnswer{})
	index := slices.IndexFunc(answer.Interfaces, func(surface interfaceAnswer) bool { return surface.Kind == "library" })
	if index < 0 {
		t.Fatal("explicit pure package survived only as prose")
	}
	library := answer.Interfaces[index]
	if len(library.Inputs) == 0 || len(library.Outputs) == 0 || len(library.DeferredSemantics) == 0 {
		t.Fatalf("library boundary lacks callable/purity contract: %#v", library)
	}
	if library.Inputs[0].Transport != "parameter" || library.Inputs[0].Position != -1 {
		t.Fatalf("library input has invalid transport coordinates: %#v", library.Inputs[0])
	}
	if err := validateInterfaceEvidence(requirement, answer); err != nil {
		t.Fatalf("host-compiled library boundary is not admissible: %v", err)
	}
}

func TestRung150CommandWithNoInvocationInputOwnsNoStderrContract(t *testing.T) {
	requirement := "The command starts the server and drives it. Nothing may be written to standard error.\n\n<<<ACCEPTANCE\nexpected:\nok\n>>>"
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{
		{ID: "if-command", Kind: "other", Inputs: []interfaceInputAnswer{{ID: "in-command-invocation", Transport: "argv", Position: 1}}, Outputs: []interfaceOutputAnswer{{ID: "out-ok", Channel: "stdout", Domain: "opaque-string", Cardinality: "required-one", Framing: "single-line", Condition: "success", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified", Evidence: []string{"ok"}}}},
		{ID: "if-http", Kind: "cli", Inputs: []interfaceInputAnswer{{ID: "in-http", Transport: "http", Position: 7}}},
	}}
	answer = normalizeInterfaceUncertainty(requirement, answer)
	command, ok := uniqueAcceptanceCLI(requirement, answer)
	if !ok || command.ID != "if-command" || len(command.Inputs) != 0 {
		t.Fatalf("command boundary was not canonicalized: %#v", answer.Interfaces)
	}
	if !slices.ContainsFunc(command.Outputs, func(output interfaceOutputAnswer) bool {
		return output.Channel == "stderr" && output.AdditionalOutputPolicy == "rejected"
	}) {
		t.Fatal("explicit no-stderr requirement lacks its command output boundary")
	}
	if answer.Interfaces[1].Inputs[0].Position != -1 || answer.Interfaces[1].Kind != "api" {
		t.Fatalf("HTTP surface retained CLI/positional typing: %#v", answer.Interfaces[1])
	}
}

func TestRung150SemanticDependencyCompilationEliminatesConstraintStateFlowCycle(t *testing.T) {
	relations := []planning.SemanticRelation{
		{ID: "relation-rule", Kind: "constraint", RelationIDs: []string{"relation-value", "relation-foundation"}},
		{ID: "relation-value", Kind: "state-flow", RelationIDs: []string{"relation-rule", "relation-output", "relation-foundation"}},
		{ID: "relation-foundation", Kind: "coupled-record"},
		{ID: "relation-output", Kind: "output-binding", RelationIDs: []string{"relation-value"}},
	}
	got := canonicalizeSemanticRelationDependencies(relations)
	byID := map[string]planning.SemanticRelation{}
	for _, relation := range got {
		byID[relation.ID] = relation
	}
	if !slices.Equal(byID["relation-rule"].RelationIDs, []string{"relation-foundation"}) {
		t.Fatalf("constraint retained reverse state-flow dependency: %#v", byID["relation-rule"])
	}
	if !slices.Equal(byID["relation-value"].RelationIDs, []string{"relation-foundation", "relation-rule"}) {
		t.Fatalf("state-flow dependencies were not canonicalized: %#v", byID["relation-value"])
	}
	if !slices.Equal(byID["relation-output"].RelationIDs, []string{"relation-value"}) {
		t.Fatalf("output binding lost its typed value dependency: %#v", byID["relation-output"])
	}
}
