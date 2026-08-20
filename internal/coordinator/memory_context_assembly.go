package coordinator

import (
	"fmt"
	"sort"
	"strings"

	agentloop "codeflux.dev/codeflux/internal/agent"
)

// MEM-043: the three pre-work memory lanes write into ONE context window and
// until now each bounded itself alone.
//
// Reusable atoms allowed 4 items and 12,000 bytes of source
// (memory_preflight.go), verified project memory 8 items and 16,000 bytes
// (eligible_memory_preflight.go), preventive lessons 4 statements
// (run_lessons.go). Nothing added those up, so the worst case was whatever the
// three happened to sum to, and no lane could tell that another had already
// spent the window.
//
// retrieval.MaximumPresentedItems (= 20) is deliberately NOT reconciled here,
// because it never composed with these at all: it bounds the in-process
// PreWorkGateResult the API returns for a frontend to render. Injection reads
// the DURABLE candidate set back from storage instead, so that constant has
// never bounded a prompt. Recorded rather than quietly widened.
const (
	// memoryContextBudgetBytes is the one bound the three lanes spend.
	//
	// It is the sum of the two largest private caps, so any two lanes can still
	// fill completely and only a genuine three-way contest costs anything. The
	// number is here, once, so changing it is a decision rather than a drift
	// across three files.
	memoryContextBudgetBytes = 28_000
	// memoryContextBudgetItems bounds context ITEMS, not memories: each lane
	// packs its memories into one body item plus at most one reporting
	// instruction. It exists to bound the manifest a prompt carries, not to
	// re-cap what the lanes already cap.
	memoryContextBudgetItems = 8
)

// memoryContextLane is one lane's fully rendered contribution.
//
// A lane is admitted WHOLE or dropped whole. Its items are already internally
// bounded and ranked, and two of the three lanes emit a body item plus a
// reporting instruction that names the exact candidates the body showed --
// admitting the instruction without the body would ask a run to report on
// memory it was never shown, and admitting the body without the instruction
// would collect no influence for memory it was. Neither is a state worth
// having in exchange for packing a few hundred more bytes.
type memoryContextLane struct {
	name  string
	items []agentloop.RepositoryContextItem
}

// memoryContextAssembly is what one assembly decided, kept so a reader can
// tell a context that carried everything from one that carried what fitted.
type memoryContextAssembly struct {
	items []agentloop.RepositoryContextItem
	// admitted and dropped name lanes, in the order they were offered.
	admitted []string
	dropped  []string
	// stopReason names which bound bound, or is empty when every lane fitted.
	// A count of dropped lanes says something was left out; only this says
	// whether the window or the manifest is what ran out, and those justify
	// different fixes.
	stopReason string
	spentBytes int
}

const (
	memoryContextByteBound = "context-byte-bound"
	memoryContextItemBound = "context-item-bound"
)

// assembleMemoryContext admits lanes in the declared order under one bound.
//
// ORDER IS PRIORITY, and it is the order the three lanes were already
// concatenated in, so this is behaviour-preserving for every context that fits
// -- which is the point: the arbitration can land before anyone has tuned what
// should win, and tuning it later is then one list rather than three files.
//
// A lane that does not fit is skipped rather than ending the assembly: the
// lanes have very different sizes, and stopping at the first refusal would let
// one large lane cost a small one its place for no reason anybody could state.
func assembleMemoryContext(lanes ...memoryContextLane) memoryContextAssembly {
	assembly := memoryContextAssembly{}
	remainingBytes := memoryContextBudgetBytes
	remainingItems := memoryContextBudgetItems
	for _, lane := range lanes {
		if len(lane.items) == 0 {
			continue
		}
		cost := 0
		for _, item := range lane.items {
			cost += len(item.ContentRedacted) + len(item.Path)
		}
		switch {
		case len(lane.items) > remainingItems:
			assembly.dropped = append(assembly.dropped, lane.name)
			if assembly.stopReason == "" {
				assembly.stopReason = memoryContextItemBound
			}
		case cost > remainingBytes:
			assembly.dropped = append(assembly.dropped, lane.name)
			if assembly.stopReason == "" {
				assembly.stopReason = memoryContextByteBound
			}
		default:
			remainingBytes -= cost
			remainingItems -= len(lane.items)
			assembly.spentBytes += cost
			assembly.admitted = append(assembly.admitted, lane.name)
			assembly.items = append(assembly.items, lane.items...)
		}
	}
	return assembly
}

// summary is the one line a reader gets about the window itself.
func (assembly memoryContextAssembly) summary() string {
	base := fmt.Sprintf("memory context: %d/%d bytes across lane(s) %s",
		assembly.spentBytes, memoryContextBudgetBytes, laneList(assembly.admitted))
	if len(assembly.dropped) == 0 {
		return base
	}
	return base + fmt.Sprintf("; dropped %s at the %s",
		laneList(assembly.dropped), assembly.stopReason)
}

func (assembly memoryContextAssembly) evidence() map[string]any {
	evidence := map[string]any{
		"budget_bytes": memoryContextBudgetBytes,
		"spent_bytes":  assembly.spentBytes,
		"admitted":     append([]string(nil), assembly.admitted...),
	}
	if len(assembly.dropped) > 0 {
		evidence["dropped"] = append([]string(nil), assembly.dropped...)
		evidence["stop_reason"] = assembly.stopReason
	}
	return evidence
}

func laneList(lanes []string) string {
	if len(lanes) == 0 {
		return "none"
	}
	ordered := append([]string(nil), lanes...)
	sort.Strings(ordered)
	return strings.Join(ordered, ", ")
}
