package coordinator

import (
	"encoding/json"
	"fmt"
	"go/token"
	"math"
	"testing"
)

// PIPE-171-V2 property pass over aggregateMutationOutcome.
//
// The stage's own interface comment states the invariant the telemetry grades
// on: "sampled equals reached-a-verdict plus unrun, and conclusive_pass says
// exactly that unrun is zero". Three evaluators build the tally — the serial
// loop, the serial fallback, and tallyMutationOutcomes over a fan-out — and
// aggregateMutationOutcome cannot tell which one produced it, so the
// invariants have to survive every partition of a sample into applied,
// discarded-uncompilable, and unrun, including the degenerate ones.

func pipe171v2Sample(count int) []astMutationCandidate {
	sample := make([]astMutationCandidate, 0, count)
	for index := range count {
		sample = append(sample, astMutationCandidate{
			File:     "produced.go",
			Function: fmt.Sprintf("Function%d", index),
			Line:     index + 1,
			From:     token.EQL,
			To:       token.NEQ,
			Why:      "equality flipped",
			Original: "a == b",
			Mutated:  "a != b",
		})
	}
	return sample
}

func pipe171v2Tally(applied, caught, discarded, evaluated int) mutationEvaluationTally {
	tally := mutationEvaluationTally{
		applied: applied, caught: caught,
		discardedUncompilable: discarded, evaluated: evaluated,
	}
	// Every producer appends exactly one survivor entry per applied-but-not-
	// caught mutant, so the honest tally shape does the same.
	for index := 0; index < applied-caught; index++ {
		tally.survivorSites = append(tally.survivorSites,
			fmt.Sprintf("produced.go:%d", index+1))
		tally.survivors = append(tally.survivors,
			fmt.Sprintf("produced.go:%d in Function%d: equality flipped", index+1, index))
	}
	return tally
}

func pipe171v2Aggregate(t *testing.T, sampleSize, applied, caught, discarded int) stageOutcome {
	t.Helper()
	prep := mutationPreparation{
		sample:          pipe171v2Sample(sampleSize),
		discoveredCount: sampleSize,
	}
	return aggregateMutationOutcome(
		t.TempDir(), changeAttribution{Established: true}, prep,
		pipe171v2Tally(applied, caught, discarded, sampleSize))
}

// TestPIPE171V2MutationVerdictInvariantsHoldOverEveryPartition walks every
// applied/discarded/unrun partition of samples up to size 6 and asserts the
// evidence keys can never contradict one another or the outcome.
func TestPIPE171V2MutationVerdictInvariantsHoldOverEveryPartition(t *testing.T) {
	for sampleSize := 1; sampleSize <= 6; sampleSize++ {
		for applied := 0; applied <= sampleSize; applied++ {
			for discarded := 0; discarded <= sampleSize-applied; discarded++ {
				for caught := 0; caught <= applied; caught++ {
					name := fmt.Sprintf("sample%d/applied%d/caught%d/discarded%d",
						sampleSize, applied, caught, discarded)
					t.Run(name, func(t *testing.T) {
						outcome := pipe171v2Aggregate(t, sampleSize, applied, caught, discarded)
						assertMutationEvidenceIsSelfConsistent(t, outcome, sampleSize, applied, caught, discarded)
					})
				}
			}
		}
	}
}

