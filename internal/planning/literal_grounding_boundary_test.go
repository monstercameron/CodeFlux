package planning

import (
	"strings"
	"testing"
)

// The rung-151 wall: a route literal that ends the sentence listing it.
//
// The requirement reads "The routing layer serves POST /signup, POST /verify,
// POST /login, GET /me and POST /logout." Four of the five routes are followed
// by a comma and grounded on the first attempt. The fifth is followed by a
// period, and no evidence a model could cite would ground it — the only
// verbatim occurrence in the whole requirement is that one. Eight interface
// attempts, eight identical rejections, retry budget gone.
//
// '.' still has to be a token character, or "/logout" grounds from
// "/logout.json". The distinction is whether a token character follows it.
func TestALiteralEndingTheSentenceIsStillAWholeToken(t *testing.T) {
	const requirement = "The routing layer serves POST /signup, POST /verify, " +
		"POST /login, GET /me and POST /logout."
	for _, literal := range []string{"/signup", "/verify", "/login", "/me", "/logout"} {
		if !InterfaceLiteralGrounded(literal, requirement) {
			t.Errorf("%q is not grounded by the sentence that names it", literal)
		}
	}
}

// TestAPeriodInsideANameStillEndsTheMatch is the reason '.' is a token
// character at all, and the case the fix must not break.
func TestAPeriodInsideANameStillEndsTheMatch(t *testing.T) {
	cases := []struct {
		literal  string
		evidence string
		grounded bool
	}{
		// A longer name that merely starts with the literal never grounds it.
		{"/logout", "the handler is mounted at /logout.json for compatibility", false},
		{"config", "read the settings from config.yaml at startup", false},
		// The literal's own trailing period is punctuation, not a name part.
		{"config.yaml", "read the settings from config.yaml.", true},
		// A trailing slash is a genuine token continuation and still blocks.
		{"/logout", "the handler is mounted at /logout/ with a redirect", false},
		// A preceding token character still blocks, unchanged.
		{"/logout", "the handler is mounted at /api/logout for the service", false},
	}
	for _, testCase := range cases {
		if got := InterfaceLiteralGrounded(testCase.literal, testCase.evidence); got != testCase.grounded {
			t.Errorf("InterfaceLiteralGrounded(%q, %q) = %t, want %t",
				testCase.literal, testCase.evidence, got, testCase.grounded)
		}
	}
}

// TestTheNarrowingRulesStillHold. The delimited-token route is the loosest of
// the three grounding grammars, so the guards that keep it honest matter more
// than the acceptance it adds.
func TestTheNarrowingRulesStillHold(t *testing.T) {
	// A bare literal authenticates nothing: any occurrence, however negated
	// its sentence, could be excerpted alone.
	if InterfaceLiteralGrounded("/logout", "/logout") {
		t.Error("a fragment that is nothing but the literal was accepted")
	}
	// A negation before it withdraws authority.
	if InterfaceLiteralGrounded("/logout", "the service must not serve /logout.") {
		t.Error("a negated sentence grounded the literal")
	}
	// Two occurrences in one fragment are ambiguous.
	if InterfaceLiteralGrounded("/logout", "POST /logout and then GET /logout.") {
		t.Error("an ambiguous fragment with two occurrences was accepted")
	}
	// A literal absent from the fragment never grounds.
	if InterfaceLiteralGrounded("/logout", "The routing layer serves POST /login.") {
		t.Error("a literal the fragment does not contain was grounded")
	}
}

// TestTheAdviceNamesKindsTheModelCanActuallyWrite.
//
// requiredKind is the validator's own bookkeeping. "output" is not a relation
// kind — the accepted kinds are "output-binding" and "state-flow" — and a
// model told "needs a output relationship" writes kind "output" and is refused
// again. Rung 151 stalled at thirteen missing sources for six attempts on
// exactly this.
func TestTheAdviceNamesKindsTheModelCanActuallyWrite(t *testing.T) {
	advice := requiredRelationshipAdvice("output")
	for _, kind := range []string{"output-binding", "state-flow"} {
		if !contains(advice, kind) {
			t.Errorf("advice for an output source omits the writable kind %q: %s", kind, advice)
		}
	}
	if contains(advice, `kind is "output"`) {
		t.Errorf("advice offers the internal token as a kind: %s", advice)
	}
	// A source that must merely be some relation's subject has no kind to name.
	if subject := requiredRelationshipAdvice("subject"); contains(subject, "kind is") {
		t.Errorf("advice invents a kind requirement for a subject source: %s", subject)
	}
	// Tokens that ARE real kinds are passed through as kinds.
	for _, kind := range []string{"coupled-record", "acceptance-oracle"} {
		if !contains(requiredRelationshipAdvice(kind), kind) {
			t.Errorf("advice for %q does not name it", kind)
		}
	}
	// Every branch says which field carries the binding.
	for _, kind := range []string{"output", "subject", "coupled-record"} {
		if !contains(requiredRelationshipAdvice(kind), "subject_source_id") {
			t.Errorf("advice for %q does not say which field binds it", kind)
		}
	}
}

