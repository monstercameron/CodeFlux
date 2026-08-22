package planning

import (
	"errors"
	"fmt"
)

// R38-TEST-002. Extends R38-TEST-001's mutation_classification.go rather
// than rivaling it: DeriveMutationOperators and MutationScoringLedger stay
// exactly as R38-TEST-001 left them, and everything here either exercises
// them (the fuzz invariants, metamorphic properties, and graph-specific
// adversarial cases live in mutation_fuzz_properties_test.go) or supplies a
// second, independent way to compute the one number Score derives
// (ReferenceMutationScorePercent below), so a defect in Score's arithmetic
// has something other than Score itself to disagree with.
//
// ReferenceMutationScoreMaxTotal is the "bounded" half of "a bounded
// independent reference oracle": the oracle is deliberately not asked to
// agree with Score on an unbounded input, because a reference
// implementation that must scale to whatever the real ledger holds stops
// being simple enough to trust by inspection, which is the only reason a
// second implementation is worth having. Exceeding the bound is refused
// rather than silently computed, so a caller cannot mistake "the oracle
// ran out of room" for "the oracle agrees".

// ReferenceMutationScoreMaxTotal bounds the combined distinct+unknown
// mutant count ReferenceMutationScorePercent accepts. Recorded here as an
// exported constant precisely so a test (or any other caller) can name and
// assert the bound rather than needing to rediscover it from behavior.
const ReferenceMutationScoreMaxTotal = 10_000

// ErrReferenceMutationScoreExceedsBound is returned by
// ReferenceMutationScorePercent when distinctTotal+unknown exceeds
// ReferenceMutationScoreMaxTotal.
var ErrReferenceMutationScoreExceedsBound = errors.New(
	"planning: reference mutation score input exceeds its bound")

// ReferenceMutationScorePercent is a bounded, independently written
// reimplementation of the percentage MutationScoringLedger.Score computes,
// used as R38-TEST-002's reference oracle rather than as a replacement for
// Score: production code must keep using the ledger, which additionally
// enforces the classify-before-score ordering this function does not (and
// is not asked to) reproduce.
//
// It takes the same three tallies Score's result already exposes --
// distinctCaught, distinctTotal, and unknown -- rather than a list of
// mutants, so the two implementations do not even share an input shape,
// only the arithmetic they are each independently expected to agree on.
// The arithmetic itself is deliberately not "cast to float64 and divide",
// which is exactly Score's own expression: it accumulates distinctCaught by
// repeated addition first, so a copy-paste of Score's formula would not
// pass for this function's body.
func ReferenceMutationScorePercent(distinctCaught, distinctTotal, unknown int) (float64, error) {
	if distinctCaught < 0 || distinctTotal < 0 || unknown < 0 || distinctCaught > distinctTotal {
		return 0, fmt.Errorf(
			"planning: reference mutation score inputs are invalid: caught=%d total=%d unknown=%d",
			distinctCaught, distinctTotal, unknown)
	}
	total := distinctTotal + unknown
	if total > ReferenceMutationScoreMaxTotal {
		return 0, fmt.Errorf("%w: %d exceeds %d",
			ErrReferenceMutationScoreExceedsBound, total, ReferenceMutationScoreMaxTotal)
	}
	if total == 0 {
		return 100, nil
	}
	caught := 0.0
	for i := 0; i < distinctCaught; i++ {
		caught++
	}
	return caught / float64(total) * 100, nil
}
