package coordinator

import (
	"slices"
	"strings"
	"testing"
)

// PIPE-151cl: rung 6's planner proposed the semantically correct inventory
// for "treats its command-line arguments as an RPN expression" — one
// variadic argv input at position 0 — and the acceptance checks refused all
// seven example tokens eight provider turns in a row, because they demanded
// one positionally-bound input per token with the literal token in
// constraints. A single trailing variadic/repeated argv input now covers
// every argument from its position onward.

const pipe151clRequirement = "Write a command-line program that treats its " +
	"command-line arguments as a reverse Polish notation expression over " +
	"integers, supporting the operators +, -, * and /, evaluates it with a " +
	"stack, and prints only the integer result on one line. <<<ACCEPTANCE\n" +
	"args: 3 4 + 2 * 7 -\n" +
	"expected: 7\n" +
	">>>"

func pipe151clVariadicSurface() interfaceAnswer {
	return interfaceAnswer{
		ID:   "if-rpn-cli",
		Kind: "cli",
		Inputs: []interfaceInputAnswer{{
			ID:            "in-expression-token",
			Name:          "reverse Polish notation expression token",
			Transport:     "argv",
			Position:      0,
			Cardinality:   "variadic",
			Domain:        "opaque-string",
			Constraints:   []string{"a decimal integer or one of the operators + - * /"},
			MissingPolicy: "unspecified", MalformedPolicy: "unspecified",
			Evidence: []string{"treats its command-line arguments as a reverse Polish notation expression over integers"},
		}},
		Outputs: []interfaceOutputAnswer{{
			ID: "out-result", Channel: "stdout", Domain: "integer",
			Cardinality: "required-one", AdditionalOutputPolicy: "rejected",
			TerminatorPolicy: "unspecified",
			Evidence:         []string{"prints only the integer result on one line"},
		}},
	}
}

func TestPIPE151clVariadicArgvTailSelection(t *testing.T) {
	surface := pipe151clVariadicSurface()
	tail, ok := variadicArgvTail(surface)
	if !ok || tail.ID != "in-expression-token" {
		t.Fatalf("single variadic argv input was not selected as the tail: ok=%v tail=%+v", ok, tail)
	}

	two := surface
	two.Inputs = append([]interfaceInputAnswer(nil), surface.Inputs...)
	second := surface.Inputs[0]
	second.ID, second.Position = "in-second", 1
	two.Inputs = append(two.Inputs, second)
	if _, ok := variadicArgvTail(two); ok {
		t.Fatal("two variadic argv inputs have no derivable extent and must not select a tail")
	}

	trailingFixed := surface
	trailingFixed.Inputs = append([]interfaceInputAnswer(nil), surface.Inputs...)
	trailingFixed.Inputs = append(trailingFixed.Inputs, interfaceInputAnswer{
		ID: "in-after", Transport: "argv", Position: 3, Cardinality: "required-one",
	})
	if _, ok := variadicArgvTail(trailingFixed); ok {
		t.Fatal("a fixed argv input at or past the variadic one must refuse tail selection")
	}
}

func TestPIPE151clVariadicArgvSurfaceIsAcceptanceCompatible(t *testing.T) {
	example := acceptanceExample{Arguments: []string{"3", "4", "+", "2", "*", "7", "-"}, Expected: "7"}
	surface := pipe151clVariadicSurface()
	if !acceptanceInputCompatible(example, surface) {
		t.Fatal("a single trailing variadic argv input must cover every acceptance argument")
	}

	// A fixed input before the tail keeps its own position; the tail covers
	// the rest.
	mixed := surface
	mixed.Inputs = []interfaceInputAnswer{
		{ID: "in-mode", Transport: "argv", Position: 0, Cardinality: "required-one"},
		{ID: "in-rest", Transport: "argv", Position: 1, Cardinality: "variadic"},
	}
	if !acceptanceInputCompatible(example, mixed) {
		t.Fatal("fixed-then-variadic argv surface must remain compatible")
	}

	// A repeated (one-or-more) tail must consume at least one argument.
	repeated := surface
	repeated.Inputs = []interfaceInputAnswer{{ID: "in-rest", Transport: "argv", Position: 0, Cardinality: "repeated"}}
	if acceptanceInputCompatible(acceptanceExample{Expected: "7"}, repeated) {
		t.Fatal("a repeated tail with no argument to consume must be incompatible")
	}

	// A tail starting past the example's arguments binds nothing.
	late := surface
	late.Inputs = []interfaceInputAnswer{
		{ID: "in-a", Transport: "argv", Position: 0, Cardinality: "required-one"},
		{ID: "in-rest", Transport: "argv", Position: 2, Cardinality: "variadic"},
	}
	if acceptanceInputCompatible(acceptanceExample{Arguments: []string{"a"}, Expected: "7"}, late) {
		t.Fatal("a variadic tail starting past the example's arguments must be incompatible")
	}
}

