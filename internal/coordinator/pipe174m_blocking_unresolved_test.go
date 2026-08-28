package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/planning"
)

// PIPE-174m. The live rung-6 cascade (2026-08-27) reached execution with
// every phase accepted and every hostile review cleared, then died three
// identical rejections from the seal: the interface phase had classified
// "integer division rounding behavior" as blocking-ambiguity, the compiler
// refuses that class outright, and the execution phase can never lawfully
// modify an interface artifact. Two defects, two pins: the classification
// (an entry whose own constraint bounds the choice by non-contradiction is
// the implementation-choice contract in its own words) and the futile retry
// (a compile-blocking unresolved is answer-independent, so execution refuses
// before paying for a dispatch).

func pipe174mAnswer(entries ...interfaceUnresolvedAnswer) interfacePhaseAnswer {
	return interfacePhaseAnswer{Interfaces: []interfaceAnswer{{
		ID:   "if-rpn-cli",
		Kind: "cli",
		Inputs: []interfaceInputAnswer{{
			ID: "in-expression-token", Name: "expression tokens", Transport: "argv",
			Position: 0, Cardinality: "repeated", Domain: "string",
			MissingPolicy: "unspecified", MalformedPolicy: "unspecified",
		}},
		Unresolved: entries,
	}}}
}

func pipe174mClassOf(t *testing.T, answer interfacePhaseAnswer, id string) string {
	t.Helper()
	for _, unresolved := range answer.Interfaces[0].Unresolved {
		if unresolved.ID == id {
			return unresolved.Class
		}
	}
	t.Fatalf("entry %q did not survive normalization: %+v", id, answer.Interfaces[0].Unresolved)
	return ""
}

// Both live rung-6 wordings, verbatim: attempt 3 bounded the choice by
// non-contradiction, attempt 4 reworded the same concession as consistency.
// A blocking claim must cite the evidence that distinguishes its
// alternatives; a constraint that only demands consistency concedes every
// consistent alternative is acceptable, which is the definition of
// implementation-choice.
func TestPIPE174m_AConsistencyBoundedBlockingAmbiguityIsAnImplementationChoice(t *testing.T) {
	for id, constraint := range map[string]string{
		"unresolved-division-semantics": "Division must operate over integers without contradicting the required RPN evaluation semantics.",
		"unresolved-division-rounding":  "Division must produce behavior consistent with an expression over integers.",
	} {
		answer := normalizeInterfaceUncertainty("evaluates an RPN expression", pipe174mAnswer(
			interfaceUnresolvedAnswer{
				ID: id, ScopeID: "if-rpn-cli", PolicyKind: "other",
				Field: "integer division rounding behavior", Class: "blocking-ambiguity",
				Constraint: constraint,
			}))
		if got := pipe174mClassOf(t, answer, id); got != "implementation-choice" {
			t.Fatalf("%s: an uncited blocking claim must demote to implementation-choice, got %q", id, got)
		}
	}
}

// A blocking ambiguity whose constraint claims acceptance actually
// distinguishes the alternatives is a genuine blocker and must survive.
func TestPIPE174m_AGenuineBlockingAmbiguityIsNotDemoted(t *testing.T) {
	answer := normalizeInterfaceUncertainty("evaluates an RPN expression", pipe174mAnswer(
		interfaceUnresolvedAnswer{
			ID: "unresolved-genuine", ScopeID: "if-rpn-cli", PolicyKind: "other",
			Field: "rounding direction", Class: "blocking-ambiguity",
			Constraint: "The requirement states two different rounding directions and the expected outputs differ between them.",
		}))
	if got := pipe174mClassOf(t, answer, "unresolved-genuine"); got != "blocking-ambiguity" {
		t.Fatalf("a genuinely blocking ambiguity was laundered to %q", got)
	}
}

