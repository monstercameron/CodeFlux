package coordinator

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/storage"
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

func TestRung150RepairSynthesizedOutputEvidenceIsHostBound(t *testing.T) {
	requirement := "Write a program in the module codeflux.test/workspace. The layout is yours: nothing here names a file, a package or a function, and how the work is grouped is part of what is being asked for. One package is a pure store of notes with versions and must not import net/http. httpapi holds the routing and the middleware: bearer-token authorisation, a limit of three requests per second, gzip when the client accepts it, and JSON errors. A test exercises the routes with net/http/httptest rather than a real port. The command starts the server on 127.0.0.1 on a port the operating system chooses and drives it: a GET without a token, a POST creating the note ann with a token, a GET of that note, a PUT with a stale If-Match, a PUT with the current one, enough further requests to be rate-limited, and a GET accepting gzip. Print for them in that order the status and body of the refused GET, the status and new id, the status and name, the status and the word conflict, the status and the new version, the status alone for the refusal, and the content encoding with the status. Then shut down gracefully and print 'shutdown complete'. Nothing may be written to standard error.\n\n<<<ACCEPTANCE\nexpected:\n401 missing token\n201 1\n200 ann\n409 conflict\n200 2\n429\ngzip 200\nshutdown complete\n>>>"
	driveClause := "The command starts the server on 127.0.0.1 on a port the operating system chooses and drives it: a GET without a token, a POST creating the note ann with a token, a GET of that note, a PUT with a stale If-Match, a PUT with the current one, enough further requests to be rate-limited, and a GET accepting gzip."
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-command", Kind: "cli",
		Outputs: []interfaceOutputAnswer{
			// The exact r8 inventions, verbatim from the retained stopped-run
			// report: an exact span extended with invented outcome prose, and
			// two splices of the enumerating clause's prefix onto later list
			// members.
			{ID: "out-refused-get", Channel: "stdout", Domain: "opaque-string", Cardinality: "required-one", Framing: "single-line", Condition: "refused GET", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified", Evidence: []string{"GET without a token produces `401 missing token`."}},
			{ID: "out-created-id", Channel: "stdout", Domain: "opaque-string", Cardinality: "required-one", Framing: "single-line", Condition: "created note", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified", Evidence: []string{"Print for them in that order the status and new id"}},
			{ID: "out-note-name", Channel: "stdout", Domain: "opaque-string", Cardinality: "required-one", Framing: "single-line", Condition: "note read", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified", Evidence: []string{"Print for them in that order the status and name"}},
			{ID: "out-shutdown", Channel: "stdout", Domain: "opaque-string", Cardinality: "required-one", Framing: "single-line", Condition: "shutdown", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified", Evidence: []string{"print 'shutdown complete'"}},
			{ID: "out-stderr", Channel: "stderr", Domain: "opaque-string", Cardinality: "required-one", Framing: "prohibited", Condition: "never", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified", Evidence: []string{"Nothing may be written to standard error"}},
		},
	}}}
	answer, annotations := normalizeSynthesizedInterfaceEvidence(requirement, answer)
	outputs := answer.Interfaces[0].Outputs
	if outputs[0].Evidence[0] != "GET without a token" || !slices.Contains(outputs[0].Evidence, driveClause) {
		t.Fatalf("invented outcome prose was not cut at its exact span and bound to the enumerating clause: %#v", outputs[0].Evidence)
	}
	if !slices.Contains(outputs[0].Evidence, "401 missing token") {
		t.Fatalf("the owning output lost its exact acceptance record: %#v", outputs[0].Evidence)
	}
	if outputs[1].Evidence[0] != "Print for them in that order the status and body of the refused GET, the status and new id" {
		t.Fatalf("spliced new-id evidence was not widened to its contiguous covering span: %#v", outputs[1].Evidence)
	}
	if outputs[2].Evidence[0] != "Print for them in that order the status and body of the refused GET, the status and new id, the status and name" {
		t.Fatalf("spliced name evidence was not widened to its contiguous covering span: %#v", outputs[2].Evidence)
	}
	if outputs[1].Evidence[0] == outputs[2].Evidence[0] {
		t.Fatal("per-output ownership collapsed: both records ground on one identical fragment")
	}
	if len(outputs[3].Evidence) != 1 || outputs[3].Evidence[0] != "print 'shutdown complete'" {
		t.Fatalf("already-exact evidence was rewritten: %#v", outputs[3].Evidence)
	}
	if err := validateInterfaceEvidence(requirement, answer); err != nil {
		t.Fatalf("host-bound repair evidence is not admissible: %v", err)
	}
	if len(annotations) != 3 {
		t.Fatalf("expected one mechanical annotation per rebound fragment: %#v", annotations)
	}
	for _, annotation := range annotations {
		if annotation.Gate != "repair-evidence-binding" || annotation.Class != interfaceGateMechanicalCorrectable {
			t.Fatalf("rebinding must be recorded as a mechanical correction: %#v", annotation)
		}
	}
}

func TestRung150RepairEvidenceWithNoRequirementSpanStaysRefused(t *testing.T) {
	requirement := "Print for them in that order the status and body of the refused GET, the status and new id. Nothing may be written to standard error."
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-command", Kind: "cli",
		Outputs: []interfaceOutputAnswer{{ID: "out-invented", Channel: "stdout", Domain: "opaque-string", Cardinality: "required-one", Framing: "single-line", Condition: "invented", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified", Evidence: []string{"The service must be resilient and observable."}}},
	}}}
	answer, annotations := normalizeSynthesizedInterfaceEvidence(requirement, answer)
	if len(annotations) != 0 || answer.Interfaces[0].Outputs[0].Evidence[0] != "The service must be resilient and observable." {
		t.Fatalf("pure invention was laundered instead of left for the exact-fragment gate: %#v", answer.Interfaces[0].Outputs[0].Evidence)
	}
	if err := validateInterfaceEvidence(requirement, answer); err == nil {
		t.Fatal("evidence with no requirement span must still be refused")
	}
}

func TestRung150InitialDeferredSpliceEvidenceIsHostBound(t *testing.T) {
	requirement := "The command starts the server on 127.0.0.1 on a port the operating system chooses and drives it: a GET without a token, a POST creating the note ann with a token, a GET of that note, a PUT with a stale If-Match, a PUT with the current one, enough further requests to be rate-limited, and a GET accepting gzip. Print for them in that order the status and body of the refused GET, the status and new id, the status and name, the status and the word conflict, the status and the new version, the status alone for the refusal, and the content encoding with the status. Then shut down gracefully and print 'shutdown complete'. Nothing may be written to standard error."
	// The exact r9 initial-generation splice: the drive sentence glued
	// straight to the shutdown sentence with the Print sentence dropped.
	splice := "The command starts the server on 127.0.0.1 on a port the operating system chooses and drives it: a GET without a token, a POST creating the note ann with a token, a GET of that note, a PUT with a stale If-Match, a PUT with the current one, enough further requests to be rate-limited, and a GET accepting gzip. Then shut down gracefully"
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-command", Kind: "cli",
		DeferredSemantics: []interfaceDeferredSemanticAnswer{{ID: "semantic-command-sequence", Statement: "drive sequence", Evidence: []string{splice}}},
	}}}
	answer, annotations := normalizeSynthesizedInterfaceEvidence(requirement, answer)
	got := answer.Interfaces[0].DeferredSemantics[0].Evidence
	if len(annotations) != 1 || len(got) != 1 || !strings.Contains(got[0], "Print for them in that order") || !strings.HasSuffix(got[0], "Then shut down gracefully") {
		t.Fatalf("deferred splice was not widened to its contiguous covering span: %#v (%d annotation(s))", got, len(annotations))
	}
	if !strings.Contains(strings.ToLower(requirement), strings.ToLower(got[0])) {
		t.Fatalf("bound deferred evidence is not an exact requirement fragment: %q", got[0])
	}
}