func contains(haystack, needle string) bool {
	return len(haystack) >= len(needle) && strings.Contains(haystack, needle)
}

// TestEveryRelationKindStatesItsRule.
//
// The role-composition rejection used to print only what the model wrote,
// including Go's map syntax, and never the rule. For a constraint that is
// actively misleading: the roles shown satisfy every condition the message
// mentions, while the real failure is a missing relation_ids dependency the
// message never names. Rung 151 spent all eight semantics attempts here.
func TestEveryRelationKindStatesItsRule(t *testing.T) {
	kinds := []string{"coupled-record", "constraint", "feasibility", "objective",
		"output-binding", "acceptance-oracle", "state-flow", "supported-operators"}
	for _, kind := range kinds {
		rule := semanticRelationRule(kind)
		if !strings.Contains(rule, "subject_source_id") {
			t.Errorf("rule for %q does not say what the subject must be: %s", kind, rule)
		}
		if !strings.Contains(rule, "source_ids") {
			t.Errorf("rule for %q does not say what source_ids must hold: %s", kind, rule)
		}
	}
	// The kinds whose rule includes a dependency must say so, because that is
	// the half a model cannot infer from the roles it declared.
	for _, kind := range []string{"constraint", "feasibility", "objective",
		"output-binding", "acceptance-oracle"} {
		if !strings.Contains(semanticRelationRule(kind), "relation_ids") {
			t.Errorf("rule for %q omits its relation_ids requirement", kind)
		}
	}
	// An unrecognised kind gets the vocabulary rather than silence.
	if !strings.Contains(semanticRelationRule("nonsense"), "coupled-record") {
		t.Error("an unknown kind is not told which kinds exist")
	}
}

// TestObservedRolesReadAsProseNotAsAGoMap.
func TestObservedRolesReadAsProseNotAsAGoMap(t *testing.T) {
	rendered := describeObservedRoles(map[string]int{"input": 2, "output": 1})
	if strings.Contains(rendered, "map[") {
		t.Fatalf("rendered = %q, want prose rather than Go map syntax", rendered)
	}
	// Sorted, so the same relation always produces the same message and a
	// replayed rejection is comparable with the one before it.
	if rendered != `2 source(s) with role "input" and 1 source(s) with role "output"` {
		t.Fatalf("rendered = %q", rendered)
	}
	if describeObservedRoles(nil) != "no source_ids" {
		t.Fatalf("an empty role set was not named: %q", describeObservedRoles(nil))
	}
}

func TestStateFlowSurfaceDiagnosticNamesForeignAndEligibleSources(t *testing.T) {
	catalog := map[string]SemanticSource{
		"subject":        {ID: "subject", Role: "output", InterfaceNodeID: "if-node", SurfaceID: "verify"},
		"verify-token":   {ID: "verify-token", Role: "input", InterfaceNodeID: "if-node", SurfaceID: "verify"},
		"verify-status":  {ID: "verify-status", Role: "status", InterfaceNodeID: "if-node", SurfaceID: "verify"},
		"signup-address": {ID: "signup-address", Role: "input", InterfaceNodeID: "if-node", SurfaceID: "signup"},
	}
	rendered := describeStateFlowSurfaceMismatch(catalog["subject"], []string{"signup-address", "verify-token"}, catalog)
	for _, required := range []string{
		`subject surface is interface_node_id="if-node" surface_id="verify"`,
		`foreign source_ids: "signup-address" (interface_node_id="if-node" surface_id="signup")`,
		`eligible same-surface input source_ids: "verify-token"`,
	} {
		if !strings.Contains(rendered, required) {
			t.Fatalf("surface diagnostic omitted %q: %s", required, rendered)
		}
	}
	if strings.Contains(rendered, "verify-status") {
		t.Fatalf("non-input source was offered as a state-flow repair: %s", rendered)
	}
}

// TestDependencyKindsAreNamedIncludingDanglingOnes. A relation_id pointing at
// nothing is a different mistake from one pointing at the wrong kind, and the
// repair differs.
func TestDependencyKindsAreNamedIncludingDanglingOnes(t *testing.T) {
	relations := map[string]SemanticRelation{
		"relation-a": {ID: "relation-a", Kind: "coupled-record"},
	}
	rendered := describeDependencyKinds([]string{"relation-a", "relation-missing"}, relations)
	if !strings.Contains(rendered, `"relation-a" (kind "coupled-record")`) {
		t.Errorf("a resolved dependency was not named with its kind: %s", rendered)
	}
	if !strings.Contains(rendered, `"relation-missing" (no such relation)`) {
		t.Errorf("a dangling dependency was not distinguished: %s", rendered)
	}
	if describeDependencyKinds(nil, relations) != "none" {
		t.Error("an empty dependency list was not named")
	}
}