func TestPIPE151clVariadicInventoryIsNotRefusedAsUnbound(t *testing.T) {
	answer := interfacePhaseAnswer{
		Interfaces: []interfaceAnswer{pipe151clVariadicSurface()},
		Evidence:   "treats its command-line arguments as a reverse Polish notation expression over integers",
	}
	if err := validateInterfaceEvidence(pipe151clRequirement, answer); err != nil &&
		strings.Contains(err.Error(), "not exactly bound") {
		t.Fatalf("the rung-6 variadic inventory was refused as unbound again: %v", err)
	}

	// The refusal itself survives for a genuinely unbound inventory, and now
	// names the variadic alternative so a retry is a repair, not a guess.
	fixed := answer
	fixed.Interfaces = append([]interfaceAnswer(nil), answer.Interfaces...)
	fixed.Interfaces[0].Inputs = []interfaceInputAnswer{{
		ID: "in-only", Transport: "argv", Position: 0, Cardinality: "required-one",
		MissingPolicy: "unspecified", MalformedPolicy: "unspecified",
		Evidence: []string{"treats its command-line arguments as a reverse Polish notation expression over integers"},
	}}
	err := validateInterfaceEvidence(pipe151clRequirement, fixed)
	if err == nil || !strings.Contains(err.Error(), "not exactly bound") {
		t.Fatalf("a single fixed argv input over seven acceptance arguments must still refuse: %v", err)
	}
	if !strings.Contains(err.Error(), "variadic argv input") {
		t.Fatalf("the unbound refusal must name the variadic alternative: %v", err)
	}
}

func TestPIPE151clVariadicAcceptanceCandidateBindsTheTailOnce(t *testing.T) {
	example := acceptanceExample{Arguments: []string{"3", "4", "+", "2", "*", "7", "-"}, Expected: "7"}
	vector, ok := acceptanceCandidate(example, pipe151clVariadicSurface())
	if !ok {
		t.Fatal("the variadic surface must produce an acceptance candidate")
	}
	if len(vector.InputBindings) != 1 {
		t.Fatalf("the tail must bind exactly once, got %d bindings: %+v", len(vector.InputBindings), vector.InputBindings)
	}
	binding := vector.InputBindings[0]
	if binding.InputID != "in-expression-token" || binding.Position != 0 || binding.Value != "" ||
		!slices.Equal(binding.Values, []string{"3", "4", "+", "2", "*", "7", "-"}) {
		t.Fatalf("the tail binding must carry the ordered argv tokens without joining them: %+v", binding)
	}
	if vector.RawOutput == nil || vector.RawOutput.Value != "7" || vector.RawOutput.Bytes != "7" || vector.RawOutput.Terminator != "none" {
		t.Fatalf("the raw stdout oracle must survive the variadic path: %+v", vector.RawOutput)
	}
}