func TestRung150AcceptanceBindingsFollowRecordOrderNotDeclarationOrder(t *testing.T) {
	// The exact r10 shape: the shutdown output was declared first and the
	// seven per-record outputs were appended after it by a repair, while the
	// acceptance transcript ends with shutdown. Bindings must follow the
	// record order through per-record evidence ownership, or the acceptance
	// oracle's definitional source order contradicts the requirement and the
	// repair that hostile review then demands cannot change anything.
	item := interfaceAnswer{ID: "if-command", Kind: "cli", Outputs: []interfaceOutputAnswer{
		{ID: "out-shutdown", Channel: "stdout", Domain: "opaque-string", Framing: "single-line", Evidence: []string{"shutdown complete"}},
		{ID: "out-refused-get", Channel: "stdout", Domain: "opaque-string", Framing: "single-line", Evidence: []string{"401 missing token"}},
		{ID: "out-create-note", Channel: "stdout", Domain: "opaque-string", Framing: "single-line", Evidence: []string{"201 1"}},
		{ID: "out-get-note", Channel: "stdout", Domain: "opaque-string", Framing: "single-line", Evidence: []string{"200 ann"}},
		{ID: "out-stale-update", Channel: "stdout", Domain: "opaque-string", Framing: "single-line", Evidence: []string{"409 conflict"}},
		{ID: "out-current-update", Channel: "stdout", Domain: "opaque-string", Framing: "single-line", Evidence: []string{"200 2"}},
		{ID: "out-rate-limit", Channel: "stdout", Domain: "opaque-string", Framing: "single-line", Evidence: []string{"429"}},
		{ID: "out-gzip-get", Channel: "stdout", Domain: "opaque-string", Framing: "single-line", Evidence: []string{"gzip 200"}},
	}}
	expected := "401 missing token\n201 1\n200 ann\n409 conflict\n200 2\n429\ngzip 200\nshutdown complete"
	vector, ok := acceptanceCandidate(acceptanceExample{Expected: expected}, item)
	if !ok || len(vector.OutputBindings) != 8 {
		t.Fatalf("declaration-shuffled per-record outputs did not bind: %+v ok=%t", vector, ok)
	}
	order := []string{}
	for _, binding := range vector.OutputBindings {
		order = append(order, binding.OutputID)
	}
	want := []string{"out-refused-get", "out-create-note", "out-get-note", "out-stale-update", "out-current-update", "out-rate-limit", "out-gzip-get", "out-shutdown"}
	if !slices.Equal(order, want) {
		t.Fatalf("bindings follow declaration order, not acceptance record order: %v", order)
	}
}

// The runner must classify a repair that returns its base unchanged as a
// bounded retry rather than a hard phase error: r10's semantics repair echoed
// its accepted base and the raw error aborted the run without recording an
// ending.
func TestRung150TheRunnerRetriesTheUnchangedRepairBase(t *testing.T) {
	source, err := parser.ParseFile(token.NewFileSet(),
		"transactional_planning_runner.go", nil, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	guarded, retried := false, false
	ast.Inspect(source, func(node ast.Node) bool {
		if call, ok := node.(*ast.CallExpr); ok {
			if selector, isSelector := call.Fun.(*ast.SelectorExpr); isSelector &&
				selector.Sel.Name == "Is" && len(call.Args) == 2 {
				if identifier, isIdent := call.Args[1].(*ast.Ident); isIdent &&
					identifier.Name == "errPlanningRepairNoObservableChange" {
					guarded = true
				}
			}
		}
		if composite, isComposite := node.(*ast.CompositeLit); isComposite && guarded && !retried {
			if identifier, isIdent := composite.Type.(*ast.Ident); isIdent &&
				identifier.Name == "adaptivePlanningRetryError" {
				retried = true
			}
		}
		return true
	})
	if !guarded {
		t.Fatal("finishCanonicalPlanningRepairTurn does not test for the unchanged base, " +
			"so it still travels as an anonymous hard error and ends the cascade")
	}
	if !retried {
		t.Fatal("the unchanged base is recognised but not converted into an " +
			"adaptivePlanningRetryError, so the cascade still stops on it")
	}
}

// The exact r12 loop: an atomic interface repair re-added an input whose ID
// the surface already held, the graph validator refused the merged duplicate
// three identical times, and the cascade was abandoned. An add-child
// addressing an existing member ID is a rewrite of that member -- the
// per-surface uniqueness invariant makes a second copy unrepresentable -- so
// the host applies the addressed end state and records the correction.
func TestRung150AtomicAddChildOnExistingIDAppliesAsReplacement(t *testing.T) {
	frontier := planningScopeGraph(t)
	child := `{\"id\":\"input-a\",\"name\":\"a-updated\",\"transport\":\"argv\",\"position\":0,\"key\":\"\",\"cardinality\":\"required-one\",\"domain\":\"opaque-string\",\"constraints\":[],\"literal\":\"\",\"missing_policy\":\"unspecified\",\"malformed_policy\":\"unspecified\",\"evidence\":[\"x\"]}`
	answer, corrections, err := applyAtomicInterfaceRepair(frontier,
		`{"operations":[{"op":"add-child","artifact_id":"surface-a","field":"inputs","value_json":"`+child+`"}]}`)
	if err != nil {
		t.Fatalf("add-child on an existing member id was refused instead of applied: %v", err)
	}
	if len(answer.Interfaces) != 1 || len(answer.Interfaces[0].Inputs) != 2 {
		t.Fatalf("the addressed member was duplicated instead of replaced: %#v", answer.Interfaces)
	}
	index := slices.IndexFunc(answer.Interfaces[0].Inputs, func(input interfaceInputAnswer) bool { return input.ID == "input-a" })
	if index < 0 || answer.Interfaces[0].Inputs[index].Name != "a-updated" {
		t.Fatalf("the addressed member did not carry the repair's content: %#v", answer.Interfaces[0].Inputs)
	}
	if len(corrections) != 1 || !strings.Contains(corrections[0], "existing member id") {
		t.Fatalf("the replacement was not recorded as a host correction: %#v", corrections)
	}
}

// The exact r13 topology: a batch base already carrying one correction
// (if-inventory-r5 accepted), two sibling groups forking off it -- each
// minting if-inventory-r5-c2 -- and a third group staged on their join,
// superseding r5-c2 with r6. The fold's composite legitimately carries
// r5-c2 arriving invalidated, which no single transition step can express;
// re-reading that recorded supersession as one step from the batch base
// refused it as "adds unauthorized node" and killed the run. The composite
// must instead be a valid graph after renumbering, the chain path's
// contract.
func TestRung150ForkJoinRepairCompositeIsAcceptedAfterRenumbering(t *testing.T) {
	requirement := "read one integer argument and print its square"
	seed, err := planning.NewSeed(planning.SeedInput{GraphID: "forkjoin", RepositoryRevision: "repo", RequirementRevision: 1, RequirementBody: requirement, RequirementSHA256: textSHA(requirement)})
	if err != nil {
		t.Fatal(err)
	}
	updates := append([]planning.FeatureEvidence(nil), seed.Profile.Features...)
	for index := range updates {
		updates[index].State, updates[index].Screened, updates[index].Confidence = planning.EvidenceAbsent, true, 100
		updates[index].Evidence, updates[index].ContentSHA256, updates[index].RuleVersion = "fork-join screening", textSHA("fork-join screening"), "fork-join-v1"
	}
	frontier, err := planning.ApplyTrustedScreenings(seed, updates)
	if err != nil {
		t.Fatal(err)
	}
	answer := interfacePhaseAnswer{Evidence: "one integer argument", Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli",
		Inputs:  []interfaceInputAnswer{{ID: "in-value", Name: "value", Transport: "argv", Position: 0, Cardinality: "required-one", Domain: "integer", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"one integer argument"}}},
		Outputs: []interfaceOutputAnswer{{ID: "out-result", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "one line", Condition: "success", AdditionalOutputPolicy: "unspecified", TerminatorPolicy: "unspecified", Evidence: []string{"print its square"}}}}}}
	accepted, err := applyInterfacePhaseAnswer(frontier, answer)
	if err != nil {
		t.Fatal(err)
	}
	// One promoted correction, so the fork's fresh identities need the -c2 walk.
	base, err := applyInterfacePhaseAnswer(accepted, interfaceAnswerFromSpecification(*accepted.Nodes[len(accepted.Nodes)-1].Interface))
	if err != nil {
		t.Fatal(err)
	}
	baseSpec := interfaceAnswerFromSpecification(*base.Nodes[len(base.Nodes)-1].Interface)
	leftAnswer, rightAnswer := baseSpec, baseSpec
	leftAnswer.Interfaces = append([]interfaceAnswer(nil), baseSpec.Interfaces...)
	rightAnswer.Interfaces = append([]interfaceAnswer(nil), baseSpec.Interfaces...)
	leftAnswer.Interfaces[0].Inputs = append([]interfaceInputAnswer(nil), baseSpec.Interfaces[0].Inputs...)
	rightAnswer.Interfaces[0].Outputs = append([]interfaceOutputAnswer(nil), baseSpec.Interfaces[0].Outputs...)
	leftAnswer.Interfaces[0].Inputs[0].Name = "number"
	rightAnswer.Interfaces[0].Outputs[0].Condition = "successful square"
	left, err := applyInterfacePhaseAnswer(base, leftAnswer)
	if err != nil {
		t.Fatal(err)
	}
	right, err := applyInterfacePhaseAnswer(base, rightAnswer)
	if err != nil {
		t.Fatal(err)
	}
	mergeBase, err := planningRepairIntegrationBase(base, planning.PhaseInterface)
	if err != nil {
		t.Fatal(err)
	}
	baseJSON, _ := mergeBase.CanonicalJSON()
	leftJSON, _ := left.CanonicalJSON()
	rightJSON, _ := right.CanonicalJSON()
	joinJSON, err := mergePlanningDocuments(string(baseJSON), []string{string(leftJSON), string(rightJSON)})
	if err != nil {
		t.Fatal(err)
	}
	var join planning.Graph
	if err := json.Unmarshal([]byte(joinJSON), &join); err != nil {
		t.Fatal(err)
	}
	// The third group supersedes the join's correction, exactly as r13's g5
	// invalidated r5-c2 and minted r6.
	thirdAnswer := interfaceAnswerFromSpecification(*newestAcceptedInterface(t, join))
	thirdAnswer.Interfaces[0].Outputs[0].Framing = "single-line"
	third, err := applyInterfacePhaseAnswer(join, thirdAnswer)
	if err != nil {
		t.Fatal(err)
	}
	thirdJSON, _ := third.CanonicalJSON()
	compositeJSON, err := mergePlanningDocuments(string(baseJSON), []string{string(leftJSON), string(rightJSON), string(thirdJSON)})
	if err != nil {
		t.Fatalf("fork-join composite merge: %v", err)
	}
	var composite planning.Graph
	if err := json.Unmarshal([]byte(compositeJSON), &composite); err != nil {
		t.Fatal(err)
	}
	composite.Revision = base.Revision + 1
	if err := composite.Validate(); err != nil {
		t.Fatalf("fork-join composite is not a valid graph after renumbering: %v", err)
	}
	final := newestAcceptedInterface(t, composite)
	if final.Surfaces[0].Inputs[0].Name != "number" || final.Surfaces[0].Outputs[0].Condition != "successful square" || final.Surfaces[0].Outputs[0].Framing != "single-line" {
		t.Fatalf("fork-join composite lost a staged repair: %#v", final.Surfaces[0])
	}
}

