package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/planning"
)

// unresolvedFixture is one surface with enough real artifacts that a scope ID
// can be either valid or invalid on purpose.
func unresolvedFixture(entries ...interfaceUnresolvedAnswer) interfacePhaseAnswer {
	return interfacePhaseAnswer{Interfaces: []interfaceAnswer{{
		ID:   "if-http",
		Kind: "api",
		Inputs: []interfaceInputAnswer{
			{ID: "in-signup-address"},
			{ID: "in-login-password"},
		},
		Outputs:    []interfaceOutputAnswer{{ID: "out-login-response"}},
		Statuses:   []interfaceStatusAnswer{{ID: "status-409"}},
		Unresolved: entries,
	}}}
}

func TestRepairAddedUnresolvedFillsDefinitionalShapeWithoutInventingPolicy(t *testing.T) {
	entry := interfaceUnresolvedAnswer{ID: "unresolved-error-channel", ScopeID: "if-http", PolicyKind: "other", Constraint: "must not contradict Print nothing else"}
	normalized, annotations := normalizeRepairAddedUnresolved(planning.Graph{}, unresolvedFixture(entry))
	got := normalized.Interfaces[0].Unresolved
	if len(got) != 1 || got[0].PolicyKind != "error-channel" || got[0].Class != "implementation-choice" || got[0].Field != "error channel behavior" || got[0].Constraint != entry.Constraint {
		t.Fatalf("repair child was not canonically completed: %#v", got)
	}
	if len(annotations) != 3 {
		t.Fatalf("every host-filled scalar must remain auditable, got %+v", annotations)
	}
	if err := refusedDroppedInterfaceRepairLeaf(annotations); err != nil {
		t.Fatalf("definitional scalar completion was treated as a lossy repair: %v", err)
	}
}

func soundUnresolved(id, scope, kind string) interfaceUnresolvedAnswer {
	return interfaceUnresolvedAnswer{
		ID:         id,
		ScopeID:    scope,
		PolicyKind: kind,
		Field:      "encoding",
		Class:      "implementation-choice",
		Constraint: "no choice may contradict the requested behavior",
	}
}

func unresolvedIDs(answer interfacePhaseAnswer) []string {
	var ids []string
	for _, surface := range answer.Interfaces {
		for _, entry := range surface.Unresolved {
			ids = append(ids, entry.ID)
		}
	}
	return ids
}

func TestPIPE149a_ASoundUnresolvedListIsLeftAlone(t *testing.T) {
	answer := unresolvedFixture(
		soundUnresolved("unresolved-a", "in-signup-address", "missing"),
		soundUnresolved("unresolved-b", "in-signup-address", "malformed"),
		soundUnresolved("unresolved-c", "if-http", "other"),
	)
	normalized, annotations := normalizeInterfaceUnresolved(answer)
	if len(annotations) != 0 {
		t.Fatalf("a sound list must produce no annotations, got %d: %+v", len(annotations), annotations)
	}
	if got := unresolvedIDs(normalized); len(got) != 3 {
		t.Fatalf("a sound list must survive intact, got %v", got)
	}
}

// The exact defect rung 151's 2026-08-22 pass 1 spent a provider turn on.
func TestPIPE149a_ADuplicateScopePolicyPairIsDroppedNotRefused(t *testing.T) {
	answer := unresolvedFixture(
		soundUnresolved("unresolved-signup-overflow", "if-http", "other"),
		soundUnresolved("unresolved-collapsed-overflow", "if-http", "other"),
	)
	normalized, annotations := normalizeInterfaceUnresolved(answer)
	got := unresolvedIDs(normalized)
	if len(got) != 1 || got[0] != "unresolved-signup-overflow" {
		t.Fatalf("the FIRST entry must be the one retained, got %v", got)
	}
	if len(annotations) != 1 || annotations[0].Gate != "unresolved-duplicate-policy" {
		t.Fatalf("the drop must be recorded as an annotation, got %+v", annotations)
	}
	if annotations[0].Class != interfaceGateAdvisoryAnnotate {
		t.Fatalf("a dropped question is advisory, got class %q", annotations[0].Class)
	}
	if !strings.Contains(annotations[0].Before, "unresolved-collapsed-overflow") {
		t.Fatalf("the annotation must say what was removed, got %q", annotations[0].Before)
	}
}

// The second defect from the same pass.
func TestPIPE149a_AnUnknownScopeIsDroppedNotRefused(t *testing.T) {
	answer := unresolvedFixture(
		soundUnresolved("unresolved-signup-encoding", "if-http-signup", "missing"),
	)
	normalized, annotations := normalizeInterfaceUnresolved(answer)
	if got := unresolvedIDs(normalized); len(got) != 0 {
		t.Fatalf("an entry scoped to a nonexistent artifact must not survive, got %v", got)
	}
	if len(annotations) != 1 || annotations[0].Gate != "unresolved-unknown-scope" {
		t.Fatalf("expected one unknown-scope annotation, got %+v", annotations)
	}
	if !strings.Contains(annotations[0].Note, "if-http-signup") {
		t.Fatalf("the note must name the scope that did not exist, got %q", annotations[0].Note)
	}
}