func TestRPNVariadicChoicesUseCanonicalDomainLeaves(t *testing.T) {
	surface := pipe151clVariadicSurface()
	surface.Unresolved = []interfaceUnresolvedAnswer{
		{ID: "unresolved-extra-arguments", ScopeID: surface.ID, PolicyKind: "extra-input", Field: "extra arguments", Class: "implementation-choice", Constraint: "preserve acceptance"},
		{ID: "unresolved-incomplete-expression", ScopeID: surface.Inputs[0].ID, PolicyKind: "malformed", Field: "incomplete expression", Class: "implementation-choice", Constraint: "preserve acceptance"},
		{ID: "unresolved-division-rounding", ScopeID: "semantic-rpn-evaluation", PolicyKind: "division-rounding", Field: "division rounding", Class: "implementation-choice", Constraint: "preserve acceptance"},
		{ID: "unresolved-arithmetic-overflow", ScopeID: "semantic-rpn-evaluation", PolicyKind: "arithmetic-overflow", Field: "overflow", Class: "implementation-choice", Constraint: "preserve acceptance"},
	}
	normalized := normalizeInterfaceUncertainty(pipe151clRequirement, interfacePhaseAnswer{Interfaces: []interfaceAnswer{surface}})
	choices := normalized.Interfaces[0].Unresolved
	want := map[string]bool{
		"unresolved-integer-domain":          false,
		"unresolved-arithmetic-overflow":     false,
		"unresolved-division-rounding":       false,
		"unresolved-division-by-zero":        false,
		"unresolved-final-stack-cardinality": false,
	}
	for _, choice := range choices {
		if choice.ID == "unresolved-extra-arguments" || choice.ID == "unresolved-incomplete-expression" || choice.PolicyKind == "extra-input" {
			t.Fatalf("obsolete or overlapping RPN choice survived: %#v", choice)
		}
		if _, ok := want[choice.ID]; ok {
			want[choice.ID] = true
			if choice.ScopeID != surface.Inputs[0].ID {
				t.Errorf("canonical RPN choice %q retained invented scope %q", choice.ID, choice.ScopeID)
			}
		}
	}
	for id, found := range want {
		if !found {
			t.Errorf("canonical RPN choice %q missing from %#v", id, choices)
		}
	}
}

func TestPIPE151clSingleVariadicArgvNormalizesItsTransportCoordinates(t *testing.T) {
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{
		ID: "if-rpn-cli", Kind: "cli",
		Inputs: []interfaceInputAnswer{{
			ID: "in-expression-token", Name: "expression token", Transport: "argv",
			Position: -1, Key: "arguments", Cardinality: "variadic", Domain: "opaque-string",
			MissingPolicy: "unspecified", MalformedPolicy: "unspecified",
		}},
	}}}
	normalized := normalizeInterfaceUncertainty("treat command-line arguments as an RPN expression", answer)
	input := normalized.Interfaces[0].Inputs[0]
	if input.Position != 0 || input.Key != "" || input.Cardinality != "variadic" {
		t.Fatalf("single argv tail was not normalized without changing meaning: %#v", input)
	}
}

func TestInterfaceUnresolvedCanonicalizesQualifiedChildScope(t *testing.T) {
	surface := interfaceAnswer{
		ID: "if-rpn-cli", Kind: "cli",
		Inputs: []interfaceInputAnswer{{ID: "in-expression-args", Transport: "argv", Position: 0, Cardinality: "variadic"}},
		Unresolved: []interfaceUnresolvedAnswer{{
			ID: "unresolved-division", ScopeID: "if-rpn-cli/in-expression-args",
			PolicyKind: "division-rounding", Field: "operator /", Class: "implementation-choice", Constraint: "must preserve acceptance",
		}},
	}
	canonicalizeInterfacePolicyScopes(&surface)
	if got := surface.Unresolved[0].ScopeID; got != "in-expression-args" {
		t.Fatalf("qualified child scope=%q, want canonical child identity", got)
	}
}

func TestInterfaceUnresolvedAdmitsDeferredSemanticScope(t *testing.T) {
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{
		ID: "if-rpn-cli", Kind: "cli",
		DeferredSemantics: []interfaceDeferredSemanticAnswer{{
			ID: "semantic-rpn-evaluation", Statement: "Evaluate the RPN expression.", Evidence: []string{"evaluates it with a stack"},
		}},
		Unresolved: []interfaceUnresolvedAnswer{{
			ID: "unresolved-overflow", ScopeID: "semantic-rpn-evaluation", PolicyKind: "arithmetic-overflow",
			Field: "integer arithmetic", Class: "implementation-choice", Constraint: "must preserve acceptance",
		}},
	}}}
	normalized, annotations := normalizeInterfaceUnresolved(answer)
	if len(annotations) != 0 || len(normalized.Interfaces[0].Unresolved) != 1 ||
		normalized.Interfaces[0].Unresolved[0].ScopeID != "semantic-rpn-evaluation" {
		t.Fatalf("deferred semantic choice was not retained: normalized=%#v annotations=%#v", normalized, annotations)
	}
}