func newestAcceptedInterface(t *testing.T, graph planning.Graph) *planning.InterfaceSpecification {
	t.Helper()
	for index := len(graph.Nodes) - 1; index >= 0; index-- {
		node := graph.Nodes[index]
		if node.State == planning.NodeAccepted && node.Interface != nil {
			return node.Interface
		}
	}
	t.Fatal("no accepted interface node")
	return nil
}

func TestRung150SiblingPredecessorPatchDetection(t *testing.T) {
	parentA, err := domain.NewStagedRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	parentB, err := domain.NewStagedRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	patch := func(parent domain.StagedRevisionID) domain.CanonicalRepairRevision {
		id, idErr := domain.NewStagedRevisionID()
		if idErr != nil {
			t.Fatal(idErr)
		}
		return domain.CanonicalRepairRevision{ID: id, ParentRevisionID: &parent, Kind: domain.StagedRevisionPatch}
	}
	chainFirst := patch(parentA)
	chainSecond := patch(chainFirst.ID)
	if got := siblingPredecessorPatches([]domain.CanonicalRepairRevision{chainFirst, chainSecond}); got != nil {
		t.Fatalf("a sequential chain was misread as a fork: %#v", got)
	}
	forkLeft, forkRight := patch(parentB), patch(parentB)
	got := siblingPredecessorPatches([]domain.CanonicalRepairRevision{forkLeft, forkRight, chainSecond})
	if len(got) != 2 {
		t.Fatalf("the genuine fork was not detected: %#v", got)
	}
}

// r14's reviewer flagged the host-minted no-stderr boundary's cardinality as
// a contradiction, the repair group it spawned could only touch that
// host-re-derived artifact, and every repair normalized to its unchanged
// base -- an unwinnable loop the review contract must prevent at the source.
func TestRung150ReviewContractDeclaresTheCanonicalStderrEncoding(t *testing.T) {
	instruction := planningReviewInstruction(planning.PhaseInterface, "{}")
	for _, clause := range []string{
		"HOST-CANONICAL ENCODINGS ARE NOT CONTRADICTIONS",
		"cardinality vocabulary has no zero value",
		"must not be raised",
	} {
		if !strings.Contains(instruction, clause) {
			t.Fatalf("the review contract lost the canonical boundary encoding clause %q", clause)
		}
	}
}

// The exact r15 loop: a repair rewrote a represented requirement fact's
// deferred statement, validateRequirementFactCoverage refused the candidate
// with a fact hash the model cannot decode, and three identical rejections
// abandoned the cascade. The user's registered text is host-owned; the host
// restores it and lets the repair's other operations stand on their own.
func TestRung150RepairCannotRewriteARepresentedRequirementFact(t *testing.T) {
	statement := "Nothing may be written to standard error."
	frontier := planning.Graph{
		UserRequirementFacts: []planning.UserRequirementFact{{ID: "semantic-requirement-abc", Statement: statement, Provenance: planning.ClaimRequirementFact, SourceNodeID: "n-intent"}},
		Nodes: []planning.Node{
			{ID: "n-intent", Phase: planning.PhaseIntent, State: planning.NodeAccepted, Authority: planning.AuthorityUser, Subject: statement},
			{ID: "if-inventory", State: planning.NodeAccepted, Interface: &planning.InterfaceSpecification{
				ID:                            "if-inventory",
				Surfaces:                      []planning.InterfaceSurface{{ID: "if-command", Kind: "cli"}},
				DeferredSemantics:             []planning.InterfaceDeferredSemantic{{ID: "semantic-requirement-abc", ScopeID: "if-command", Statement: statement, EvidenceIDs: []string{"e-1"}}},
				EvidenceRecords:               []planning.InterfaceEvidence{{ID: "e-1", Fragment: statement, Start: 0, End: int32(len(statement))}},
				RepresentedRequirementFactIDs: []string{"semantic-requirement-abc"},
			}},
		},
	}
	mutated := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-command", Kind: "cli",
		DeferredSemantics: []interfaceDeferredSemanticAnswer{{ID: "semantic-requirement-abc", Statement: "stderr stays empty", Evidence: []string{statement}}},
	}}}
	restored, annotations := restoreRepresentedRequirementFacts(frontier, mutated)
	if got := restored.Interfaces[0].DeferredSemantics[0].Statement; got != statement {
		t.Fatalf("the rewritten fact statement was not restored: %q", got)
	}
	if len(annotations) != 1 || annotations[0].Gate != "requirement-fact-restore" || annotations[0].Class != interfaceGateMechanicalCorrectable {
		t.Fatalf("the restore was not recorded as a mechanical correction: %#v", annotations)
	}
	dropped := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-command", Kind: "cli"}}}
	restored, annotations = restoreRepresentedRequirementFacts(frontier, dropped)
	if len(restored.Interfaces[0].DeferredSemantics) != 1 || restored.Interfaces[0].DeferredSemantics[0].Statement != statement {
		t.Fatalf("the dropped fact carrier was not re-attached: %#v", restored.Interfaces[0].DeferredSemantics)
	}
	if len(annotations) != 1 || annotations[0].Before != "removed" {
		t.Fatalf("the re-attachment was not recorded: %#v", annotations)
	}
	untouched := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-command", Kind: "cli",
		DeferredSemantics: []interfaceDeferredSemanticAnswer{{ID: "semantic-requirement-abc", Statement: statement, Evidence: []string{statement}}},
	}}}
	if _, annotations = restoreRepresentedRequirementFacts(frontier, untouched); len(annotations) != 0 {
		t.Fatalf("an exact fact carrier was annotated without cause: %#v", annotations)
	}
}

