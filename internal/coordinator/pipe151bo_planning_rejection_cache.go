package coordinator

import (
	"context"
	"strings"
)

// The run-global half of the PIPE-151bo rejection cache.
//
// The identical-rejection breaker (PIPE-151aq) stops a cascade after three
// unchanged rejections — but its streak lives in memory, so every cascade
// RE-ENTRY starts blind and pays the same rejections again. Rung 6 entered
// its interface cascade three times (15:53, 16:05, 16:45), the in-memory
// breaker fired all three times, and the run still paid eight sol turns —
// 187,374 input tokens — for one unchanged "not exactly bound" refusal.
//
// A refuse-before-call cache keyed on prompt hashes cannot close this:
// rung 6's own DB shows all eight turns carried DIFFERENT prompt hashes
// (the prompt embeds attempt-varying context), so identical inputs never
// literally recur at the byte level — while scripted test fixtures, whose
// PreparePrompt ignores context, collide on every same-phase call and a
// byte-keyed cache starves them (TestPIPE019b hung exactly that way).
// What DOES recur byte-for-byte, modulo digits, is the VALIDATOR'S verdict.
//
// So the durable key is the normalized rejection itself: every rejection
// the graph has ever retained (reply arrived, validator refused) counts
// toward the same three-strike bound the in-memory streak enforces, which
// makes the bound survive cascade re-entries — a re-entered cascade pays
// exactly one turn before the recorded history abandons it. Counting per
// normalized text instead of per consecutive streak also closes the
// PIPE-151br note: an ALTERNATING rejection pair can no longer defeat the
// breaker by interleaving.
//
// Transport-abandoned turns never count: the storage read returns only
// rejections whose reply was retained, so a dropped socket cannot walk a
// run toward abandonment.

// countIdenticalPlanningRejections reports how many retained rejections
// normalize (digit-free) to a fragment of the current retry report. The
// report wraps the validator's rejection verbatim ("Adaptive planning
// <phase> attempt N was rejected …: <rejection>"), so containment of the
// normalized rejection in the normalized report is the identity match.
func countIdenticalPlanningRejections(rejections []string, report string) int {
	normalizedReport := digitFreePlanningRejection(report)
	matched := make([]string, 0, len(rejections))
	for _, rejection := range rejections {
		normalized := digitFreePlanningRejection(rejection)
		if strings.TrimSpace(normalized) == "" {
			continue
		}
		if strings.Contains(normalizedReport, normalized) {
			matched = append(matched, normalized)
		}
	}
	count := 0
	for _, candidate := range matched {
		// PIPE-171-V2: containment is not identity. A shorter refusal the run
		// paid for once ("not exactly bound") is contained in a longer,
		// different one ("the interface is not exactly bound to the declared
		// contract"), so both counted toward a bound whose whole meaning is
		// "this same rejection recurred" — and reaching it abandons the
		// cascade, ending the run with no program written. A rejection that is
		// a proper substring of another matching rejection is the shorter,
		// different refusal and does not count as a repeat of the current one.
		if properSubstringOfAnyPlanningRejection(candidate, matched) {
			continue
		}
		count++
	}
	return count
}

// properSubstringOfAnyPlanningRejection reports whether candidate is strictly
// contained in some other matching rejection.
func properSubstringOfAnyPlanningRejection(candidate string, matched []string) bool {
	for _, other := range matched {
		if len(other) > len(candidate) && strings.Contains(other, candidate) {
			return true
		}
	}
	return false
}

// durablePlanningRejectionCount is the storage-backed count for one graph
// and one retry report. A read failure counts nothing: the in-memory
// streak remains the floor, and the durable count only ever tightens it.
func (execution *AgentExecution) durablePlanningRejectionCount(
	ctx context.Context,
	graphID string,
	report string,
) int {
	if execution == nil || execution.repositories == nil {
		return 0
	}
	rejections, err := execution.repositories.ListPlanningPhaseRejections(ctx, graphID)
	if err != nil {
		return 0
	}
	return countIdenticalPlanningRejections(rejections, report)
}
