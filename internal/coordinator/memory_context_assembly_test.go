package coordinator

import (
	"strings"
	"testing"

	agentloop "codeflux.dev/codeflux/internal/agent"
)

// MEM-043. Three lanes wrote into one context window and each bounded itself
// alone. These tests hold the two properties that makes it one window: the
// total respects one bound, and a reader can tell which bound bound.

func laneOfSize(name string, bytes int) memoryContextLane {
	return memoryContextLane{name: name, items: []agentloop.RepositoryContextItem{
		agentContextItem(name, strings.Repeat("x", bytes-len(name))),
	}}
}

// TestAssembleMemoryContext_RespectsOneBoundAcrossLanes is the ticket.
func TestAssembleMemoryContext_RespectsOneBoundAcrossLanes(t *testing.T) {
	assembly := assembleMemoryContext(
		laneOfSize("reusable-atoms", 12_000),
		laneOfSize("verified-project-memory", 16_000),
		laneOfSize("preventive-lessons", 6_000),
	)
	if assembly.spentBytes > memoryContextBudgetBytes {
		t.Fatalf("spent %d bytes against a %d-byte budget: the lanes are still bounding themselves",
			assembly.spentBytes, memoryContextBudgetBytes)
	}
	// The two that fit are the two the declared order prefers.
	if strings.Join(assembly.admitted, ",") != "reusable-atoms,verified-project-memory" {
		t.Fatalf("admitted = %v, want the first two lanes in declared order", assembly.admitted)
	}
	if len(assembly.dropped) != 1 || assembly.dropped[0] != "preventive-lessons" {
		t.Fatalf("dropped = %v, want the lane that did not fit", assembly.dropped)
	}
}

// TestAssembleMemoryContext_NamesWhichBoundBound: "something was left out" and
// "the window ran out" versus "the manifest ran out" justify different fixes,
// and a dropped count alone cannot tell them apart.
func TestAssembleMemoryContext_NamesWhichBoundBound(t *testing.T) {
	byteBound := assembleMemoryContext(
		laneOfSize("reusable-atoms", memoryContextBudgetBytes),
		laneOfSize("verified-project-memory", 4_000),
	)
	if byteBound.stopReason != memoryContextByteBound {
		t.Fatalf("stop reason = %q, want %q", byteBound.stopReason, memoryContextByteBound)
	}

	var crowded []agentloop.RepositoryContextItem
	for index := 0; index <= memoryContextBudgetItems; index++ {
		crowded = append(crowded, agentContextItem("item", "small"))
	}
	itemBound := assembleMemoryContext(memoryContextLane{name: "reusable-atoms", items: crowded})
	if itemBound.stopReason != memoryContextItemBound {
		t.Fatalf("stop reason = %q, want %q", itemBound.stopReason, memoryContextItemBound)
	}
	if itemBound.spentBytes != 0 {
		t.Fatalf("spent %d bytes on a lane that was refused", itemBound.spentBytes)
	}
}

// TestAssembleMemoryContext_EverythingFittingIsUnchanged: identity-ordered and
// behaviour-preserving is what makes this safe to land before anyone has tuned
// what should win a contest.
func TestAssembleMemoryContext_EverythingFittingIsUnchanged(t *testing.T) {
	atoms := laneOfSize("reusable-atoms", 400)
	artifacts := laneOfSize("verified-project-memory", 400)
	lessons := laneOfSize("preventive-lessons", 400)

	assembly := assembleMemoryContext(atoms, artifacts, lessons)
	if assembly.stopReason != "" {
		t.Fatalf("stop reason = %q for a context that fits", assembly.stopReason)
	}
	if len(assembly.items) != 3 {
		t.Fatalf("assembled %d item(s), want all three", len(assembly.items))
	}
	for index, want := range []string{"reusable-atoms", "verified-project-memory", "preventive-lessons"} {
		if assembly.items[index].Path != want {
			t.Fatalf("item %d = %q, want %q: the concatenation order is the priority order",
				index, assembly.items[index].Path, want)
		}
	}
}