// Operator critiques of the rung 37 compiled plan, generalized into planner
// contracts rather than rung-37 patches.
func TestReachabilityRequirementsCompileATraversalContract(t *testing.T) {
	catalog := map[string]planning.SemanticSource{
		"source-reach": {ID: "source-reach", Role: "deferred", Text: "Print the number of objects reachable from the roots and the number that are not", Provenance: planning.ClaimRequirementFact},
	}
	complexity, _ := compileSemanticOperationalContracts(catalog)
	if len(complexity) != 1 || complexity[0].PassBound != 1 {
		t.Fatalf("reachability traversal contract missing: %#v", complexity)
	}
	contract := complexity[0]
	for _, clause := range []string{"visited-before-expand", "zero-length path", "never count an object twice", "total minus the reachable set"} {
		if !strings.Contains(contract.Processing+" "+contract.OrderingStrategy, clause) {
			t.Fatalf("traversal contract lost the %q obligation: %#v", clause, contract)
		}
	}
}

func TestExecutionContractDemandsJointBoundarySatisfiability(t *testing.T) {
	instruction := executionPhaseInstruction()
	for _, clause := range []string{"JOINTLY satisfiable", "count=0", "realizing input"} {
		if !strings.Contains(instruction, clause) {
			t.Fatalf("execution contract lost the boundary-coherence clause %q", clause)
		}
	}
}

func TestSemanticsContractDemandsConservationAndComposedRecords(t *testing.T) {
	instruction := semanticsPhaseInstruction()
	for _, clause := range []string{"conservation law", "DERIVED from the total", "never contribute a member twice", "composed record contract"} {
		if !strings.Contains(instruction, clause) {
			t.Fatalf("semantics contract lost the clause %q", clause)
		}
	}
}

func TestReviewContractHuntsBoundaryIncoherence(t *testing.T) {
	instruction := planningReviewInstruction(planning.PhaseInterface, "{}")
	for _, clause := range []string{"HUNT BOUNDARY INCOHERENCE", "NO realizable input", "conservation law"} {
		if !strings.Contains(instruction, clause) {
			t.Fatalf("review contract lost the boundary lens clause %q", clause)
		}
	}
}

// The exact r100 wedge: a free-form program-source stdin has no requirement
// prose naming lines or records, so every point of the grammar lattice was
// refused -- exactly-one for its termination, eof for its occurrence, line
// records as invented, and unspecified by the acceptance-compatibility
// probe -- across all eight interface attempts. The host canonicalizes the
// ungrounded single-stdin-document shape to the variadic line-record stream
// the acceptance parser can actually parse, and the gates accept that tuple
// as structurally determined.
func TestRung100FreeFormStdinCanonicalizesToALineStream(t *testing.T) {
	requirement := "Write a program in the module codeflux.test/workspace. The command reads a program from standard input, runs it through the whole pipeline, and prints each print statement's value on its own line and nothing else.\n\n<<<ACCEPTANCE\nstdin: fun add(a, b) = a + b\nprint add(2, 3) * 7\n\nexpected:\n35\n>>>"
	answer := interfacePhaseAnswer{Evidence: "reads a program from standard input", Interfaces: []interfaceAnswer{{ID: "if-command", Kind: "cli",
		Inputs:  []interfaceInputAnswer{{ID: "in-program-source", Name: "program source", Transport: "stdin", Position: -1, Cardinality: "required-one", Domain: "opaque-string", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"reads a program from standard input"}}},
		Outputs: []interfaceOutputAnswer{{ID: "out-print-values", Channel: "stdout", Domain: "integer", Cardinality: "repeated", Framing: "one line per print statement", Condition: "success", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified", Evidence: []string{"prints each print statement's value on its own line and nothing else"}}},
		Grammars: []interfaceGrammarAnswer{{ID: "grammar-stdin", Transport: "stdin", Framing: "ordered-records", FinalTerminatorPolicy: "unspecified", Evidence: []string{"reads a program from standard input"},
			Segments: []interfaceGrammarSegmentAnswer{{ID: "segment-program-source", Order: 0, Cardinality: "required-one", OccurrencePolicy: "exactly-one", InputIDs: []string{"in-program-source"}, FieldDelimiter: "none", RecordDelimiter: "eof", Termination: "eof", Evidence: []string{"reads a program from standard input"}}},
		}},
	}}}
	answer = normalizeInterfaceUncertainty(requirement, answer)
	segment := answer.Interfaces[0].Grammars[0].Segments[0]
	if segment.RecordDelimiter != "line" || segment.OccurrencePolicy != "zero-or-more" || segment.Cardinality != "variadic" || segment.Termination != "eof" {
		t.Fatalf("ungrounded document grammar was not canonicalized to the line stream: %#v", segment)
	}
	if err := validateInterfaceEvidence(requirement, answer); err != nil {
		t.Fatalf("the canonical line stream is refused by the gates: %v", err)
	}
	vector, ok := acceptanceCandidate(acceptanceExample{Stdin: "fun add(a, b) = a + b\nprint add(2, 3) * 7\n", Expected: "35"}, answer.Interfaces[0])
	if !ok || vector.RawInput == nil || !vector.RawInput.FullyConsumed {
		t.Fatalf("the acceptance stdin does not bind under the canonical grammar: %+v ok=%t", vector, ok)
	}
}

// Rung 100 r2/r7: adaptive depth lawfully skips the architecture phase, but
// behavior units are compiled FROM architecture components and every
// behavior validator binds them there -- r7's unit-level shortcut was
// refused as "not the exact unit for component". The skip means no PROVIDER
// architecture turn: the host derives the degenerate partition through the
// same applyArchitecturePhaseAnswer every model answer uses, and behavior
// derives normally. deriveBehaviorSpecification keeps its plain refusal.
func TestRung100ArchitectureLessProfileDerivesTheDegenerateQuotient(t *testing.T) {
	frontier := planning.Graph{
		Profile: &planning.PlanningProfile{RequiredPhases: []planning.PhaseKind{planning.PhaseDepth, planning.PhaseIntent, planning.PhaseInterface, planning.PhaseSemantics, planning.PhaseBehavior, planning.PhaseVerification, planning.PhaseExecution}},
		Nodes: []planning.Node{{ID: "semantics-program", State: planning.NodeAccepted, Phase: planning.PhaseSemantics, Authority: planning.AuthorityModel, Semantics: &planning.ProgramSemanticsSpecification{SchemaVersion: 2, Relations: []planning.SemanticRelation{
			{ID: "relation-a", Kind: "constraint"}, {ID: "relation-b", Kind: "state-flow"},
		}}}},
	}
	answer, feasible, err := deriveDegenerateArchitectureAnswer(frontier)
	if err != nil || !feasible {
		t.Fatalf("degenerate partition was not derivable: feasible=%t err=%v", feasible, err)
	}
	if len(answer.Components) != 1 || answer.Components[0].ID != "component-program" || len(answer.Components[0].SemanticRelationIDs) != 2 {
		t.Fatalf("degenerate partition is malformed: %#v", answer.Components)
	}
	if _, err := deriveBehaviorSpecification(frontier); err == nil {
		t.Fatal("behavior derivation without any architecture must still refuse")
	}
	wide := frontier
	wide.Nodes = append([]planning.Node(nil), frontier.Nodes...)
	relations := make([]planning.SemanticRelation, 0, 40)
	for index := 0; index < 40; index++ {
		relations = append(relations, planning.SemanticRelation{ID: fmt.Sprintf("relation-x-%02d", index), Kind: "constraint"})
	}
	wide.Nodes[0].Semantics = &planning.ProgramSemanticsSpecification{SchemaVersion: 2, Relations: relations}
	chunked, feasible, err := deriveDegenerateArchitectureAnswer(wide)
	if err != nil || !feasible || len(chunked.Components) != 2 || len(chunked.Components[0].SemanticRelationIDs) != 32 || len(chunked.Components[1].SemanticRelationIDs) != 8 {
		t.Fatalf("the 32-relation chunking is wrong: feasible=%t err=%v components=%d", feasible, err, len(chunked.Components))
	}
}

// r3's loop: a repair set occurrence_policy=unspecified on the canonical
// free-form stdin segment while record_delimiter stayed "line", and the
// partial tuple was refused three identical times. The repair branch runs
// the same canonicalization the initial path does.
func TestRung100RepairEditedStdinTupleRecanonicalizes(t *testing.T) {
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-command", Kind: "cli",
		Inputs: []interfaceInputAnswer{{ID: "in-program-source", Name: "program source", Transport: "stdin", Position: -1, Cardinality: "variadic", Domain: "opaque-string", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"reads a program from standard input"}}},
		Grammars: []interfaceGrammarAnswer{{ID: "grammar-stdin", Transport: "stdin", Framing: "ordered-records", FinalTerminatorPolicy: "unspecified", Evidence: []string{"reads a program from standard input"},
			Segments: []interfaceGrammarSegmentAnswer{{ID: "segment-program-source", Order: 0, Cardinality: "variadic", OccurrencePolicy: "unspecified", InputIDs: []string{"in-program-source"}, FieldDelimiter: "none", RecordDelimiter: "line", Termination: "eof", Evidence: []string{"reads a program from standard input"}}},
		}},
	}}}
	answer = normalizeWholeStreamStdinGrammar("", answer)
	segment := answer.Interfaces[0].Grammars[0].Segments[0]
	if segment.OccurrencePolicy != "zero-or-more" || segment.RecordDelimiter != "line" || segment.Termination != "eof" {
		t.Fatalf("the partial tuple was not re-completed: %#v", segment)
	}
	if !freeFormLineStreamSegment(answer.Interfaces[0], answer.Interfaces[0].Grammars[0], segment) {
		t.Fatal("the re-completed tuple is not gate-admissible")
	}
}

