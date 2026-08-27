package coordinator

import (
	"strings"
	"testing"
)

// PIPE-163k, sendback sequencing. These pin the relationship between a
// bounded ask and the unbounded hard gate behind it.
//
// The gates in this family are hard: untried cases and a suite with no
// property fail the rung whether or not anything ever mentioned them. The
// round backstops bound how often a run is taught each one. Where the two meet
// is the defect — a cap that removes the ask entirely leaves the run failing
// something nothing tells it about, which is worse than either bound alone.

// TestPIPE163k_TheCaseAskNeverGoesSilentWhileItsGateStaysHard is the shape of
// the fix.
//
// Past the cap the run was told nothing. outstandingWork returns early on an
// empty part list, so when untried cases were the only debt the attempt loop
// stopped sending anything back at all and the run finished with the stage
// still failing — the ledger and the run disagreeing about one fact, which is
// the rung-2 defect caseRoundBackstop's own comment records as the wrong
// answer to this problem.
func TestPIPE163k_TheCaseAskNeverGoesSilentWhileItsGateStaysHard(t *testing.T) {
	for _, test := range []struct {
		name   string
		owed   int
		rounds int
		want   caseRefinement
	}{
		{"nothing owed, nothing said", 0, 0, caseRefinementNone},
		{"nothing owed even past the cap", 0, caseRoundBackstop + 5, caseRefinementNone},
		{"first round teaches the ladder", 3, 0, caseRefinementInstruct},
		{"last round before the cap still teaches", 3, caseRoundBackstop - 1, caseRefinementInstruct},
		{"at the cap the debt is named, not taught", 3, caseRoundBackstop, caseRefinementRemind},
		{"far past the cap it is still named", 3, caseRoundBackstop + 20, caseRefinementRemind},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := decideCaseRefinement(test.owed, test.rounds); got != test.want {
				t.Fatalf("decideCaseRefinement(%d, %d) = %d, want %d",
					test.owed, test.rounds, got, test.want)
			}
		})
	}
}

// TestPIPE163k_TheCaseReminderNamesTheGateWithoutRepeatingTheLadder keeps the
// backstop worth having.
//
// The cap exists because a run told the same thing eight times will not do it
// on the ninth, and re-teaching costs the attempt. The reminder therefore has
// to carry the two facts a run cannot act without — which gate, and where —
// and none of the instruction it has already been shown.
func TestPIPE163k_TheCaseReminderNamesTheGateWithoutRepeatingTheLadder(t *testing.T) {
	owed := map[string][]atomCase{
		"reviewLine": {
			{Shape: `[]string{"a", "b", "c"}`, Class: caseStraightforward},
			{Shape: "nil", Class: caseDegenerate},
		},
		"writeReviewLine": {{Shape: `""`, Class: caseDegenerate}},
	}
	reminder := untriedCaseReminder(owed)

	for _, wanted := range []string{
		"atom-case-synthesis", "hard gate", "reviewLine (2)", "writeReviewLine (1)",
	} {
		if !strings.Contains(reminder, wanted) {
			t.Errorf("the reminder does not carry %q: %q", wanted, reminder)
		}
	}
	instruction := untriedCaseInstruction(owed, true)
	if len(reminder) >= len(instruction) {
		t.Errorf("the reminder is not cheaper than the instruction it "+
			"replaces (%d vs %d bytes)", len(reminder), len(instruction))
	}
}

// TestPIPE163k_EveryHardGateAskIsBoundedBelowItsRunCeiling is the property the
// backstop constants have to keep between them.
//
// A hard gate asked once can be raised early and buried (rung 18). A hard gate
// asked without limit spends the ceiling on one category. Both bounds are
// judgements about a model rather than about the run, which is why escalation
// resets them; what the constants must not be is zero or unbounded.
func TestPIPE163k_EveryHardGateAskIsBoundedBelowItsRunCeiling(t *testing.T) {
	for _, test := range []struct {
		gate     string
		backstop int
	}{
		{"atom-case-synthesis", caseRoundBackstop},
		{"atom-property-tests", propertyRoundBackstop},
		{"path-coverage", coverageRoundBackstop},
		{"atom-fuzz", fuzzRoundBackstop},
	} {
		if test.backstop < 2 {
			t.Errorf("%s is asked %d time(s) per run, so a demand raised "+
				"early and buried is never raised again", test.gate,
				test.backstop)
		}
		if test.backstop > 8 {
			t.Errorf("%s is asked %d times, which is the category spending "+
				"the run rather than saving it", test.gate, test.backstop)
		}
	}
}
