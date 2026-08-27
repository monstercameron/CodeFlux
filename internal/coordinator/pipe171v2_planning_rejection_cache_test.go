package coordinator

import (
	"fmt"
	"strings"
	"testing"
)

// PIPE-171-V2 adversarial pass over the PIPE-151bo durable rejection bound.
//
// The bound is destructive: reaching three abandons the cascade and the run
// ends having written no program. An over-count is therefore not a tuning
// nuisance, it throws away work the run had already paid for. The identity
// match is containment of the normalized rejection in the normalized report,
// and containment is not identity — a shorter rejection embedded in a longer
// one counted as a second strike for a rejection that never recurred.

func pipe171v2Report(phase string, attempt int, rejection string) string {
	return fmt.Sprintf(
		"Adaptive planning %s attempt %d was rejected and retained for a bounded retry: %s",
		phase, attempt, rejection)
}

func TestPIPE171V2IdenticalRejectionsCountOncePerRetainedRejection(t *testing.T) {
	rejection := "the interface is not exactly bound to the contract"
	report := pipe171v2Report("interface", 3, rejection)
	count := countIdenticalPlanningRejections(
		[]string{rejection, rejection, rejection}, report)
	if count != 3 {
		t.Fatalf("three retained repeats of the current rejection counted %d, want 3", count)
	}
}

// TestPIPE171V2ShorterRejectionEmbeddedInTheCurrentOneIsNotASecondStrike is
// the false positive. "not exactly bound" is a *different* refusal that the
// run paid for once; it happens to be a substring of the current, longer
// rejection, so containment counted it as a repeat of the current one and the
// cascade was abandoned a turn early.
func TestPIPE171V2ShorterRejectionEmbeddedInTheCurrentOneIsNotASecondStrike(t *testing.T) {
	current := "the interface is not exactly bound to the declared contract"
	embedded := "not exactly bound"
	report := pipe171v2Report("interface", 2, current)

	count := countIdenticalPlanningRejections([]string{embedded, current}, report)
	if count != 1 {
		t.Fatalf("a distinct shorter rejection embedded in the current one counted %d, want 1", count)
	}

	// Two genuine repeats plus the embedded distractor must still be two, not
	// the three that abandons the cascade.
	count = countIdenticalPlanningRejections(
		[]string{embedded, current, current}, report)
	if count != 2 {
		t.Fatalf("two genuine repeats plus one embedded distractor counted %d, want 2", count)
	}
}

// TestPIPE171V2UnrelatedRejectionsDoNotCount keeps the guard from swallowing
// the real signal.
func TestPIPE171V2UnrelatedRejectionsDoNotCount(t *testing.T) {
	report := pipe171v2Report("semantics", 1, "the postcondition is unproven")
	count := countIdenticalPlanningRejections(
		[]string{"the interface is not exactly bound", "the DAG has a cycle"}, report)
	if count != 0 {
		t.Fatalf("unrelated retained rejections counted %d, want 0", count)
	}
}

func TestPIPE171V2EmptyAndBlankInputs(t *testing.T) {
	rejection := "the interface is not exactly bound"
	for _, testCase := range []struct {
		name       string
		rejections []string
		report     string
		want       int
	}{
		{name: "empty report counts nothing", rejections: []string{rejection}, report: "", want: 0},
		{name: "nil rejections count nothing", rejections: nil, report: pipe171v2Report("interface", 1, rejection), want: 0},
		{name: "blank rejections are skipped", rejections: []string{"", "   ", "\t\n"}, report: pipe171v2Report("interface", 1, rejection), want: 0},
		{
			name:       "a digits-only rejection normalizes to blank and is skipped",
			rejections: []string{"12345"},
			report:     pipe171v2Report("interface", 1, rejection),
			want:       0,
		},
		{
			name:       "an empty report with a blank rejection stays zero",
			rejections: []string{"  "},
			report:     "",
			want:       0,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			if got := countIdenticalPlanningRejections(testCase.rejections, testCase.report); got != testCase.want {
				t.Fatalf("count = %d, want %d", got, testCase.want)
			}
		})
	}
}

// TestPIPE171V2AttemptNumbersAreNormalizedAway is the property the digit-free
// normalization exists for: the same refusal at attempt 1 and attempt 12 is
// one rejection.
func TestPIPE171V2AttemptNumbersAreNormalizedAway(t *testing.T) {
	rejection := "operation 3 of 7 names an artifact outside the candidate bound"
	report := pipe171v2Report("execution", 12, rejection)
	variant := "operation 5 of 9 names an artifact outside the candidate bound"
	if got := countIdenticalPlanningRejections([]string{rejection, variant}, report); got != 2 {
		t.Fatalf("digit variants of one refusal counted %d, want 2", got)
	}
}

// TestPIPE171V2NonASCIIDigitsSurviveNormalization pins a real limitation
// rather than asserting it is correct: digitFreePlanningRejection strips only
// ASCII 0-9, so a rejection carrying Arabic-Indic or fullwidth digits — model
// output is untrusted text — normalizes to a different string on every
// attempt and never reaches the bound. That function lives outside this
// lane's territory (planning_wall_clock.go, shared with the in-memory
// streak), so this test records the behaviour for whoever changes it.
func TestPIPE171V2NonASCIIDigitsSurviveNormalization(t *testing.T) {
	ascii := "attempt 3 rejected: the interface is not exactly bound"
	fullwidth := "attempt ３ rejected: the interface is not exactly bound"
	if digitFreePlanningRejection(fullwidth) == digitFreePlanningRejection(ascii) {
		t.Fatalf("non-ASCII digits are now normalized; the durable bound's " +
			"evasion note in this test is stale and should be removed")
	}
	if !strings.Contains(digitFreePlanningRejection(fullwidth), "３") {
		t.Fatalf("fullwidth digit was stripped after all: %q",
			digitFreePlanningRejection(fullwidth))
	}
	// The consequence: two reports differing only in a fullwidth attempt
	// number are two different rejections, so neither accumulates.
	report := pipe171v2Report("interface", 4, "the interface is not exactly bound at ３")
	if got := countIdenticalPlanningRejections(
		[]string{"the interface is not exactly bound at ４"}, report); got != 0 {
		t.Fatalf("fullwidth-digit variants matched after all: %d", got)
	}
}