// r16 and rung 100 r4/r6 all died on repairs whose findings' demanded state
// already held: no honest response could produce an observable change, and
// three identical no-change rejections killed the cascade. An identity
// correction now STAGES -- with the already-satisfied operations named in
// the notice -- and the fresh L9 review at finalize judges whether the
// findings were real. StagePatch substitutes the empty observed scope for
// the no-change case; the byte-identical echo stays refused.
func TestRung100AlreadySatisfiedRepairsStageAsIdentityCorrections(t *testing.T) {
	planning := readCoordinatorSource(t, "adaptive_planning.go")
	for _, clause := range []string{
		"every operation's postcondition already holds on active_group_base_candidate",
		"Already-satisfied operations: ",
		"stages as an identity correction for fresh hostile review",
		"The identity correction stages for fresh hostile review.",
	} {
		if !strings.Contains(planning, clause) {
			t.Fatalf("the identity-correction notice lost the clause %q", clause)
		}
	}
	lifecycle := readCoordinatorSource(t, "transactional_planning_patch_lifecycle.go")
	for _, clause := range []string{
		"AN IDENTITY CORRECTION IS A LEGAL DISCHARGE",
		`planningObservedScope{Hash: textSHA("[]")}, nil`,
	} {
		if !strings.Contains(lifecycle, clause) {
			t.Fatalf("StagePatch lost the identity-correction discharge %q", clause)
		}
	}
}

// r5: the reviewer flagged the host-canonical free-form stdin tuple's
// zero-or-more occurrence as an invented admission, the model obeyed the
// finding, and the host silently re-canonicalized -- a reviewer-vs-host
// loop the review contract must forbid and the annotation must expose.
func TestRung100ReviewContractProtectsTheCanonicalStdinTuple(t *testing.T) {
	instruction := planningReviewInstruction(planning.PhaseInterface, "{}")
	for _, clause := range []string{
		"free-form stdin document grammar",
		"not an " + "inferred admission of zero records",
		"re-canonicalizes after every repair",
	} {
		if !strings.Contains(instruction, clause) {
			t.Fatalf("the review contract lost the stdin-tuple clause %q", clause)
		}
	}
	source := readCoordinatorSource(t, "adaptive_planning.go")
	if !strings.Contains(source, `Gate: "free-form-stdin-canonical"`) {
		t.Fatal("the repair-branch re-canonicalization no longer annotates its revert")
	}
}

