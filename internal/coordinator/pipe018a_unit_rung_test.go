package coordinator

import (
	"testing"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/pipeline"
)

// TestPIPE018a_HardUnitGetsItsOwnRungEasyUnitsDoNotInheritIt is PIPE-018a's
// stated Verify condition: a run with one hard unit and several easy ones
// assigns each unit its own rung, and the easy units do not start at the
// hard unit's rung.
//
// The fixture mirrors what attachPlannerFileGuidance actually writes into
// SummaryRedacted (agent_planning.go): each step is narrowed, behind
// fileResponsibilityMarker, to only the behaviours the one file it writes
// owns. The hard unit's own text names a handwritten recursive-descent
// parser and canonical-JSON encoding -- the same phrases
// TestLAD078_CompactGrammarAndCanonicalizationStartsAtTerra uses to prove
// choosePlanningRoute reads that shape as moderate-routine-shape -- while
// the easy units' own text is a plain, unqualified helper.
func TestPIPE018a_HardUnitGetsItsOwnRungEasyUnitsDoNotInheritIt(t *testing.T) {
	settings := pipeline.DefaultSettings()
	if len(settings.ModelLadder) < 2 {
		t.Fatal("fixture needs at least two ladder rungs to show a difference")
	}

	hard := agentloop.PlanStep{
		ID: "hard-unit",
		SummaryRedacted: "Write internal/parse/parser.go — " +
			fileResponsibilityMarker +
			"b1: own a handwritten recursive descent parser and lexer for the " +
			"input grammar, then canonicalize JSON with canonical encoding " +
			"and ascending object keys",
	}
	easyOne := agentloop.PlanStep{
		ID: "easy-unit-one",
		SummaryRedacted: "Write internal/util/format.go — " +
			fileResponsibilityMarker +
			"b2: own a small helper that formats a fixed greeting string",
	}
	easyTwo := agentloop.PlanStep{
		ID: "easy-unit-two",
		SummaryRedacted: "Write internal/util/copy.go — " +
			fileResponsibilityMarker +
			"b3: own a small helper that copies one field between two structs",
	}
	units := []agentloop.PlanStep{hard, easyOne, easyTwo}

	rungs := implementationRungsForUnits(settings, units)

	if got, want := rungs[hard.ID], settings.ModelLadder[1]; got != want {
		t.Fatalf("hard unit rung = %q, want %q (moderate-routine-shape): rungs=%#v",
			got, want, rungs)
	}
	for _, id := range []string{easyOne.ID, easyTwo.ID} {
		if got, want := rungs[id], settings.ModelLadder[0]; got != want {
			t.Fatalf("easy unit %s rung = %q, want the cheapest rung %q: rungs=%#v",
				id, got, want, rungs)
		}
		if rungs[id] == rungs[hard.ID] {
			t.Fatalf(
				"easy unit %s started at the hard unit's rung %q -- units are "+
					"not being scored independently: rungs=%#v",
				id, rungs[id], rungs)
		}
	}

	// implementationRungForUnit (the single-step form) must agree with the
	// batch form for the same step -- there is exactly one per-unit scoring
	// path, not two that could drift.
	if got := implementationRungForUnit(settings, hard); got != rungs[hard.ID] {
		t.Fatalf(
			"implementationRungForUnit disagrees with implementationRungsForUnits "+
				"for the same step: %q vs %q", got, rungs[hard.ID])
	}
}

// TestPIPE018a_TodaysRunLevelRouteWouldGiveEveryUnitTheHardestRung is the
// contrast case: choosePlanningRoute over the run's whole, undifferentiated
// requirement text -- what implementationStartingRung actually feeds
// agent_execution.go's single loop today -- lands every unit on the same
// rung the hard unit alone would justify. This is the defect PIPE-018a
// names ("today the run's starting rung comes from the hardest unit"), and
// it is why per-unit scoring in the test above has to read each unit's own
// narrowed text rather than the run's combined requirement.
func TestPIPE018a_TodaysRunLevelRouteWouldGiveEveryUnitTheHardestRung(t *testing.T) {
	settings := pipeline.DefaultSettings()
	wholeRunRequirement := "Write internal/parse/parser.go with a handwritten " +
		"recursive descent parser and lexer for the input grammar, then " +
		"canonicalize JSON with canonical encoding and ascending object keys. " +
		"Also write internal/util/format.go with a small helper that formats " +
		"a fixed greeting string, and internal/util/copy.go with a small " +
		"helper that copies one field between two structs."

	runRoute := choosePlanningRoute(settings, wholeRunRequirement)
	runWideRung := implementationStartingRung(settings, runRoute)

	if runWideRung != settings.ModelLadder[1] {
		t.Fatalf(
			"the whole-run route was expected to read as hard (moderate-routine-shape) "+
				"given it contains the parser/canonicalization phrases: rung=%q basis=%q",
			runWideRung, runRoute.Basis)
	}
	// Every unit "pays for" the hardest one under today's per-run mechanism:
	// there is exactly one rung, and it is the hard one, regardless of which
	// file a given step actually writes.
	if easy := implementationStartingRung(settings, runRoute); easy != runWideRung {
		t.Fatalf("per-run rung is not even self-consistent: %q vs %q", easy, runWideRung)
	}
}

// TestPIPE018a_PerUnitScoringDiscriminatesFromWholeSummaryScoring proves the
// per-unit test above is not vacuously true: it fails if
// implementationRungForUnit is changed to score a step's whole
// SummaryRedacted (which, before attachPlannerFileGuidance narrows it, or
// if that narrowing step were skipped, contains every unit's behaviours
// concatenated together -- see stepsForBehaviours's shared numbered list)
// instead of the file-scoped text plannedFileResponsibility extracts. The
// defect is reproduced directly against a step shaped like
// stepsForBehaviours actually produces one before attachPlannerFileGuidance
// runs: SummaryRedacted carries the full behaviour list on every step, hard
// and easy alike.
func TestPIPE018a_PerUnitScoringDiscriminatesFromWholeSummaryScoring(t *testing.T) {
	settings := pipeline.DefaultSettings()
	sharedBehaviours := numbered([]string{
		"own a handwritten recursive descent parser and lexer for the input " +
			"grammar, then canonicalize JSON with canonical encoding and " +
			"ascending object keys",
		"own a small helper that formats a fixed greeting string",
	})
	easyStepBeforeNarrowing := agentloop.PlanStep{
		ID: "easy-unit-unnarrowed",
		SummaryRedacted: "Write internal/util/format.go — The behaviours " +
			"this program must have, each of which needs its own test:\n" +
			sharedBehaviours,
	}

	// This is exactly what stepsForBehaviours emits before
	// attachPlannerFileGuidance narrows it -- every step's SummaryRedacted
	// carries every behaviour, hard included. plannedFileResponsibility
	// falls back to the first line (before the first "\n") when there is no
	// fileResponsibilityMarker, which is why implementationRungForUnit does
	// not, in fact, pick up the hard phrases from this fixture: the
	// narrowing step, not the scoring step, is what removes them. Assert
	// that directly, so a change that made scoring read the whole
	// multi-line summary (undoing the point of plannedFileResponsibility)
	// would be caught here.
	got := implementationRungForUnit(settings, easyStepBeforeNarrowing)
	if got != settings.ModelLadder[0] {
		t.Fatalf(
			"unnarrowed step scored %q, want the cheapest rung %q: scoring the "+
				"whole multi-line summary would have picked up the hard phrases "+
				"on the next line and this assertion would fail",
			got, settings.ModelLadder[0])
	}
}
