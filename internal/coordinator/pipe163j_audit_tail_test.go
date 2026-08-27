package coordinator

import (
	"reflect"
	"sort"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// PIPE-163j, the audit tail: stages 61-65. Each test below either pins a
// claim the stage is entitled to make or records, with the evidence that
// establishes it, a claim it is not.

// TestPIPE163j_AFixedRedAndABrokenRedIsNotAnUnchangedFailingSet answers the
// arithmetic question the campaign raised about stage 61 directly: can a run
// repair one pre-existing failure, introduce another, and have the
// pre-existing failing set still read "unchanged"?
//
// It cannot, and the reason is worth pinning rather than rediscovering: the
// oracle compares SETS, not cardinalities. A cardinality-preserving swap is
// the case a count-based comparison would wave through, and it is refused
// here by name in both directions.
func TestPIPE163j_AFixedRedAndABrokenRedIsNotAnUnchangedFailingSet(t *testing.T) {
	base := pipeline.PreChangeSuiteResult{
		Revision: "base0000", Failing: []string{"example.com/p.TestAlpha"},
	}
	candidate := pipeline.PreChangeSuiteResult{
		Revision: "cand0000", Failing: []string{"example.com/p.TestBeta"},
	}

	err := pipeline.JudgePreChangeSuiteUnchanged(base, candidate)
	if err == nil {
		t.Fatal("one pre-existing failure repaired and another introduced " +
			"read as an unchanged failing set; the comparison is counting " +
			"failures rather than naming them")
	}
	detail := err.Error()
	if !strings.Contains(detail, "TestBeta") {
		t.Errorf("the refusal does not name the newly failing test: %q", detail)
	}
	if !strings.Contains(detail, "TestAlpha") {
		t.Errorf("the refusal does not name the newly passing test: %q", detail)
	}
}

// TestPIPE163j_TheRegressionOracleNeverObservesTheTestPopulation records the
// gap this round found in stage 61 and could not close from here.
//
// "What identity does a failing test have across revisions" has a good
// answer -- a "package.Test" name, at subtest granularity, taken from `go
// test -json`. The unanswered question is the one before it: which tests
// EXISTED. PreChangeSuiteResult carries the failing set and nothing else, so
// a test that passed at the base revision and does not exist at the produced
// one leaves no trace on either side of the comparison. Both sides read
// empty, and the oracle says the pre-existing suite passes unchanged.
//
// The direction that IS caught is worth stating beside it, so the gap is not
// read as wider than it is: deleting or skipping a FAILING test moves it out
// of the candidate's failing set and is refused as newly passing. Only the
// deletion of a passing test is invisible, which is also the cheap one to
// perform.
//
// Closing it means recording the observed test population beside the failing
// set in internal/pipeline's PreChangeSuiteResult, which is outside this
// round's files; the exact patch is in the round's report. This test fails
// when that lands, which is the intent.
func TestPIPE163j_TheRegressionOracleNeverObservesTheTestPopulation(t *testing.T) {
	// A base revision whose whole suite passes, and a produced revision that
	// deleted every one of those tests. Nothing failed at either revision.
	base := pipeline.PreChangeSuiteResult{Revision: "base0000"}
	candidate := pipeline.PreChangeSuiteResult{Revision: "cand0000"}

	if err := pipeline.JudgePreChangeSuiteUnchanged(base, candidate); err != nil {
		t.Fatalf("the fixture is meant to reach the oracle's held path: %v", err)
	}

	// The structural reason, so this record cannot rot into a passing test
	// that proves nothing: there is no field for the population to live in.
	fields := reflect.VisibleFields(reflect.TypeOf(pipeline.PreChangeSuiteResult{}))
	for _, field := range fields {
		lowered := strings.ToLower(field.Name)
		if strings.Contains(lowered, "observed") ||
			strings.Contains(lowered, "population") ||
			strings.Contains(lowered, "passing") ||
			strings.Contains(lowered, "total") {
			t.Fatalf("PreChangeSuiteResult now carries %q; the regression "+
				"oracle can see the test population and this record of the "+
				"gap is stale -- assert the deletion is refused instead",
				field.Name)
		}
	}
}

// pipe163jExclusionProgram is a produced tree whose changed lines land in
// three different places on purpose: an ordinary function a test covers, a
// process-terminating branch, and main's own body. The last two are excluded
// from the measurement for two DIFFERENT reasons, which is the whole point.
var pipe163jExclusionProgram = map[string]string{
	"main.go": "package main\n\nimport \"fmt\"\n\n" +
		"func Add(a, b int) int {\n\treturn a + b\n}\n\n" +
		"func main() {\n\tfmt.Println(Add(1, 2))\n}\n",
	"main_test.go": "package main\n\nimport \"testing\"\n\n" +
		"func TestAdd(t *testing.T) {\n" +
		"\tif Add(1, 2) != 3 {\n\t\tt.Fatal(\"no\")\n\t}\n}\n",
}

// pipe163jExclusionFixture writes a run whose change touches all three
// places and whose every coverable changed line is exercised, so the stage
// reaches its held verdict and the exclusions are what remains to describe.
func pipe163jExclusionFixture(t *testing.T) (string, changeAttribution) {
	t.Helper()
	worktree, base := newAttributionFixture(t, pipe163jExclusionProgram)
	writeAttributionFile(t, worktree, "main.go",
		"package main\n\nimport (\n\t\"fmt\"\n\t\"log\"\n)\n\n"+
			"func Add(a, b int) int {\n\treturn a + b\n}\n\n"+
			"func Double(v int) int {\n\treturn v * 2\n}\n\n"+
			"func Guard(v int) int {\n"+
			"\tif v < 0 {\n"+
			"\t\tlog.Fatal(\"negative\")\n"+
			"\t}\n"+
			"\treturn v\n}\n\n"+
			"func main() {\n\tfmt.Println(Add(1, 2))\n\tfmt.Println(Double(2))\n}\n",
		false)
	writeAttributionFile(t, worktree, "main_test.go",
		pipe163jExclusionProgram["main_test.go"]+
			"\nfunc TestDouble(t *testing.T) {\n"+
			"\tif Double(2) != 4 {\n\t\tt.Fatal(\"no\")\n\t}\n}\n"+
			"\nfunc TestGuard(t *testing.T) {\n"+
			"\tif Guard(1) != 1 {\n\t\tt.Fatal(\"no\")\n\t}\n}\n",
		false)

	attribution := deriveChangeAttribution(t.Context(), worktree, base)
	if !attribution.Established {
		t.Fatal("attribution was not established")
	}
	return worktree, attribution
}

// TestPIPE163j_ChangedLineExclusionsCarryTypedProvenance is stage 62's own
// defect, reproduced.
//
// The held verdict says "N process-boundary line(s) are reported separately
// as excluded". The excluded set has three provenances, not one:
// run-declared `//codeflux:unreachable` directives, main's body, and blocks
// that end the process. Only the third is a process boundary. A reader of
// the verdict cannot tell which lines the run itself asked to be excused
// from those the language excludes on its own, and those are very different
// facts to be told about a gate that otherwise fails on a single line.
func TestPIPE163j_ChangedLineExclusionsCarryTypedProvenance(t *testing.T) {
	worktree, attribution := pipe163jExclusionFixture(t)

	outcome := checkChangedLineCoverage(t.Context(), worktree, attribution)
	if !outcome.Held {
		t.Fatalf("the fixture is meant to reach the held verdict: %s", outcome.Detail)
	}
	excluded, ok := outcome.Evidence["unreachable_by_any_test"].([]string)
	if !ok || len(excluded) == 0 {
		t.Fatalf("the fixture is meant to exclude lines: %#v",
			outcome.Evidence["unreachable_by_any_test"])
	}

	reasons, ok := outcome.Evidence["changed_line_exclusions"].([]map[string]string)
	if !ok {
		t.Fatalf("stage 62 records %d excluded line(s) and no reason for any "+
			"of them, while its verdict calls all of them process-boundary "+
			"lines: %v", len(excluded), excluded)
	}
	if len(reasons) != len(excluded) {
		t.Fatalf("%d excluded line(s) but %d carry a reason; an exclusion "+
			"without a provenance is the untyped set again",
			len(excluded), len(reasons))
	}
	distinct := map[string]int{}
	for _, entry := range reasons {
		if entry["location"] == "" || entry["reason"] == "" {
			t.Fatalf("an exclusion carries no location or no reason: %v", entry)
		}
		distinct[entry["reason"]]++
	}
	if distinct[changedLineExclusionUnclassified] > 0 {
		t.Errorf("%d excluded line(s) could not be classified; the "+
			"classification and linesNoTestCanExecute have drifted apart",
			distinct[changedLineExclusionUnclassified])
	}
	if len(distinct) < 2 {
		t.Fatalf("this fixture excludes main's body AND a process-terminating "+
			"branch, and the stage reports one reason for both: %v", distinct)
	}
	if distinct[changedLineExclusionMainBody] == 0 {
		t.Errorf("main's body is excluded and nothing says so: %v", distinct)
	}
	if distinct[changedLineExclusionProcessTerminating] == 0 {
		t.Errorf("a process-terminating branch is excluded and nothing says "+
			"so: %v", distinct)
	}
}

// TestPIPE163j_ChangedLineCoverageReportsRawAndAdjusted is the other half of
// the same audit finding: one percentage, taken after the exclusions are
// removed from the denominator, is the only number the stage reports.
//
// An adjusted percentage is the right number to gate on, and it is the wrong
// number to be told alone -- it moves when the exclusion set grows, and a
// reader watching it cannot see that happen. Both are recorded so the gap
// between them is visible.
func TestPIPE163j_ChangedLineCoverageReportsRawAndAdjusted(t *testing.T) {
	worktree, attribution := pipe163jExclusionFixture(t)

	outcome := checkChangedLineCoverage(t.Context(), worktree, attribution)
	if !outcome.Held {
		t.Fatalf("the fixture is meant to reach the held verdict: %s", outcome.Detail)
	}
	adjusted, ok := outcome.Evidence["changed_line_coverage_percent"].(float64)
	if !ok {
		t.Fatalf("no adjusted percentage was recorded: %#v",
			outcome.Evidence["changed_line_coverage_percent"])
	}
	raw, ok := outcome.Evidence["changed_line_coverage_percent_raw"].(float64)
	if !ok {
		t.Fatalf("stage 62 reports %.1f%% over a denominator its exclusions "+
			"shrank, and records no percentage over the unadjusted one", adjusted)
	}
	if raw > adjusted {
		t.Fatalf("the raw percentage (%.1f) exceeds the adjusted one (%.1f); "+
			"excluding lines can only shrink the denominator", raw, adjusted)
	}
	if raw >= adjusted {
		t.Fatalf("this fixture excludes lines, so the two percentages must "+
			"differ: raw=%.1f adjusted=%.1f", raw, adjusted)
	}
}

// TestPIPE163j_APISurfaceDoesNotClaimAComparisonItDidNotMake is stage 63's
// sharpest defect.
//
// JudgeAPISurfaceUnbroken is careful: for a greenfield scope it returns
// Compared false, refusing to report an empty diff as a pass, and it says so
// in its own doc comment. checkAPISurface then discards that distinction and
// reports "broke no export the base revision carried" either way, with
// Compared sitting in the evidence where the sentence contradicts it.
//
// It matters because greenfield is also the SILENT DEGRADATION path: when
// the worktree binding carries no base revision, or `git ls-tree` fails,
// apiSurfaceStageOutcome falls back to greenfield without an error. A run
// whose base revision could not be read at all is currently told that it
// broke no export the base revision carried.
func TestPIPE163j_APISurfaceDoesNotClaimAComparisonItDidNotMake(t *testing.T) {
	files := apiSurfaceUsedPair()
	outcome := checkAPISurface(apiSurfaceInput{
		Candidate: files, Scope: pipeline.APISurfaceScopeGreenfield,
	}, true)

	if !outcome.Held {
		t.Fatalf("a greenfield surface with nothing unused must still hold: %s",
			outcome.Detail)
	}
	if outcome.Evidence["compared"] != false {
		t.Fatalf("the fixture is meant to reach the uncompared path: %#v",
			outcome.Evidence["compared"])
	}
	if strings.Contains(outcome.Detail, "broke no export") {
		t.Fatalf("no base-revision surface was compared and the verdict "+
			"claims none was broken: %q", outcome.Detail)
	}
	if !strings.Contains(outcome.Detail, "unused") {
		t.Errorf("the verdict drops the claim it IS entitled to make: %q",
			outcome.Detail)
	}
}

// TestPIPE163j_APISurfaceStillClaimsTheComparisonItDidMake is the guard on
// the test above: the fix must not cost the stage its real claim.
func TestPIPE163j_APISurfaceStillClaimsTheComparisonItDidMake(t *testing.T) {
	files := apiSurfaceUsedPair()
	outcome := checkAPISurface(apiSurfaceInput{
		Base: files, Candidate: files, Scope: pipeline.APISurfaceScopeExistingCode,
	}, true)

	if !outcome.Held {
		t.Fatalf("an unbroken existing-code surface must hold: %s", outcome.Detail)
	}
	if outcome.Evidence["compared"] != true {
		t.Fatalf("the fixture is meant to reach the compared path: %#v",
			outcome.Evidence["compared"])
	}
	if !strings.Contains(outcome.Detail, "broke no export") {
		t.Errorf("a real comparison must still say what it established: %q",
			outcome.Detail)
	}
}

// TestPIPE163j_CompatibilityNamesWhichOfItsThreeRulesHadNoPopulation is
// stage 64's aggregate-green defect.
//
// PIPE-041 states three separable claims: the wire field surface, the legacy
// read, and the migration's two directions. deriveCompatibilityDeclaration
// derives the first and structurally cannot derive the other two -- it
// builds FieldSurface entries and nothing else -- so ValidateCompatibility's
// legacy-read loop and its migration-direction check never execute on a real
// run. The verdict said "the declared compatibility validated" and put
// legacy_read_count: 0 beside it, which reads as a count that was taken.
// This is the same lesson stage 59 already recorded about its own threat
// model: an underived population is not a population examined and found
// empty.
func TestPIPE163j_CompatibilityNamesWhichOfItsThreeRulesHadNoPopulation(t *testing.T) {
	fieldsOnly := pipeline.CompatibilityDeclaration{
		FieldSurface: []pipeline.FieldSurfaceEntry{
			{Message: "Run", Field: "id", PreviousNumber: 1, CurrentNumber: 1},
		},
	}

	outcome := checkCompatibility(fieldsOnly, true)
	if !outcome.Held {
		t.Fatalf("a valid field-only declaration must hold: %s", outcome.Detail)
	}
	if !strings.Contains(outcome.Detail, "legacy") {
		t.Errorf("the verdict does not say the legacy-read rule had nothing "+
			"to check: %q", outcome.Detail)
	}
	if !strings.Contains(outcome.Detail, "migration") {
		t.Errorf("the verdict does not say the migration-direction rule had "+
			"nothing to check: %q", outcome.Detail)
	}
	// PIPE-164: what this round wrote as rules_without_a_population is now
	// StageClaims.Unmeasured, flattened to the envelope's canonical
	// claims_unmeasured. A legitimate writer-local rename -- the key had no
	// cross-run durable reader (pipeline.AdoptedKeyReader returns empty for
	// it) -- so the pin follows the key rather than holding the old spelling.
	unchecked, ok := outcome.Evidence[pipeline.KeyClaimsUnmeasured].([]string)
	if !ok || len(unchecked) != 2 {
		t.Fatalf("the two rules that never ran are not named in the "+
			"evidence: %#v", outcome.Evidence[pipeline.KeyClaimsUnmeasured])
	}
}

// TestPIPE163j_CompatibilityWithEveryRulePopulatedSaysSo guards the fix: a
// declaration that DOES carry all three must not be described as if two of
// them were missing.
func TestPIPE163j_CompatibilityWithEveryRulePopulatedSaysSo(t *testing.T) {
	full := pipeline.CompatibilityDeclaration{
		FieldSurface: []pipeline.FieldSurfaceEntry{
			{Message: "Run", Field: "id", PreviousNumber: 1, CurrentNumber: 1},
		},
		LegacyReads: []pipeline.LegacyReadEntry{
			{Column: "evidence_level", Legacy: true,
				Resolved: "unknown", Unknown: "unknown", Strongest: "proven"},
		},
		MigrationDirection: pipeline.MigrationDirectionEvidence{
			Forward: "PIPE-045a: prior rows still read by name",
			Reverse: "backup/restore, not a down script",
		},
	}

	outcome := checkCompatibility(full, true)
	if !outcome.Held {
		t.Fatalf("a fully populated valid declaration must hold: %s", outcome.Detail)
	}
	if unchecked, ok := outcome.Evidence[pipeline.KeyClaimsUnmeasured].([]string); ok &&
		len(unchecked) > 0 {
		t.Fatalf("every rule had a population and %v are reported as having "+
			"none", unchecked)
	}
}

// TestPIPE163j_IndependentReviewVerdictCarriesItsRoundHistory is stage 65's
// computed-evidence-never-read defect.
//
// IndependentReviewResult keeps a per-round record for a stated reason --
// IndependentReviewRound's own doc comment says it exists "so the full
// round-by-round history can be reported as evidence rather than collapsed
// into only the final count". checkIndependentReview then recorded
// len(result.Rounds) and the stop reason, which is exactly the collapse that
// comment refuses.
func TestPIPE163j_IndependentReviewVerdictCarriesItsRoundHistory(t *testing.T) {
	run := func(round int) (pipeline.IndependentReviewRoundResult, error) {
		switch round {
		case 1:
			return pipeline.IndependentReviewRoundResult{StillOpen: 3, Raised: 3}, nil
		case 2:
			return pipeline.IndependentReviewRoundResult{StillOpen: 1, Raised: 1}, nil
		default:
			return pipeline.IndependentReviewRoundResult{StillOpen: 0, Raised: 0}, nil
		}
	}

	outcome := checkIndependentReview(independentReviewer(), run)
	if !outcome.Held {
		t.Fatalf("a review that resolved every finding must hold: %s", outcome.Detail)
	}
	rounds, ok := outcome.Evidence["rounds"].([]map[string]any)
	if !ok {
		t.Fatalf("the round history is computed and discarded; the evidence "+
			"carries only %v", keysOf(outcome.Evidence))
	}
	if len(rounds) != 3 {
		t.Fatalf("three rounds ran and %d are recorded: %v", len(rounds), rounds)
	}
	if rounds[0]["still_open"] != 3 || rounds[0]["raised"] != 3 {
		t.Errorf("round 1's own numbers are not what it reported: %v", rounds[0])
	}
	if outcome.Evidence["findings_raised"] != 4 {
		t.Errorf("four findings were raised across the review and the "+
			"evidence says %#v", outcome.Evidence["findings_raised"])
	}
}

// TestPIPE163j_IndependentReviewDistinguishesNoFindingFromFindingsResolved
// is stage 65's other verdict defect, and the one the campaign's rung 6
// detail is a specimen of.
//
// "every round's findings resolved before the next round began" is emitted
// for a review that raised five blockers and closed them, and for a review
// that raised nothing at all and stopped in round one. Those are the two
// most different things this stage can find, and they produced one sentence.
func TestPIPE163j_IndependentReviewDistinguishesNoFindingFromFindingsResolved(t *testing.T) {
	nothingFound := func(round int) (pipeline.IndependentReviewRoundResult, error) {
		return pipeline.IndependentReviewRoundResult{StillOpen: 0, Raised: 0}, nil
	}
	foundAndClosed := func(round int) (pipeline.IndependentReviewRoundResult, error) {
		if round == 1 {
			return pipeline.IndependentReviewRoundResult{StillOpen: 2, Raised: 2}, nil
		}
		return pipeline.IndependentReviewRoundResult{StillOpen: 0, Raised: 0}, nil
	}

	quiet := checkIndependentReview(independentReviewer(), nothingFound)
	busy := checkIndependentReview(independentReviewer(), foundAndClosed)
	if !quiet.Held || !busy.Held {
		t.Fatalf("both reviews resolve everything: quiet=%v busy=%v",
			quiet.Held, busy.Held)
	}
	if quiet.Detail == busy.Detail {
		t.Fatalf("a review that raised nothing and a review that raised two "+
			"findings and closed them report the same verdict: %q", quiet.Detail)
	}
	if !strings.Contains(quiet.Detail, "no finding") {
		t.Errorf("the quiet review does not say nothing was found: %q", quiet.Detail)
	}
	if !strings.Contains(busy.Detail, "2") {
		t.Errorf("the busy review does not say how much was found: %q", busy.Detail)
	}
}

// TestPIPE163j_AFindingIsResolvedOnTheReviewersOwnWord pins stage 65's
// honest gap rather than closing it.
//
// checks.go already records that "the independent reviewer self-adjudicates
// rather than feeding sendBack". This is the mechanical statement of it:
// RunIndependentReviewRounds decides a review succeeded from the counts the
// round function reports, and there is no parameter through which a
// resolution could be checked by anything other than the actor that produced
// it. The coordinator's own round driver deletes an open finding on the
// reviewer's say-so and records the reviewer's free-text reason nowhere.
//
// Pinning it, not fixing it: a resolution that a second actor must confirm
// is the provenance redesign PIPE-163j was told to leave alone. This test
// fails when the shape changes, which is when the claim in the report needs
// rewriting.
func TestPIPE163j_AFindingIsResolvedOnTheReviewersOwnWord(t *testing.T) {
	// Three findings raised by the round function, then closed by the same
	// round function, reach "every finding is resolved" with nothing else
	// consulted.
	run := func(round int) (pipeline.IndependentReviewRoundResult, error) {
		if round == 1 {
			return pipeline.IndependentReviewRoundResult{StillOpen: 3, Raised: 3}, nil
		}
		return pipeline.IndependentReviewRoundResult{StillOpen: 0, Raised: 0}, nil
	}
	result, err := pipeline.RunIndependentReviewRounds(independentReviewer(), run)
	if err != nil {
		t.Fatalf("running rounds: %v", err)
	}
	if result.Stop != pipeline.IndependentReviewStopAllResolved {
		t.Fatalf("self-resolution did not reach the all-resolved stop: %v",
			result.Stop)
	}

	// The structural half: nothing in the round result can carry a
	// confirmation, and the loop takes no adjudicator.
	roundResult := reflect.TypeOf(pipeline.IndependentReviewRoundResult{})
	if roundResult.NumField() != 2 {
		t.Fatalf("IndependentReviewRoundResult now has %d fields; a round may "+
			"now report something beyond its own counts and this record of "+
			"self-adjudication is stale", roundResult.NumField())
	}
	loop := reflect.TypeOf(pipeline.RunIndependentReviewRounds)
	if loop.NumIn() != 2 {
		t.Fatalf("RunIndependentReviewRounds now takes %d parameters; if one "+
			"of them adjudicates a resolution, this record is stale",
			loop.NumIn())
	}
}

// TestPIPE163j_IndependentReviewCarriesNoIndependenceProvenance pins what
// stage 65's verdict is entitled to say about independence today.
//
// The audit asked for three provenance facts beside the verdict: which model
// reviewed, whether its context was isolated from the implementer's, and a
// digest of the source it read. None exists. IndependentReviewer carries a
// lineage and a basis, both of which are ASSERTED by the struct literal that
// constructs it rather than established about the reviewer that ran -- the
// coordinator builds it with IndependentReviewLineageIndependentCritic
// hard-coded and then escalates through the same ladder the implementer
// used, so "independent-critic" is a name the call site chose, not a fact
// the stage measured.
//
// Recorded, not repaired: PIPE-163j was told to pin today's honest claim and
// leave the redesign. This test fails the moment a provenance field appears,
// which is the signal to rewrite the claim rather than the record.
func TestPIPE163j_IndependentReviewCarriesNoIndependenceProvenance(t *testing.T) {
	reviewer := reflect.TypeOf(pipeline.IndependentReviewer{})
	var names []string
	for _, field := range reflect.VisibleFields(reviewer) {
		names = append(names, field.Name)
	}
	if len(names) != 2 || names[0] != "Lineage" || names[1] != "Basis" {
		t.Fatalf("IndependentReviewer now carries %v; the stage may be able "+
			"to establish independence rather than assert it, and this "+
			"record is stale", names)
	}

	run := func(round int) (pipeline.IndependentReviewRoundResult, error) {
		return pipeline.IndependentReviewRoundResult{}, nil
	}
	outcome := checkIndependentReview(independentReviewer(), run)
	for _, key := range keysOf(outcome.Evidence) {
		lowered := strings.ToLower(key)
		if strings.Contains(lowered, "model") ||
			strings.Contains(lowered, "digest") ||
			strings.Contains(lowered, "isolation") {
			t.Fatalf("stage 65's evidence now carries %q; independence has "+
				"provenance and this record is stale", key)
		}
	}
}

// keysOf names an evidence map's keys, sorted, for a failure message that has
// to say what WAS recorded rather than only what was not.
func keysOf(evidence map[string]any) []string {
	keys := make([]string, 0, len(evidence))
	for key := range evidence {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