// r8: the degenerate architecture derivation was refused by storage's
// dispatch gate ("phase architecture is not next required phase behavior").
// The gate now admits exactly one out-of-phase dispatch: the coordinator's
// degenerate-quotient derivation, as behavior's prerequisite.
func TestRung100DispatchGateAdmitsTheDegeneratePrerequisite(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("..", "storage", "planning_graph_repository.go"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(body)
	for _, clause := range []string{
		"degeneratePrerequisite := ok && next == planning.PhaseBehavior",
		`input.DerivationRuleID == "architecture-degenerate-quotient"`,
		`input.TurnSource == "coordinator-derivation"`,
	} {
		if !strings.Contains(source, clause) {
			t.Fatalf("the dispatch gate lost the degenerate-prerequisite exception %q", clause)
		}
	}
}

// r11 died at stage 60 on three identical "duplicate planning node
// verification-acceptance-r18" refusals: two verification rounds arrived at
// the same revision number and the mint had no collision walk -- the exact
// defect the interface correction mint fixed on the live rung-6 cascade.
func TestRung100VerificationMintWalksPastCollisions(t *testing.T) {
	source := readCoordinatorSource(t, "adaptive_planning.go")
	for _, clause := range []string{
		`for ordinal := 2; taken[acceptanceID] || taken[propertyID]; ordinal++ {`,
		`acceptanceID = fmt.Sprintf("verification-acceptance-r%d%s", revision, mintSuffix)`,
		`candidateEvidence := fmt.Sprintf("coordinator-verification-plan-%s-r%d%s", frontier.ID, revision, mintSuffix)`,
	} {
		if !strings.Contains(source, clause) {
			t.Fatalf("the verification mint lost the collision walk %q", clause)
		}
	}
}

// Operator review of the first rung 100 compiled plan: seven surfaces and
// thirty relations quotiented into ONE component and ONE behavior atom,
// with execution re-inventing the seven-module split ad hoc. The two
// invariants that make that contradiction unpromotable:
func TestArchitectureRefusesSurfaceTransformationMerges(t *testing.T) {
	frontier := planning.Graph{Nodes: []planning.Node{
		{ID: "if-inventory", State: planning.NodeAccepted, Interface: &planning.InterfaceSpecification{
			ID: "if-inventory",
			Surfaces: []planning.InterfaceSurface{
				{ID: "if-lexer", Kind: "library", Outputs: []planning.InterfaceOutput{{ID: "out-lexer-tokens", Channel: "return", Domain: planning.DomainOther, Cardinality: planning.CardinalityRequiredOne, Framing: "tokens", Condition: "ok", AdditionalOutputPolicy: planning.PolicyNotApplicable, TerminatorPolicy: "unspecified", EvidenceIDs: []string{"e-1"}}}},
				{ID: "if-parser", Kind: "library", Outputs: []planning.InterfaceOutput{{ID: "out-parser-program", Channel: "return", Domain: planning.DomainOther, Cardinality: planning.CardinalityRequiredOne, Framing: "program", Condition: "ok", AdditionalOutputPolicy: planning.PolicyNotApplicable, TerminatorPolicy: "unspecified", EvidenceIDs: []string{"e-1"}}}},
			},
			EvidenceRecords: []planning.InterfaceEvidence{{ID: "e-1", Fragment: "pipeline", Start: 0, End: 8}},
		}},
		{ID: "semantics-program", State: planning.NodeAccepted, Phase: planning.PhaseSemantics, Authority: planning.AuthorityModel, Semantics: &planning.ProgramSemanticsSpecification{SchemaVersion: 2, Relations: []planning.SemanticRelation{
			{ID: "relation-lexer-state", Kind: "state-flow", SubjectSourceID: "source-if-inventory-if-lexer-internal-value-out-lexer-tokens"},
			{ID: "relation-parser-state", Kind: "state-flow", SubjectSourceID: "source-if-inventory-if-parser-internal-value-out-parser-program"},
		}}},
	}}
	merged := architecturePhaseAnswer{Components: []architectureComponentAnswer{{ID: "component-pipeline", SemanticRelationIDs: []string{"relation-lexer-state", "relation-parser-state"}}}}
	if _, err := deriveArchitectureSpecification(frontier, merged); err == nil || !strings.Contains(err.Error(), "over-compression") {
		t.Fatalf("the surface-transformation merge was not refused: %v", err)
	}
	split := architecturePhaseAnswer{Components: []architectureComponentAnswer{
		{ID: "component-lexer", SemanticRelationIDs: []string{"relation-lexer-state"}},
		{ID: "component-parser", SemanticRelationIDs: []string{"relation-parser-state"}},
	}}
	if _, err := deriveArchitectureSpecification(frontier, split); err != nil {
		t.Fatalf("the per-surface partition was refused: %v", err)
	}
	// The host's own degenerate derivation obeys the same invariant.
	answer, feasible, err := deriveDegenerateArchitectureAnswer(frontier)
	if err != nil || !feasible || len(answer.Components) < 2 {
		t.Fatalf("degenerate derivation still mints the mega-component: feasible=%t err=%v components=%#v", feasible, err, answer.Components)
	}
}

func TestExecutionUnitsMustTraceToReviewedBehavior(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("adaptive_planning_execution.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, clause := range []string{
		"EVERY PRODUCTION EXECUTION UNIT TRACES TO REVIEWED BEHAVIOR",
		"!repair && len(behaviorUniverse) >= 2",
		"must trace to at least one behavior_unit_id from the reviewed partition",
	} {
		if !strings.Contains(string(source), clause) {
			t.Fatalf("the execution trace invariant lost %q", clause)
		}
	}
}

// r15: the mixed-escaping acceptance-stdin quote landed on an INPUT's
// evidence, outside the binder's walk, and three near-identical
// exact-fragment rejections killed the cascade. Inputs and grammar
// evidence are in the walk now.
func TestRung100InputEvidenceJoinsTheBinderWalk(t *testing.T) {
	requirement := "The command reads a program from standard input.\n\n<<<ACCEPTANCE\nstdin: fun add(a, b) = a + b\nprint add(2, 3) * 7\n\nexpected:\n35\n>>>"
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-command", Kind: "cli",
		Inputs: []interfaceInputAnswer{{ID: "in-program-source", Name: "program source", Transport: "stdin", Position: -1, Cardinality: "variadic", Domain: "opaque-string", MissingPolicy: "unspecified", MalformedPolicy: "unspecified",
			Evidence: []string{"The command reads a program from standard input, tokenised line by line."}}},
	}}}
	fragment := answer.Interfaces[0].Inputs[0].Evidence[0]
	t.Logf("contained=%t", strings.Contains(strings.ToLower(requirement), strings.ToLower(fragment)))
	debugBound, debugOK := bindSynthesizedEvidenceFragment(requirement, fragment, false)
	t.Logf("bind ok=%t bound=%q", debugOK, debugBound)
	answer, annotations := normalizeSynthesizedInterfaceEvidence(requirement, answer)
	if len(annotations) != 1 {
		t.Fatalf("the input evidence was not rebound: %#v", annotations)
	}
	bound := answer.Interfaces[0].Inputs[0].Evidence[0]
	if !strings.Contains(strings.ToLower(requirement), strings.ToLower(bound)) {
		t.Fatalf("bound input evidence is not an exact requirement fragment: %q", bound)
	}
}

// Rung 100 r16 resume (2026-08-29): the retained repair-epoch history already
// held "semantics-program-r9", and applySemanticsPhaseRepair minted the same
// name from revision+1, so every attempt died on "duplicate planning node"
// until the cascade was abandoned. The mint joins the FRESH MEANS
// COLLISION-FREE walk (as do the architecture and behavior repair mints).
func TestSemanticsRepairMintsCollisionFreeIdentities(t *testing.T) {
	accepted := acceptedSemanticsFrontierForCollisionTest(t)
	ghost := planning.Node{ID: fmt.Sprintf("semantics-program-r%d", accepted.Revision+1),
		Kind: planning.NodeArtifact, Phase: planning.PhaseSemantics, State: planning.NodeInvalidated,
		Authority: planning.AuthorityModel, Claim: planning.ClaimBehavior,
		Subject: "stale staged repair attempt", RepositoryRevision: accepted.RepositoryRevision}
	accepted.Nodes = append(accepted.Nodes, ghost)
	relation := semanticRelationAnswer{ID: "relation-input-output", Kind: "state-flow",
		SubjectSourceID: "source-if-inventory-if-cli-output-out-value",
		SourceIDs:       []string{"source-if-inventory-if-cli-input-in-value"}}
	repaired, err := applySemanticsPhaseRepair(accepted, semanticsPhaseAnswer{Relations: []semanticRelationAnswer{relation}})
	if err != nil {
		t.Fatalf("retained colliding identity killed the repair mint: %v", err)
	}
	replacement := repaired.Nodes[len(repaired.Nodes)-1]
	if replacement.ID == ghost.ID || replacement.State != planning.NodeAccepted {
		t.Fatalf("repair reused a retained identity: %+v", replacement)
	}
}

