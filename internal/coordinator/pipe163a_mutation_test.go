package coordinator

import (
	"go/token"
	"strings"
	"testing"
	"time"
)

// PIPE-163a, stage 13 (atom-mutation). These drive aggregateMutationOutcome
// directly rather than through a real mutation run: the verdict logic is what
// is under test — kill counting, survivor reporting, equivalent-mutant
// exclusion, the threshold arithmetic and what conclusive_pass claims — and
// routing every case through twelve real `go test` invocations would measure
// Go's toolchain instead. The mutation engine itself is left exactly as it
// is; nothing here plants a mutant.

// mutationCandidateFixture builds one sampled candidate. The operator matters
// only for the operator_counts and mutation_classes tallies.
func mutationCandidateFixture(line int) astMutationCandidate {
	return astMutationCandidate{
		File: "lib.go", Function: "WithinLimit", Line: line, Offset: line * 10,
		From: token.LEQ, To: token.LSS, Why: "boundary moved",
		Original: "value <= limit", Mutated: "value < limit",
	}
}

func mutationPreparationFixture(sampled int) mutationPreparation {
	sample := make([]astMutationCandidate, 0, sampled)
	for index := range sampled {
		sample = append(sample, mutationCandidateFixture(index+1))
	}
	return mutationPreparation{
		sample: sample, discoveredCount: sampled,
		equivalent:       []string{},
		baselineDuration: 50 * time.Millisecond,
		suiteBudget:      30 * time.Second,
	}
}

// TestPIPE163a_ConclusivePassIsNotClaimedForMutantsThatNeverRan is the
// counting defect underneath the stage's strongest retained claim.
//
// evaluated is incremented at the top of every evaluator's loop — the serial
// one, the fallback, and tallyMutationOutcomes over a fan-out that returns
// exactly one outcome per sampled candidate — so evaluated always equals
// len(sample). mutations_unrun is therefore structurally zero and
// conclusive_pass structurally true, whatever actually happened: a candidate
// whose splice was refused, whose write failed, or that never got an
// admission slot is counted as evaluated.
//
// agent_decision_telemetry.go raises this stage's evidence to "strong" partly
// on mutations_unrun being zero, so the one guard against grading a partly
// executed plan could never fire. A verdict must be derived from the mutants
// that reached one: the applied, plus the build-discarded, which were tried.
func TestPIPE163a_ConclusivePassIsNotClaimedForMutantsThatNeverRan(t *testing.T) {
	prep := mutationPreparationFixture(4)
	// One killed, one discarded before the suite, two never spliced at all.
	tally := mutationEvaluationTally{evaluated: 4, applied: 1, caught: 1,
		discardedUncompilable: 1}

	outcome := aggregateMutationOutcome(t.TempDir(), changeAttribution{}, prep, tally)

	unrun, _ := outcome.Evidence["mutations_unrun"].(int)
	if unrun != 2 {
		t.Errorf("mutations_unrun = %d, want 2: two sampled candidates never "+
			"reached a verdict", unrun)
	}
	if conclusive, _ := outcome.Evidence["conclusive_pass"].(bool); conclusive {
		t.Errorf("a plan half of which never ran was reported conclusive: %+v",
			outcome.Evidence)
	}
}

// TestPIPE163a_ConclusivePassHoldsWhenEveryMutantReachedAVerdict is the
// control: a mutant discarded for not compiling was tried, and PIPE-127
// already rules that it is scored in neither numerator nor denominator. It
// must not also make the plan read as incomplete, or every fixture with one
// uncompilable operator would lose the conclusive claim it has earned.
func TestPIPE163a_ConclusivePassHoldsWhenEveryMutantReachedAVerdict(t *testing.T) {
	prep := mutationPreparationFixture(3)
	tally := mutationEvaluationTally{evaluated: 3, applied: 2, caught: 2,
		discardedUncompilable: 1}

	outcome := aggregateMutationOutcome(t.TempDir(), changeAttribution{}, prep, tally)

	if unrun, _ := outcome.Evidence["mutations_unrun"].(int); unrun != 0 {
		t.Errorf("mutations_unrun = %d, want 0", unrun)
	}
	if conclusive, _ := outcome.Evidence["conclusive_pass"].(bool); !conclusive {
		t.Errorf("every sampled mutant reached a verdict: %+v", outcome.Evidence)
	}
	if !outcome.Held {
		t.Errorf("two of two viable mutants killed holds the gate: %+v", outcome)
	}
}