// The demotion is gated on policy kind: a range-kind blocker whose constraint
// happens to say "contradict" is not the demotion's to touch.
func TestPIPE174m_TheDemotionIsGatedOnPolicyKindOther(t *testing.T) {
	answer := normalizeInterfaceUncertainty("evaluates an RPN expression", pipe174mAnswer(
		interfaceUnresolvedAnswer{
			ID: "unresolved-range-blocker", ScopeID: "if-rpn-cli", PolicyKind: "range",
			Field: "operand range", Class: "blocking-ambiguity",
			Constraint: "The chosen range must not contradict the requested behavior.",
		}))
	if got := pipe174mClassOf(t, answer, "unresolved-range-blocker"); got != "blocking-ambiguity" {
		t.Fatalf("the kind gate failed: range-kind blocker demoted to %q", got)
	}
}

// The coordinator's decision for the demoted entry is concrete, not the
// generic narrowest-behavior fallback.
func TestPIPE174m_DivisionRoundingDecisionIsConcrete(t *testing.T) {
	decision := implementationChoiceDecision(planning.Graph{}, planning.InterfaceUnresolved{
		ID: "unresolved-division-semantics", ScopeID: "if-rpn-cli", PolicyKind: "other",
		Field: "integer division rounding behavior", Class: planning.ResolutionImplementationChoice,
		Constraint: "Division must operate over integers without contradicting the required RPN evaluation semantics.",
	})
	if !strings.Contains(decision, "truncate") || !strings.Contains(decision, "toward zero") {
		t.Fatalf("division rounding needs a concrete truncation decision, got %q", decision)
	}
	if strings.Contains(decision, "division by zero") || strings.Contains(decision, "zero is rejected") {
		t.Fatalf("rounding must not also write the orthogonal zero-divisor policy, got %q", decision)
	}
}

func TestPIPE174m_DistinctArithmeticPolicyKindsCompileDistinctDecisions(t *testing.T) {
	for kind, want := range map[string]string{
		"division-rounding":   "truncate",
		"division-by-zero":    "reject division by zero",
		"arithmetic-overflow": "outside the selected signed integer domain",
	} {
		decision := implementationChoiceDecision(planning.Graph{}, planning.InterfaceUnresolved{
			ID: "unresolved-" + kind, ScopeID: "out-integer-result", PolicyKind: kind,
			Field: kind, Class: planning.ResolutionImplementationChoice,
		})
		if !strings.Contains(decision, want) {
			t.Fatalf("%s decision %q omitted %q", kind, decision, want)
		}
	}
}

func pipe174mFrontier(state planning.NodeState, class planning.InterfaceResolutionClass) planning.Graph {
	return planning.Graph{Nodes: []planning.Node{{
		ID: "if-rpn-cli-r2", Phase: planning.PhaseInterface, State: state,
		Interface: &planning.InterfaceSpecification{
			ID: "if-rpn-cli",
			Surfaces: []planning.InterfaceSurface{{
				ID: "if-rpn-cli",
				Unresolved: []planning.InterfaceUnresolved{{
					ID: "unresolved-division-semantics", ScopeID: "if-rpn-cli",
					PolicyKind: "other", Field: "integer division rounding behavior",
					Class: class, Constraint: "division semantics",
				}},
			}},
		},
	}}}
}

// The compiler refuses blocking-ambiguity and requires-user outright, so an
// execution dispatch against either is answer-independent waste: the guard
// must find both on accepted nodes and nothing else.
func TestPIPE174m_CompileBlockingUnresolvedIsFoundOnAcceptedNodesOnly(t *testing.T) {
	for name, tc := range map[string]struct {
		graph planning.Graph
		found bool
	}{
		"accepted blocking-ambiguity":    {pipe174mFrontier(planning.NodeAccepted, planning.ResolutionBlockingAmbiguity), true},
		"accepted requires-user":         {pipe174mFrontier(planning.NodeAccepted, planning.ResolutionRequiresUser), true},
		"accepted implementation-choice": {pipe174mFrontier(planning.NodeAccepted, planning.ResolutionImplementationChoice), false},
		"invalidated blocking-ambiguity": {pipe174mFrontier(planning.NodeInvalidated, planning.ResolutionBlockingAmbiguity), false},
	} {
		surface, blocked, found := compileBlockingInterfaceUnresolved(tc.graph)
		if found != tc.found {
			t.Fatalf("%s: found=%v, want %v", name, found, tc.found)
		}
		if found && (surface.ID != "if-rpn-cli" || blocked.ID != "unresolved-division-semantics") {
			t.Fatalf("%s: wrong attribution %q/%q", name, surface.ID, blocked.ID)
		}
	}
}