func acceptedSemanticsFrontierForCollisionTest(t *testing.T) planning.Graph {
	t.Helper()
	seed, err := planning.NewSeed(planning.SeedInput{GraphID: "semantic-collision", RepositoryRevision: "repo",
		RequirementRevision: 1, RequirementBody: "read one integer argument and print it",
		RequirementSHA256: textSHA("read one integer argument and print it")})
	if err != nil {
		t.Fatal(err)
	}
	updates := append([]planning.FeatureEvidence(nil), seed.Profile.Features...)
	for index := range updates {
		updates[index].State, updates[index].Screened = planning.EvidenceAbsent, true
		updates[index].Confidence, updates[index].Evidence = 100, "test screening"
		updates[index].ContentSHA256, updates[index].RuleVersion = textSHA(updates[index].Evidence), "test-v1"
	}
	frontier, err := planning.ApplyTrustedScreenings(seed, updates)
	if err != nil {
		t.Fatal(err)
	}
	frontier, err = applyInterfacePhaseAnswer(frontier, interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli",
		Inputs:  []interfaceInputAnswer{{ID: "in-value", Name: "value", Transport: "argv", Position: 0, Cardinality: "required-one", Domain: "integer", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"one integer argument"}}},
		Outputs: []interfaceOutputAnswer{{ID: "out-value", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "one value", Condition: "print it", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified", Evidence: []string{"print it"}}}}}, Evidence: "exact interface"})
	if err != nil {
		t.Fatal(err)
	}
	accepted, err := applySemanticsPhaseAnswer(frontier, semanticsPhaseAnswer{Relations: []semanticRelationAnswer{{ID: "relation-input-output", Kind: "state-flow",
		SubjectSourceID: "source-if-inventory-if-cli-output-out-value",
		SourceIDs:       []string{"source-if-inventory-if-cli-input-in-value"}}}})
	if err != nil {
		t.Fatal(err)
	}
	return accepted
}

// Rung 100 r16 fourth resume (2026-08-29): the promoted per-stage semantics
// makes relation-command-pipeline (domain class) a prerequisite of every
// stage's state-flow (domain class), so the surface-blind co-location rule
// demanded one giant domain component while the over-compression invariant
// refuses exactly that — eight architecture attempts alternated between the
// two refusals. A same-class dependency that crosses interface surfaces is a
// permitted cut; within one surface the strict rule stands.
func TestArchitectureCoLocationPermitsCrossSurfaceCuts(t *testing.T) {
	relations := map[string]planning.SemanticRelation{
		"relation-command-pipeline": {ID: "relation-command-pipeline", Kind: "constraint"},
		"relation-checker-value":    {ID: "relation-checker-value", Kind: "state-flow", RelationIDs: []string{"relation-command-pipeline", "relation-checker-order"}},
		"relation-checker-order":    {ID: "relation-checker-order", Kind: "constraint"},
	}
	components := map[string]string{
		"relation-command-pipeline": "component-command",
		"relation-checker-value":    "component-checker",
		"relation-checker-order":    "component-checker-rules",
	}
	surfaces := map[string]string{
		"relation-command-pipeline": "if-command",
		"relation-checker-value":    "if-checker",
		"relation-checker-order":    "if-checker",
	}
	violations := architectureCoLocationViolations(relations, components, surfaces)
	rendered := strings.Join(violations, "\n")
	if strings.Contains(rendered, "relation-command-pipeline") {
		t.Fatalf("a cross-surface same-class edge was still bound: %s", rendered)
	}
	if !strings.Contains(rendered, `"relation-checker-order" and "relation-checker-value"`) {
		t.Fatalf("the same-surface same-class split was not refused: %s", rendered)
	}
}

// Rung 100 r17 (2026-08-29): the honest per-surface pipeline partition was
// refused three ways in a cycle — connectivity (RelationIDs-only edges left
// every stage component with no path into the verification-attached command
// component), then over-compression on the merge connectivity suggested, then
// cyclicity once host-wired cross-surface rule edges were quotiented as
// dependencies. Typed source citations now derive dataflow edges (state-flow
// citing an upstream surface's internal-value/output, plus that owner's
// output-binding), and cross-surface same-class RelationIDs edges are the
// spec-level cut co-location already recognizes, not runtime dependencies.
func TestArchitectureDerivesPipelineDataflowEdges(t *testing.T) {
	frontier := twoStagePipelineFrontier(t)
	answer := architecturePhaseAnswer{Components: []architectureComponentAnswer{
		{ID: "component-lexer-domain", SemanticRelationIDs: []string{"relation-lexer-result"}},
		{ID: "component-lexer-output", SemanticRelationIDs: []string{"relation-out-tokens-output-binding"}},
		{ID: "component-command-domain", SemanticRelationIDs: []string{"relation-command-result", "relation-command-rules"}},
		{ID: "component-command-output", SemanticRelationIDs: []string{"relation-out-lines-output-binding"}},
	}}
	spec, err := deriveArchitectureSpecification(frontier, answer)
	if err != nil {
		t.Fatalf("honest per-surface pipeline partition was refused: %v", err)
	}
	edges := map[string]bool{}
	for _, dependency := range spec.Dependencies {
		edges[dependency.FromComponentID+"->"+dependency.ToComponentID] = true
	}
	for _, required := range []string{
		"component-lexer-domain->component-command-domain",
		"component-lexer-output->component-command-domain",
	} {
		if !edges[required] {
			t.Fatalf("typed dataflow edge %s was not derived: %v", required, edges)
		}
	}
	if edges["component-command-domain->component-lexer-domain"] {
		t.Fatalf("a cross-surface rule edge was quotiented as a runtime dependency: %v", edges)
	}
}

func twoStagePipelineFrontier(t *testing.T) planning.Graph {
	t.Helper()
	seed, err := planning.NewSeed(planning.SeedInput{GraphID: "pipeline-architecture-test", RepositoryRevision: "repo",
		RequirementRevision: 1, RequirementBody: "tokenize the input and print each token on its own line",
		RequirementSHA256: textSHA("tokenize the input and print each token on its own line")})
	if err != nil {
		t.Fatal(err)
	}
	updates := append([]planning.FeatureEvidence(nil), seed.Profile.Features...)
	for index := range updates {
		updates[index].State, updates[index].Screened, updates[index].Confidence, updates[index].Evidence, updates[index].ContentSHA256, updates[index].RuleVersion = planning.EvidenceAbsent, true, 100, "test screening", textSHA("test screening"), "test-v1"
	}
	frontier, err := planning.ApplyTrustedScreenings(seed, updates)
	if err != nil {
		t.Fatal(err)
	}
	frontier, err = applyInterfacePhaseAnswer(frontier, interfacePhaseAnswer{Interfaces: []interfaceAnswer{
		{ID: "if-lexer", Kind: "library", Inputs: []interfaceInputAnswer{{ID: "in-source", Name: "source", Transport: "parameter", Position: 0, Cardinality: "required-one", Domain: "opaque-string", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"tokenize the input"}}},
			Outputs: []interfaceOutputAnswer{{ID: "out-tokens", Channel: "return", Domain: "opaque-string", Cardinality: "required-one", Framing: "token list", Condition: "tokenize the input", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified", Evidence: []string{"tokenize the input"}}}},
		{ID: "if-command", Kind: "cli", Inputs: []interfaceInputAnswer{{ID: "in-text", Name: "text", Transport: "argv", Position: 0, Cardinality: "required-one", Domain: "opaque-string", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"the input"}}},
			Outputs:           []interfaceOutputAnswer{{ID: "out-lines", Channel: "stdout", Domain: "opaque-string", Cardinality: "required-one", Framing: "one token per line", Condition: "print each token on its own line", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified", Evidence: []string{"print each token on its own line"}}},
			DeferredSemantics: []interfaceDeferredSemanticAnswer{{ID: "semantic-order", Statement: "tokens print in input order", Evidence: []string{"print each token on its own line"}}}},
	}, Evidence: "exact interface"})
	if err != nil {
		t.Fatal(err)
	}
	frontier, err = applySemanticsPhaseAnswer(frontier, semanticsPhaseAnswer{Relations: []semanticRelationAnswer{
		{ID: "relation-lexer-result", Kind: "state-flow", SubjectSourceID: "source-if-inventory-if-lexer-output-out-tokens", SourceIDs: []string{"source-if-inventory-if-lexer-input-in-source"}},
		{ID: "relation-command-rules", Kind: "constraint", SubjectSourceID: "source-if-inventory-deferred-semantic-order", SourceIDs: []string{"source-if-inventory-if-command-input-in-text"}, RelationIDs: []string{"relation-lexer-result"}},
		{ID: "relation-command-result", Kind: "state-flow", SubjectSourceID: "source-if-inventory-if-command-output-out-lines", SourceIDs: []string{"source-if-inventory-if-command-input-in-text", "source-if-inventory-if-lexer-internal-value-out-tokens"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return frontier
}

// Rung 100 r18 (2026-08-29): a 27-group epoch staged 288 nodes, 246 of them
// minted AND invalidated inside the epoch, and the 2.1MB composite failed
// planning_frontier_revisions' 1MiB CHECK at promotion. The fold now prunes
// the epoch's own staging scaffolding — every intra-epoch state stays durably
// retained in the staged-revision chain — while pre-epoch history survives.
func TestEpochCompositeCompactionPrunesIntraEpochScaffolding(t *testing.T) {
	base := planning.Graph{Nodes: []planning.Node{
		{ID: "if-inventory", State: planning.NodeAccepted},
		{ID: "if-inventory-r2", State: planning.NodeInvalidated},
	}}
	composite := planning.Graph{
		Nodes: []planning.Node{
			{ID: "if-inventory", State: planning.NodeAccepted},
			{ID: "if-inventory-r2", State: planning.NodeInvalidated},
			{ID: "semantics-program-r17", State: planning.NodeInvalidated},
			{ID: "semantics-program-r18", State: planning.NodeAccepted},
		},
		Edges: []planning.Edge{
			{From: "semantics-program-r17", To: "semantics-program-r18", Kind: planning.EdgeRefines},
			{From: "if-inventory", To: "semantics-program-r18", Kind: planning.EdgeReconciles},
		},
		Dispositions: []planning.Disposition{
			{PhaseNodeID: "semantics-program-r17", Kind: planning.DispositionSuperseded},
			{PhaseNodeID: "semantics-program-r18", Kind: planning.DispositionSuperseded},
		},
	}
	composite.Obligations = []planning.Obligation{
		{ID: "obligation-live", State: planning.ObligationActive, SourceNodeID: "if-live-source"},
		{ID: "obligation-chain", State: planning.ObligationSuperseded, SourceNodeID: "if-chain-source"},
	}
	composite.Nodes = append(composite.Nodes,
		planning.Node{ID: "if-live-source", State: planning.NodeInvalidated},
		planning.Node{ID: "if-chain-source", State: planning.NodeInvalidated})
	compact := compactPlanningEpochComposite(base, composite)
	ids := map[string]bool{}
	for _, node := range compact.Nodes {
		ids[node.ID] = true
	}
	if ids["semantics-program-r17"] || !ids["semantics-program-r18"] || !ids["if-inventory-r2"] {
		t.Fatalf("compaction kept scaffolding or dropped history: %v", ids)
	}
	if !ids["if-live-source"] || !ids["if-chain-source"] {
		t.Fatalf("every obligation's invalidated source must survive compaction: %v", ids)
	}
	for _, edge := range compact.Edges {
		if edge.From == "semantics-program-r17" {
			t.Fatalf("edge to pruned node survived: %+v", edge)
		}
	}
	for _, disposition := range compact.Dispositions {
		if disposition.PhaseNodeID == "semantics-program-r17" {
			t.Fatalf("disposition of pruned node survived: %+v", disposition)
		}
	}
	if len(compact.Edges) != 1 || len(compact.Dispositions) != 1 {
		t.Fatalf("unexpected pruning breadth: %d edges %d dispositions", len(compact.Edges), len(compact.Dispositions))
	}
}

// Adversarial critique #1, P0-1: import-direction and purity shipped as
// deferred prose attested only by blanket review bundles — no mechanical
// test could fail when a package imported downstream or a pure stage did
// I/O. The host now compiles a static conformance test for each class into
// the test-source unit; a model answer already covering the class keeps its
// own wording.
func TestHostCompilesConformanceTestsForImportDirectionAndPurity(t *testing.T) {
	frontier := planning.Graph{Nodes: []planning.Node{
		{ID: "if-inventory", State: planning.NodeAccepted, Interface: &planning.InterfaceSpecification{ID: "if-spec", DeferredSemantics: []planning.InterfaceDeferredSemantic{
			{ID: "semantic-lexer-import-direction", Statement: "no package may import one later in that order"},
			{ID: "semantic-lexer-purity", Statement: "Every package but vm must be pure."},
		}}},
	}}
	units := []executionUnitAnswer{
		{ID: "unit-lexer", Path: "lexer/lexer.go", Role: planning.FileProductionSource},
		{ID: "unit-command-test", Path: "cmd/workspace/main_test.go", Role: planning.FileTestSource,
			RequiredTests: []string{"acceptance: stdin program prints 35"}},
	}
	result := injectHostConformanceRequiredTests(frontier, units)
	tests := strings.Join(result[1].RequiredTests, "\n")
	if !strings.Contains(tests, "conformance-import-direction") || !strings.Contains(tests, "conformance-purity") {
		t.Fatalf("host conformance tests missing: %v", result[1].RequiredTests)
	}
	preCovered := []executionUnitAnswer{
		{ID: "unit-command-test", Path: "cmd/workspace/main_test.go", Role: planning.FileTestSource,
			RequiredTests: []string{"assert import graph order", "assert purity of packages"}},
	}
	kept := injectHostConformanceRequiredTests(frontier, preCovered)
	if len(kept[0].RequiredTests) != 2 {
		t.Fatalf("model-covered classes must keep their own wording: %v", kept[0].RequiredTests)
	}
}

// Rung 100 r19b: the interface chain confirmed missing-required-library-
// interfaces at revisions 5 AND 6; both rows were stamped with the latest
// review id, collided on the storage layer's (review, finding) uniqueness,
// and the whole repair batch was refused as an invalid record. The chain
// dedupes to each finding id's LAST occurrence — the one written against
// the current frontier.
func TestPlanningChainFindingsDedupeToLatestOccurrence(t *testing.T) {
	findings := []storage.RecordPlanningHostileReview{
		{FindingID: "stderr-prohibition", FrontierRevision: 4, ArtifactSpanRedacted: "r4"},
		{FindingID: "missing-required-library-interfaces", FrontierRevision: 5, ArtifactSpanRedacted: "r5"},
		{FindingID: "missing-required-library-interfaces", FrontierRevision: 6, ArtifactSpanRedacted: "r6"},
	}
	deduped := dedupePlanningChainFindings(findings)
	if len(deduped) != 2 {
		t.Fatalf("deduped = %d, want 2", len(deduped))
	}
	if deduped[0].FindingID != "stderr-prohibition" || deduped[1].ArtifactSpanRedacted != "r6" {
		t.Fatalf("dedup kept the wrong occurrences: %+v", deduped)
	}
}

// Rung 100 r19b: the model's interface repair stated a grounded variadic
// line-stream segment over a required-one stdin document input. The
// canonicalizer's grounded path kept the segment untouched and never aligned
// the input, so the typing rule (segment cardinality must match input
// cardinality) refused three identical times and killed the cascade. A
// grounded segment now pulls the input's cardinality into agreement.
func TestWholeStreamGroundedSegmentAlignsInputCardinality(t *testing.T) {
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-command", Kind: "cli",
		Inputs: []interfaceInputAnswer{{ID: "in-program-source", Name: "program", Transport: "stdin", Cardinality: "required-one", Domain: "stream", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"reads a program from standard input"}}},
		Grammars: []interfaceGrammarAnswer{{ID: "grammar-stdin", Evidence: []string{"reads a program from standard input"}, Segments: []interfaceGrammarSegmentAnswer{{
			ID: "segment-program-source-lines", InputIDs: []string{"in-program-source"}, Cardinality: "variadic", OccurrencePolicy: "zero-or-more", Termination: "eof", RecordDelimiter: "line", FieldDelimiter: "none",
			Evidence: []string{"prints each print statement's value on its own line"}}}}},
	}}}
	normalized := normalizeWholeStreamStdinGrammar("", answer)
	if got := normalized.Interfaces[0].Inputs[0].Cardinality; got != "variadic" {
		t.Fatalf("input cardinality = %q, want aligned to the grounded segment", got)
	}

	// The lattice's other corner (same run, attempt 6): a grounded FIXED
	// segment cannot parse a multi-line acceptance stdin, so groundedness
	// loses its exemption and the tuple canonicalizes to the line stream.
	fixed := answer
	fixed.Interfaces = append([]interfaceAnswer(nil), answer.Interfaces...)
	fixed.Interfaces[0].Inputs = []interfaceInputAnswer{{ID: "in-program-source", Name: "program", Transport: "stdin", Cardinality: "required-one", Domain: "stream", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"reads a program from standard input"}}}
	fixed.Interfaces[0].Grammars = []interfaceGrammarAnswer{{ID: "grammar-stdin", Evidence: []string{"reads a program from standard input"}, Segments: []interfaceGrammarSegmentAnswer{{
		ID: "segment-program-source-lines", InputIDs: []string{"in-program-source"}, Cardinality: "required-one", OccurrencePolicy: "exactly-one", Termination: "eof", RecordDelimiter: "unspecified", FieldDelimiter: "none",
		Evidence: []string{"reads a program from standard input"}}}}}
	requirement := "The command reads a program from standard input.\n<<<ACCEPTANCE\nstdin: fun add(a, b) = a + b\\nprint add(2, 3) * 7\\n\nexpected:\n35\n>>>"
	viability := normalizeWholeStreamStdinGrammar(requirement, fixed)
	segment := viability.Interfaces[0].Grammars[0].Segments[0]
	if segment.Cardinality != "variadic" || viability.Interfaces[0].Inputs[0].Cardinality != "variadic" {
		t.Fatalf("multi-record acceptance must canonicalize a fixed tuple: segment=%q input=%q", segment.Cardinality, viability.Interfaces[0].Inputs[0].Cardinality)
	}
}