// TestPIPE163a_SurvivorsFailTheGateAboveTheStatedThreshold pins what the bar
// actually is.
//
// Every applied mutant is either caught or a survivor, so score < threshold
// implies a survivor exists and an empty survivor list implies a perfect
// score. The 50% threshold therefore decides nothing on its own: the enforced
// rule is that no viable survivor remains, which is 100%.
//
// The detail nonetheless read "(62%; threshold 50%)" on a failure — a run
// told it is above the stated bar and failed anyway has been given a number
// it cannot act on, and acting on it means aiming at a threshold that will
// not pass. What it must be told is the requirement it actually missed.
func TestPIPE163a_SurvivorsFailTheGateAboveTheStatedThreshold(t *testing.T) {
	prep := mutationPreparationFixture(8)
	tally := mutationEvaluationTally{
		evaluated: 8, applied: 8, caught: 5,
		survivors: []string{
			"lib.go:6 in WithinLimit: boundary moved; original `a`; mutant `b`",
			"lib.go:7 in WithinLimit: boundary moved; original `c`; mutant `d`",
			"lib.go:8 in WithinLimit: boundary moved; original `e`; mutant `f`",
		},
		survivorSites: []string{"lib.go:6", "lib.go:7", "lib.go:8"},
	}

	outcome := aggregateMutationOutcome(t.TempDir(), changeAttribution{}, prep, tally)

	if outcome.Held {
		t.Fatalf("three behaviorally distinct survivors cannot hold: %+v", outcome)
	}
	if score, _ := outcome.Evidence["score_percent"].(float64); score < mutationSampleThreshold {
		t.Fatalf("the fixture is meant to sit above the stated threshold, "+
			"got %v", score)
	}
	if strings.Contains(outcome.Detail, "threshold") {
		t.Errorf("the failure quotes a threshold this run already meets, "+
			"which describes a bar that would not pass: %q", outcome.Detail)
	}
	if !strings.Contains(outcome.Detail, "3 behaviorally distinct") {
		t.Errorf("the failure does not name the requirement that was missed: "+
			"%q", outcome.Detail)
	}
	sites, _ := outcome.Evidence["survivor_sites"].([]string)
	if len(sites) != 3 {
		t.Errorf("survivor sites were dropped from the evidence: %v", sites)
	}
}

// TestPIPE163a_HoldingDoesNotReportSurvivorsThatCannotExist is the mirror.
//
// The held branch is reached only when the survivor list is empty, so its
// closing clause always rendered "0 surviving candidates remain explicit
// review feedback" — a sentence about a set the branch has already proven
// empty, in the detail a reviewer reads to decide whether the evidence is
// worth anything.
func TestPIPE163a_HoldingDoesNotReportSurvivorsThatCannotExist(t *testing.T) {
	prep := mutationPreparationFixture(4)
	tally := mutationEvaluationTally{evaluated: 4, applied: 4, caught: 4}

	outcome := aggregateMutationOutcome(t.TempDir(), changeAttribution{}, prep, tally)

	if !outcome.Held {
		t.Fatalf("four of four killed holds the gate: %+v", outcome)
	}
	if strings.Contains(outcome.Detail, "0 surviving") {
		t.Errorf("the held detail reports a survivor count the branch has "+
			"already proven empty: %q", outcome.Detail)
	}
}

// TestPIPE163a_EquivalentMutantsLeaveTheDenominatorAndStayVisible pins the
// exclusion rule the score depends on.
//
// A mechanically proven no-op cannot be killed by any test, so counting it
// against the suite would grade the tests on an impossible obligation. It
// still has to remain readable: an exclusion nobody can see is
// indistinguishable from a mutant that quietly vanished.
func TestPIPE163a_EquivalentMutantsLeaveTheDenominatorAndStayVisible(t *testing.T) {
	prep := mutationPreparationFixture(2)
	prep.discoveredCount = 5
	prep.equivalent = []string{
		"lib.go:3 in Max: terminal loop update; original `i < n`; mutant `i <= n`",
		"lib.go:4 in Max: capacity hint; original `+`; mutant `*`",
		"lib.go:5 in Max: max boundary; original `>`; mutant `>=`",
	}
	tally := mutationEvaluationTally{evaluated: 2, applied: 2, caught: 2}

	outcome := aggregateMutationOutcome(t.TempDir(), changeAttribution{}, prep, tally)

	if !outcome.Held {
		t.Fatalf("both viable mutants were killed: %+v", outcome)
	}
	if score, _ := outcome.Evidence["score_percent"].(float64); score != 100 {
		t.Errorf("equivalent candidates must leave the denominator, score = %v",
			score)
	}
	if count, _ := outcome.Evidence["mutations_equivalent_structural"].(int); count != 3 {
		t.Errorf("mutations_equivalent_structural = %d, want 3", count)
	}
	listed, _ := outcome.Evidence["equivalent_mutants"].([]string)
	if len(listed) != 3 {
		t.Errorf("the excluded candidates must stay readable, got %v", listed)
	}
	if candidates, _ := outcome.Evidence["mutations_candidates"].(int); candidates != 5 {
		t.Errorf("mutations_candidates = %d, want the 5 discovered", candidates)
	}
}

// TestPIPE163a_EveryMutantFailingToBuildIsNotScoredAsEvidence keeps the
// PIPE-127 rule visible at the aggregate: nothing ran, so there is no score,
// and the outcome says so rather than dividing by zero or reporting 0%.
func TestPIPE163a_EveryMutantFailingToBuildIsNotScoredAsEvidence(t *testing.T) {
	prep := mutationPreparationFixture(3)
	tally := mutationEvaluationTally{evaluated: 3, discardedUncompilable: 3}

	outcome := aggregateMutationOutcome(t.TempDir(), changeAttribution{}, prep, tally)

	if !outcome.Skipped || outcome.Held {
		t.Fatalf("no mutant reached the suite, so there is nothing to score: "+
			"%+v", outcome)
	}
	if _, scored := outcome.Evidence["score_percent"]; scored {
		t.Errorf("a stage that measured nothing recorded a score: %+v",
			outcome.Evidence)
	}
	if !strings.Contains(outcome.Detail, "failed to build") {
		t.Errorf("the skip does not name why nothing ran: %q", outcome.Detail)
	}
}