func assertMutationEvidenceIsSelfConsistent(
	t *testing.T,
	outcome stageOutcome,
	sampleSize, applied, caught, discarded int,
) {
	t.Helper()
	evidence := outcome.Evidence
	if evidence == nil {
		t.Fatalf("no evidence recorded for sample=%d applied=%d caught=%d discarded=%d",
			sampleSize, applied, caught, discarded)
	}

	sampled := evidence["mutations_sampled"].(int)
	reached := evidence["mutations_reached_verdict"].(int)
	unrun := evidence["mutations_unrun"].(int)
	conclusive := evidence["conclusive_pass"].(bool)

	if sampled != reached+unrun {
		t.Fatalf("sampled %d != reached %d + unrun %d", sampled, reached, unrun)
	}
	if unrun < 0 {
		t.Fatalf("mutations_unrun is negative: %d", unrun)
	}
	if conclusive != (unrun == 0) {
		t.Fatalf("conclusive_pass %v disagrees with unrun %d", conclusive, unrun)
	}
	if reached != applied+discarded {
		t.Fatalf("reached_verdict %d != applied %d + discarded %d", reached, applied, discarded)
	}

	// A finite, JSON-serializable number is a hard requirement: the evidence
	// map is marshalled before it is persisted, and encoding/json refuses NaN
	// and infinities, which would drop the whole bundle rather than one key.
	for key, value := range evidence {
		if number, ok := value.(float64); ok {
			if math.IsNaN(number) || math.IsInf(number, 0) {
				t.Fatalf("evidence key %q is not a finite number: %v", key, number)
			}
		}
	}
	if _, err := json.Marshal(evidence); err != nil {
		t.Fatalf("mutation evidence does not serialize: %v", err)
	}

	lowerBound := evidence["whole_plan_lower_bound_percent"].(float64)
	if lowerBound < 0 || lowerBound > 100 {
		t.Fatalf("whole_plan_lower_bound_percent out of range: %v", lowerBound)
	}

	if applied == 0 {
		if !outcome.Skipped {
			t.Fatalf("no mutant reached the suite yet the stage did not skip: held=%v detail=%q",
				outcome.Held, outcome.Detail)
		}
		if _, present := evidence["score_percent"]; present {
			t.Fatalf("a score was published although no mutant was applied")
		}
		return
	}

	score := evidence["score_percent"].(float64)
	if score < lowerBound-1e-9 {
		t.Fatalf("score %v is below the whole-plan lower bound %v", score, lowerBound)
	}
	survivors := evidence["survivors"].([]string)
	if len(survivors) != applied-caught {
		t.Fatalf("survivors %d != applied %d - caught %d", len(survivors), applied, caught)
	}

	// The decisive one: holding means every applied mutant was caught. A held
	// verdict alongside an uncaught mutant is the stage claiming the tests
	// detected a defect they did not.
	if outcome.Held && caught != applied {
		t.Fatalf("stage held with %d of %d applied mutants uncaught: %q",
			applied-caught, applied, outcome.Detail)
	}
	if outcome.Held && len(survivors) != 0 {
		t.Fatalf("stage held with %d survivor(s) recorded", len(survivors))
	}
	if !outcome.Held && !outcome.Skipped && caught == applied && score >= mutationSampleThreshold {
		t.Fatalf("every applied mutant was caught at %v%% yet the stage broke: %q",
			score, outcome.Detail)
	}
}

// TestPIPE171V2MutationVerdictOnAnEmptySample is the degenerate partition the
// loop above cannot express. aggregateMutationOutcome divides by len(sample)
// to compute whole_plan_lower_bound_percent before it ever checks whether a
// mutant was applied, so an empty sample produced NaN — and encoding/json
// refuses NaN, so the evidence bundle for that run would fail to serialize
// rather than losing one key.
func TestPIPE171V2MutationVerdictOnAnEmptySample(t *testing.T) {
	outcome := pipe171v2Aggregate(t, 0, 0, 0, 0)
	if !outcome.Skipped {
		t.Fatalf("an empty sample did not skip: held=%v detail=%q", outcome.Held, outcome.Detail)
	}
	lowerBound, ok := outcome.Evidence["whole_plan_lower_bound_percent"].(float64)
	if !ok {
		t.Fatalf("whole_plan_lower_bound_percent missing or not a float64")
	}
	if math.IsNaN(lowerBound) || math.IsInf(lowerBound, 0) {
		t.Fatalf("whole_plan_lower_bound_percent on an empty sample is %v", lowerBound)
	}
	if _, err := json.Marshal(outcome.Evidence); err != nil {
		t.Fatalf("mutation evidence for an empty sample does not serialize: %v", err)
	}
}

// TestPIPE171V2AllDiscardedIsConclusiveButNotAPass pins the reading that
// conclusive_pass carries: it asserts only that nothing was left unrun. A
// sample whose every mutant failed to build reached a verdict for all of them
// and is therefore conclusive, while the stage still skips because no mutant
// ever reached the suite. Anything grading this key must read it with
// mutations_applied beside it.
func TestPIPE171V2AllDiscardedIsConclusiveButNotAPass(t *testing.T) {
	outcome := pipe171v2Aggregate(t, 4, 0, 0, 4)
	if !outcome.Skipped {
		t.Fatalf("an all-uncompilable sample did not skip: %q", outcome.Detail)
	}
	if conclusive := outcome.Evidence["conclusive_pass"].(bool); !conclusive {
		t.Fatalf("every mutant reached a verdict yet conclusive_pass is false")
	}
	if applied := outcome.Evidence["mutations_applied"].(int); applied != 0 {
		t.Fatalf("mutations_applied = %d on an all-uncompilable sample", applied)
	}
}