// Rung-6 attempt 5 (2026-08-27): the initial acceptance demoted the entry
// correctly, then the first interface repair re-emitted it as
// blocking-ambiguity and the repair path preserved the mutation -- the
// smuggled class reached execution compile all over again. A repair-authored
// entry passes the same burden-of-proof demotion the initial path applies.
func TestPIPE174m_ARepairCannotSmuggleTheBlockingClassBack(t *testing.T) {
	base := repairBaseGraph(planning.InterfaceUnresolved{
		ID: "unresolved-division-semantics", ScopeID: "if-stderr",
		PolicyKind: "other", Field: "integer division rounding behavior",
		Class:      "implementation-choice",
		Constraint: "Division must produce behavior consistent with an expression over integers."})
	answer := repairAnswer(interfaceUnresolvedAnswer{
		ID: "unresolved-division-semantics", ScopeID: "if-stderr",
		PolicyKind: "other", Field: "integer division rounding behavior",
		Class:      "blocking-ambiguity",
		Constraint: "Division must produce behavior consistent with an expression over integers."})
	normalized, annotations := normalizeRepairAddedUnresolved(base, answer)
	kept := normalized.Interfaces[0].Unresolved
	if len(kept) != 1 || kept[0].Class != "implementation-choice" {
		t.Fatalf("the smuggled blocking class must demote, got %+v", kept)
	}
	if len(annotations) != 1 || annotations[0].Gate != "unresolved-uncited-blocking" {
		t.Fatalf("the demotion must be recorded, got %+v", annotations)
	}
}

// PIPE-174n. The host's canned output-terminator decision must not out-rank
// a reviewed ruling: rung 6's hostile review blocked "general LF policy"
// twice (r7 and r10, 2026-08-27) while the canned arm decreed exactly that.
// The decision binds to retained acceptance evidence and says out loud that
// the rest is free.
func TestPIPE174n_TheCannedTerminatorDecisionDecreesNoGeneralPolicy(t *testing.T) {
	decision := implementationChoiceDecision(planning.Graph{}, planning.InterfaceUnresolved{
		ID: "unresolved-integer-result-terminator", ScopeID: "out-integer-result",
		PolicyKind: "output-terminator", Class: planning.ResolutionImplementationChoice,
		Constraint: "any selected behavior must not contradict retained acceptance evidence"})
	if !strings.Contains(decision, "retained acceptance expectation") ||
		!strings.Contains(decision, "free implementation choice") {
		t.Fatalf("terminator decision must bind to acceptance evidence and leave the rest free, got %q", decision)
	}
	if strings.Contains(decision, "one LF") {
		t.Fatalf("the general LF decree is back: %q", decision)
	}
}

// PIPE-174n. A lease refusal is one rejection class no matter which artifact
// it names: rung 6 alternated "unit-main" and "unit-main-test" refusals and
// each quoted name held its own identical-rejection count, so ten turns were
// paid for a mutation ruled out on turn one. Every other rejection keeps its
// quoted subject, because there a new name can be genuine progress.
func TestPIPE174n_LeaseRefusalsNormalizeAcrossArtifactNames(t *testing.T) {
	first := digitFreePlanningRejection(`Canonical execution repair group rpg_01 was refused for writing outside its lease: changed unscheduled artifact "unit-main".`)
	second := digitFreePlanningRejection(`Canonical execution repair group rpg_01 was refused for writing outside its lease: changed unscheduled artifact "unit-main-test".`)
	if first != second {
		t.Fatalf("alternating lease refusals must count as one class:\n%q\n%q", first, second)
	}
	otherA := digitFreePlanningRejection(`interface surface "if-cli" has blocking unresolved field "rounding"`)
	otherB := digitFreePlanningRejection(`interface surface "if-cli" has blocking unresolved field "overflow"`)
	if otherA == otherB {
		t.Fatal("non-lease rejections must keep their quoted subjects distinct")
	}
}