// TestAssembleMemoryContext_ADroppedLaneLosesItsReportingInstructionToo is why
// a lane is admitted whole.
//
// Two of the three lanes emit a body plus an instruction naming the exact
// candidates the body showed. Admitting the instruction alone would ask a run
// to report on memory it was never shown.
func TestAssembleMemoryContext_ADroppedLaneLosesItsReportingInstructionToo(t *testing.T) {
	pair := memoryContextLane{name: "verified-project-memory", items: []agentloop.RepositoryContextItem{
		agentContextItem("verified-project-memory", strings.Repeat("x", memoryContextBudgetBytes)),
		agentContextItem("memory-influence-reporting", "report on candidate c-1"),
	}}
	assembly := assembleMemoryContext(laneOfSize("reusable-atoms", 4_000), pair)

	for _, item := range assembly.items {
		if item.Path == "memory-influence-reporting" {
			t.Fatal("a dropped lane's reporting instruction survived: the run would be asked to report on memory it never saw")
		}
	}
	if len(assembly.dropped) != 1 {
		t.Fatalf("dropped = %v, want the whole lane", assembly.dropped)
	}
}

// TestAssembleMemoryContext_SkipsRatherThanStops: the lanes have very different
// sizes, and stopping at the first refusal would cost a small lane its place
// for no reason anybody could state.
func TestAssembleMemoryContext_SkipsRatherThanStops(t *testing.T) {
	assembly := assembleMemoryContext(
		laneOfSize("reusable-atoms", memoryContextBudgetBytes+1),
		laneOfSize("preventive-lessons", 500),
	)
	if len(assembly.admitted) != 1 || assembly.admitted[0] != "preventive-lessons" {
		t.Fatalf("admitted = %v, want the small lane that still fitted", assembly.admitted)
	}
	if assembly.stopReason != memoryContextByteBound {
		t.Fatalf("stop reason = %q, want the refusal recorded even though the assembly continued",
			assembly.stopReason)
	}
}

// TestMemoryContextAssembly_SummaryStatesTheBoundAndTheLanes: the summary is
// the only place a reader learns the window was contested at all.
func TestMemoryContextAssembly_SummaryStatesTheBoundAndTheLanes(t *testing.T) {
	assembly := assembleMemoryContext(
		laneOfSize("reusable-atoms", memoryContextBudgetBytes),
		laneOfSize("preventive-lessons", 4_000),
	)
	summary := assembly.summary()
	for _, want := range []string{"reusable-atoms", "preventive-lessons", memoryContextByteBound} {
		if !strings.Contains(summary, want) {
			t.Fatalf("summary %q omits %q", summary, want)
		}
	}
	evidence := assembly.evidence()
	if evidence["stop_reason"] != memoryContextByteBound {
		t.Fatalf("evidence = %#v, want the stop reason recorded", evidence)
	}
	if _, recorded := evidence["dropped"]; !recorded {
		t.Fatalf("evidence = %#v, want the dropped lanes named", evidence)
	}
}

// TestMemoryContextAssembly_EmptyLanesAreNotLanes: a lane that found nothing is
// not a lane that lost a contest, and reporting it as dropped would be a
// contest nobody had.
func TestMemoryContextAssembly_EmptyLanesAreNotLanes(t *testing.T) {
	assembly := assembleMemoryContext(
		memoryContextLane{name: "reusable-atoms"},
		laneOfSize("preventive-lessons", 400),
	)
	if len(assembly.dropped) != 0 {
		t.Fatalf("dropped = %v, want nothing: an empty lane lost no contest", assembly.dropped)
	}
	if assembly.stopReason != "" {
		t.Fatalf("stop reason = %q for a context that fits", assembly.stopReason)
	}
}
