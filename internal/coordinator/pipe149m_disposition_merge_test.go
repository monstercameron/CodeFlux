package coordinator

import (
	"reflect"
	"strings"
	"testing"
)

// PIPE-149m. A disposition collection merges by its composite identity, so two
// repair groups touching two different dispositions integrate instead of
// colliding -- and two groups touching the SAME one still conflict.

func disposition(node, obligation, evidence string) map[string]any {
	return map[string]any{
		"PhaseNodeID":       node,
		"InputObligationID": obligation,
		"Kind":              "discharge",
		"Evidence":          evidence,
	}
}

func TestPIPE149m_ADispositionHasAStableCompositeIdentity(t *testing.T) {
	id := planningObjectID(disposition("if-inventory-r4", "interface-obligation-inventory", "e"))
	if id == "" {
		t.Fatal("a disposition must be identifiable, or its collection merges as an unkeyed list")
	}
	other := planningObjectID(disposition("if-inventory-r4", "architecture-obligation-program", "e"))
	if id == other {
		t.Fatal("two dispositions on the same node for different obligations must not share an identity")
	}
	// Evidence is content, not identity: the same disposition edited by two
	// groups has to collide rather than duplicate.
	same := planningObjectID(disposition("if-inventory-r4", "interface-obligation-inventory", "changed"))
	if id != same {
		t.Fatal("identity must not depend on the disposition's content")
	}
	if !strings.HasPrefix(id, "disposition\x00") {
		t.Fatalf("the composite identity must be namespaced so it cannot collide with a real id, got %q", id)
	}
}

func TestPIPE149m_ADispositionListIsTreatedAsIdentified(t *testing.T) {
	values := []any{
		disposition("node-a", "obligation-one", "e"),
		disposition("node-a", "obligation-two", "e"),
	}
	if !planningListHasStableIDs(values) {
		t.Fatal("a disposition list must qualify for identified-collection merging")
	}
}

// The rung-151 pass-6 case: two groups changed two DIFFERENT dispositions and
// the whole integration was refused.
func TestPIPE149m_DisjointDispositionWritesIntegrate(t *testing.T) {
	base := []any{
		disposition("node-a", "obligation-one", "base"),
		disposition("node-b", "obligation-two", "base"),
	}
	left := []any{
		disposition("node-a", "obligation-one", "left-changed"),
		disposition("node-b", "obligation-two", "base"),
	}
	right := []any{
		disposition("node-a", "obligation-one", "base"),
		disposition("node-b", "obligation-two", "right-changed"),
	}
	merged, err := mergePlanningJSON(base, left, right, "$/Dispositions")
	if err != nil {
		t.Fatalf("two groups writing different dispositions must integrate: %v", err)
	}
	list, ok := merged.([]any)
	if !ok || len(list) != 2 {
		t.Fatalf("the merge must keep both dispositions, got %#v", merged)
	}
	var evidence []string
	for _, value := range list {
		object := value.(map[string]any)
		evidence = append(evidence, object["Evidence"].(string))
	}
	want := []string{"left-changed", "right-changed"}
	if !reflect.DeepEqual(evidence, want) {
		t.Fatalf("each group's own write must survive, got %v want %v", evidence, want)
	}
}

// The property the fix must not cost: a genuine collision still refuses.
func TestPIPE149m_ConflictingWritesToOneDispositionStillRefuse(t *testing.T) {
	base := []any{disposition("node-a", "obligation-one", "base")}
	left := []any{disposition("node-a", "obligation-one", "left")}
	right := []any{disposition("node-a", "obligation-one", "right")}
	if _, err := mergePlanningJSON(base, left, right, "$/Dispositions"); err == nil {
		t.Fatal("two groups writing the SAME disposition differently must still conflict")
	}
}

// A record with neither an id nor the composite pair stays unidentified, so
// the change cannot accidentally widen keyed merging to arbitrary objects.
func TestPIPE149m_UnrelatedObjectsStayUnidentified(t *testing.T) {
	for name, object := range map[string]map[string]any{
		"empty":              {},
		"only a phase node":  {"PhaseNodeID": "node-a"},
		"only an obligation": {"InputObligationID": "obligation-one"},
		"unrelated fields":   {"kind": "discharge", "evidence": "e"},
	} {
		if got := planningObjectID(object); got != "" {
			t.Fatalf("%s must stay unidentified, got %q", name, got)
		}
	}
}

// PIPE-149p. planning.Edge is {From, To, Kind} and nothing else, so the whole
// value is its identity and an identified merge is total for the collection.

func edge(from, to, kind string) map[string]any {
	return map[string]any{"From": from, "To": to, "Kind": kind}
}

func TestPIPE149p_AnEdgeIsIdentifiedByItsWholeValue(t *testing.T) {
	id := planningObjectID(edge("node-a", "node-b", "compiled-to"))
	if id == "" {
		t.Fatal("an edge must be identifiable, or the edge set merges as an unkeyed list")
	}
	if id == planningObjectID(edge("node-a", "node-b", "grounded-in")) {
		t.Fatal("kind is part of an edge's identity")
	}
	if id == planningObjectID(edge("node-a", "node-c", "compiled-to")) {
		t.Fatal("the endpoints are part of an edge's identity")
	}
	if !strings.HasPrefix(id, "edge\x00") {
		t.Fatalf("the composite identity must be namespaced, got %q", id)
	}
}

// The rung-151 pass-9 case: two groups added two different edges.
func TestPIPE149p_DisjointEdgeAdditionsIntegrate(t *testing.T) {
	base := []any{edge("node-a", "node-b", "compiled-to")}
	left := []any{edge("node-a", "node-b", "compiled-to"), edge("node-c", "node-d", "compiled-to")}
	right := []any{edge("node-a", "node-b", "compiled-to"), edge("node-e", "node-f", "grounded-in")}
	merged, err := mergePlanningJSON(base, left, right, "$/Edges")
	if err != nil {
		t.Fatalf("two groups adding different edges must integrate: %v", err)
	}
	list, ok := merged.([]any)
	if !ok || len(list) != 3 {
		t.Fatalf("both additions must survive alongside the base edge, got %#v", merged)
	}
}

// An object that merely happens to carry these three keys among others is not
// an edge, so the identity must not be claimed for it.
func TestPIPE149p_OnlyAThreeFieldEdgeIsIdentified(t *testing.T) {
	richer := edge("node-a", "node-b", "compiled-to")
	richer["Evidence"] = "something"
	if got := planningObjectID(richer); got != "" {
		t.Fatalf("a four-field object is not an edge and must stay unidentified, got %q", got)
	}
}