func TestPIPE149a_AnUnsupportedPolicyKindIsRetypedRatherThanDropped(t *testing.T) {
	entry := soundUnresolved("unresolved-a", "in-signup-address", "missing_policy")
	normalized, annotations := normalizeInterfaceUnresolved(unresolvedFixture(entry))
	surface := normalized.Interfaces[0]
	if len(surface.Unresolved) != 1 {
		t.Fatalf("a retypeable entry must survive, got %d", len(surface.Unresolved))
	}
	if surface.Unresolved[0].PolicyKind != "other" {
		t.Fatalf("policy_kind must be retyped to the catch-all, got %q", surface.Unresolved[0].PolicyKind)
	}
	if len(annotations) != 1 || annotations[0].Class != interfaceGateMechanicalCorrectable {
		t.Fatalf("a retype is mechanical-correctable, got %+v", annotations)
	}
}

func TestPIPE149a_AnUnsupportedClassIsRetypedToTheWeakestClass(t *testing.T) {
	entry := soundUnresolved("unresolved-a", "in-signup-address", "missing")
	entry.Class = "unknown-class"
	normalized, annotations := normalizeInterfaceUnresolved(unresolvedFixture(entry))
	if got := normalized.Interfaces[0].Unresolved[0].Class; got != "implementation-choice" {
		t.Fatalf("class must be retyped to implementation-choice, got %q", got)
	}
	if len(annotations) != 1 || annotations[0].Field != "class" {
		t.Fatalf("expected one class annotation, got %+v", annotations)
	}
}

func TestPIPE149a_PreservedFreedomSurvivesNormalization(t *testing.T) {
	entry := soundUnresolved("unresolved-output-terminator", "out-login-response", "output-terminator")
	entry.Class = "preserved-freedom"
	normalized, annotations := normalizeInterfaceUnresolved(unresolvedFixture(entry))
	if got := normalized.Interfaces[0].Unresolved[0].Class; got != "preserved-freedom" {
		t.Fatalf("host-owned retained freedom must not be laundered into an implementation choice, got %q", got)
	}
	if len(annotations) != 0 {
		t.Fatalf("a supported authority class must not produce a correction annotation, got %+v", annotations)
	}
}

func TestPIPE149a_ContentlessAndAnonymousEntriesAreDropped(t *testing.T) {
	empty := soundUnresolved("unresolved-empty", "in-signup-address", "missing")
	empty.Constraint = "   "
	noField := soundUnresolved("unresolved-nofield", "in-login-password", "missing")
	noField.Field = ""
	anonymous := soundUnresolved("  ", "if-http", "other")
	normalized, annotations := normalizeInterfaceUnresolved(
		unresolvedFixture(empty, noField, anonymous))
	if got := unresolvedIDs(normalized); len(got) != 0 {
		t.Fatalf("no contentless entry may survive, got %v", got)
	}
	if len(annotations) != 3 {
		t.Fatalf("every drop must be recorded, got %d: %+v", len(annotations), annotations)
	}
}

func TestPIPE149a_ADuplicateIDKeepsTheFirst(t *testing.T) {
	answer := unresolvedFixture(
		soundUnresolved("unresolved-a", "in-signup-address", "missing"),
		soundUnresolved("unresolved-a", "in-login-password", "malformed"),
	)
	normalized, annotations := normalizeInterfaceUnresolved(answer)
	surface := normalized.Interfaces[0]
	if len(surface.Unresolved) != 1 || surface.Unresolved[0].ScopeID != "in-signup-address" {
		t.Fatalf("the first entry under a reused id is the one retained, got %+v", surface.Unresolved)
	}
	if len(annotations) != 1 || annotations[0].Gate != "unresolved-duplicate-id" {
		t.Fatalf("expected one duplicate-id annotation, got %+v", annotations)
	}
}

// Normalization must never invent a question. Every surviving entry has to be
// one the model wrote, field for field apart from the recorded retypes.
func TestPIPE149a_NormalizationNeverInventsAnEntry(t *testing.T) {
	answer := unresolvedFixture(
		soundUnresolved("unresolved-a", "in-signup-address", "missing"),
		soundUnresolved("unresolved-bad", "nowhere", "missing"),
	)
	normalized, _ := normalizeInterfaceUnresolved(answer)
	for _, entry := range normalized.Interfaces[0].Unresolved {
		if entry.ID != "unresolved-a" {
			t.Fatalf("only an original entry may survive, found %q", entry.ID)
		}
		if entry.Constraint != "no choice may contradict the requested behavior" {
			t.Fatalf("the model's own constraint must be preserved verbatim, got %q", entry.Constraint)
		}
	}
}

// The scope universe must be the validator's own, or normalization would drop
// entries the validator would have accepted (or keep ones it refuses).
func TestPIPE149a_TheScopeUniverseIncludesGrammarsAndSegments(t *testing.T) {
	surface := interfaceAnswer{
		ID:       "if-cli",
		Inputs:   []interfaceInputAnswer{{ID: "in-one"}},
		Outputs:  []interfaceOutputAnswer{{ID: "out-one"}},
		Statuses: []interfaceStatusAnswer{{ID: "status-one"}},
		Grammars: []interfaceGrammarAnswer{{
			ID:       "grammar-stdin",
			Segments: []interfaceGrammarSegmentAnswer{{ID: "segment-head"}},
		}},
	}
	universe := unresolvedScopeUniverse(surface)
	for _, id := range []string{"if-cli", "in-one", "out-one", "status-one", "grammar-stdin", "segment-head"} {
		if !universe[id] {
			t.Fatalf("%q must be a valid unresolved scope", id)
		}
	}
	if universe["in-absent"] {
		t.Fatal("an artifact the surface does not declare must not be a valid scope")
	}
}
