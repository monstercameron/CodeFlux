package coordinator

import (
	"os/exec"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// PIPE-163j, the audit tail's interfaces. Stages 61-65 are the last three
// gates to quantify over "what this run changed" and "what the base revision
// carried", and the campaign's two-population defect class (stage 5 versus
// stage 53) is the one to look for at each seam.

// TestPIPE163j_Stage25AndStage62QuantifyOverOneChangedLinePopulation is the
// round's central interface question, answered in the strongest available
// form.
//
// Stages 25 and 62 both quantify over changed lines. They could have agreed
// by two definitions happening to coincide, which is the shape that drifts;
// they agree instead by DELEGATION -- checkChangedLineCoverage calls
// checkFunctionCoverage, so the changed-line population, the coverable
// classification, and the exclusion rules are one definition with one call
// site. This asserts the property that delegation is supposed to buy, over
// the whole population rather than over the verdict alone: every count and
// every named line is identical.
//
// The existing TestPIPE039a_ChangedLineCoverageDelegatesRatherThanRebuilds
// pins Held and Detail. This pins the numbers underneath them, which is
// where a re-implementation would first diverge.
func TestPIPE163j_Stage25AndStage62QuantifyOverOneChangedLinePopulation(t *testing.T) {
	worktree, attribution := pipe163jExclusionFixture(t)

	stage25 := checkFunctionCoverage(t.Context(), worktree, attribution)
	stage62 := checkChangedLineCoverage(t.Context(), worktree, attribution)

	for _, key := range []string{"changed_coverable_lines", "changed_covered_lines"} {
		if stage25.Evidence[key] != stage62.Evidence[key] {
			t.Errorf("the two changed-line stages disagree about %s: "+
				"stage 25 says %v, stage 62 says %v",
				key, stage25.Evidence[key], stage62.Evidence[key])
		}
	}
	for _, key := range []string{
		"uncovered_changed_lines", "unreachable_by_any_test", "unmeasured_changed_files",
	} {
		left, _ := stage25.Evidence[key].([]string)
		right, _ := stage62.Evidence[key].([]string)
		if strings.Join(left, "|") != strings.Join(right, "|") {
			t.Errorf("the two changed-line stages name different lines for "+
				"%s: stage 25 %v, stage 62 %v", key, left, right)
		}
	}
	if stage25.Evidence["changed_line_coverage_percent"] !=
		stage62.Evidence["changed_line_coverage_percent"] {
		t.Errorf("the two stages report different adjusted percentages: %v vs %v",
			stage25.Evidence["changed_line_coverage_percent"],
			stage62.Evidence["changed_line_coverage_percent"])
	}
}

// TestPIPE163j_TheExclusionReasonsPartitionTheDelegatesOwnExclusionSet is
// the anti-drift mechanism for the typed exclusion reasons stage 62 adds.
//
// Those reasons are computed by walking the same source linesNoTestCanExecute
// walks, and two of the three walks are repeated rather than shared -- the
// exemption decision lives inside a function this file does not own. The
// unclassified bucket makes that repetition falsifiable: every location the
// delegate excluded must be attributable to exactly one of the three
// sources, so the moment the exemption set grows a fourth, this fails
// instead of quietly labelling the new lines with an old reason.
func TestPIPE163j_TheExclusionReasonsPartitionTheDelegatesOwnExclusionSet(t *testing.T) {
	worktree, attribution := pipe163jExclusionFixture(t)

	outcome := checkChangedLineCoverage(t.Context(), worktree, attribution)
	excluded, _ := outcome.Evidence["unreachable_by_any_test"].([]string)
	if len(excluded) == 0 {
		t.Fatal("the fixture is meant to exclude lines")
	}
	entries, ok := outcome.Evidence["changed_line_exclusions"].([]map[string]string)
	if !ok {
		t.Fatal("no typed exclusion reasons were recorded")
	}

	// A reason for exactly the delegate's own locations: no line invented,
	// no line dropped.
	classified := map[string]string{}
	for _, entry := range entries {
		if previous, repeated := classified[entry["location"]]; repeated {
			t.Errorf("%s is classified twice (%s, then %s)",
				entry["location"], previous, entry["reason"])
		}
		classified[entry["location"]] = entry["reason"]
	}
	for _, location := range excluded {
		if classified[location] == "" {
			t.Errorf("the delegate excluded %s and nothing says why", location)
		}
		delete(classified, location)
	}
	for location, reason := range classified {
		t.Errorf("%s carries the reason %q and the delegate never excluded it",
			location, reason)
	}
}

// TestPIPE163j_Stage62StaysBlockingWhereStage25IsDemoted records a
// divergence between the two stages that delegation does NOT remove, and
// that a reader of "PIPE-039a delegates by design" would reasonably assume
// away.
//
// One measurement, two severities. Under essential-only refinement stage 25
// is demoted to advisory -- it sits in essentialDeferredStages with the rest
// of the quality gates that refinement deliberately stops asking for -- while
// stage 62 is in neither advisory set and stays a hard gate. So the same
// uncovered changed line stops the run when stage 62 reports it and does not
// when stage 25 does, from the identical evidence.
//
// This is recorded rather than repaired: which gates essential-only defers is
// a decision made deliberately and in writing (advisoryStages' own comment
// says so), and PIPE-163j is not the ticket that revisits it. What the round
// owes is that the asymmetry be visible rather than discovered later from a
// run whose two coverage rows disagreed about whether to stop.
func TestPIPE163j_Stage62StaysBlockingWhereStage25IsDemoted(t *testing.T) {
	if !essentialDeferredStages[pipeline.StagePathCoverage] {
		t.Fatal("stage 25 is no longer deferred under essential-only " +
			"refinement; this record of the asymmetry is stale")
	}
	if essentialDeferredStages[pipeline.StageChangedLineCoverage] {
		t.Fatal("stage 62 is now deferred too; the two coverage stages agree " +
			"on severity and this record is stale")
	}
	if advisoryStages[pipeline.StageChangedLineCoverage] {
		t.Fatal("stage 62 is now unconditionally advisory; a gate that " +
			"delegates to a hard measurement no longer stops the run")
	}
}

// TestPIPE163j_TheAuditTailGatesAreAllBlocking is the precondition the
// campaign's own defect taxonomy requires be checked FIRST, recorded here so
// the next round does not have to rediscover it.
//
// "A bare runtime skip fails the evidence bundle closed" is a defect only on
// a stage whose verdict can stop a run. One lane's fix on an advisory stage
// was correctly refused by that stage's guarding test and fully reverted.
// None of 61-65 is advisory, unconditionally or under essential-only
// refinement, so every skip in this round's five stages is load-bearing.
func TestPIPE163j_TheAuditTailGatesAreAllBlocking(t *testing.T) {
	for _, stage := range []pipeline.Number{
		pipeline.StageRegression,
		pipeline.StageChangedLineCoverage,
		pipeline.StageAPISurface,
		pipeline.StageCompatibility,
		pipeline.StageIndependentReview,
	} {
		if advisoryStages[stage] {
			t.Errorf("stage %d is now advisory; its skips no longer fail the "+
				"bundle closed and this round's defect classifications need "+
				"re-reading", stage)
		}
		if essentialDeferredStages[stage] {
			t.Errorf("stage %d is now deferred under essential-only "+
				"refinement; the same re-reading applies", stage)
		}
	}
}

// TestPIPE163j_StageSixtyFourReadsHEADWhereStageSixtyThreeReadsTheBaseRevision
// is the two-population defect, found across stages 63 and 64.
//
// Both stages answer "what did the previous version carry". Stage 63 asks
// the worktree binding for the task's BASE REVISION and reads the surface
// out of it. Stage 64's derivation asks git for `HEAD:<file>` instead, and
// HEAD is not the base revision once the run has committed its own work --
// it is the run's own produced revision. The comparison then runs the
// produced tree against itself, every field matches, and the stage holds
// having compared nothing.
//
// It is worse than an ordinary divergence because the two states are
// indistinguishable from the verdict: on a run that has not committed, HEAD
// and the base revision coincide and the stage is correct; on a run that has
// committed, it is vacuous. Stage 61's own committed-revision comparison is
// the flow's reason for a run to be in the second state.
//
// The fixture below is the sharp case: a wire field is RENAMED and the
// rename is committed. A comparison against the base revision reports the
// removal -- that is exactly RemovedFieldError's job. A comparison against
// HEAD, once the run has committed, is the new surface against itself and
// reports a purely additive change.
//
// Repaired in the closeout round: deriveCompatibilityDeclaration takes the
// base revision, defaulting to HEAD only when none is supplied, and the call
// site passes the task's own. This asserts the repaired behaviour.
func TestPIPE163j_StageSixtyFourReadsHEADWhereStageSixtyThreeReadsTheBaseRevision(t *testing.T) {
	base := map[string]string{
		"wire.go": "package wire\n\n" +
			"type Run struct {\n" +
			"\tIdentifier string `json:\"identifier\"`\n" +
			"}\n",
	}
	worktree, baseRevision := newAttributionFixture(t, base)

	// The run renames the wire field and COMMITS, which is the state stage
	// 61's committed-revision comparison requires and the state that makes
	// HEAD the run's own work rather than the base.
	writeAttributionFile(t, worktree, "wire.go",
		"package wire\n\n"+
			"type Run struct {\n"+
			"\tIdentifier string `json:\"run_identifier\"`\n"+
			"}\n", true)

	head := headRevisionOf(t, worktree)
	if head == baseRevision {
		t.Fatal("the fixture is meant to advance HEAD past the base revision")
	}

	// The base revision genuinely carried the old wire name, so a comparison
	// against it has a removal to find.
	baseFields, err := wireFieldsInSource([]byte(base["wire.go"]))
	if err != nil {
		t.Fatalf("parsing the base revision's wire fields: %v", err)
	}
	carried := false
	for _, field := range baseFields {
		if field.Name == "identifier" {
			carried = true
		}
	}
	if !carried {
		t.Fatal("the fixture's base revision does not carry the field it is " +
			"meant to lose")
	}

	// Against HEAD -- the run's own commit -- the rename is invisible.
	againstHead, derivedHead := deriveCompatibilityDeclaration(worktree, "")
	if !derivedHead {
		t.Fatal("the derivation was expected to succeed on a readable tree")
	}
	removalAgainstHead := false
	for _, entry := range againstHead.FieldSurface {
		if entry.Field == "identifier" && entry.CurrentNumber == 0 {
			removalAgainstHead = true
		}
	}
	if removalAgainstHead {
		t.Error("comparing a committed run against HEAD found a removal; " +
			"HEAD is the run's own work, so there was nothing to find")
	}

	// Against the task's base revision, the removal is there to be found.
	declaration, derived := deriveCompatibilityDeclaration(worktree, baseRevision)
	if !derived {
		t.Fatal("the derivation was expected to succeed on a readable tree")
	}
	removal := false
	for _, entry := range declaration.FieldSurface {
		if entry.Field == "identifier" && entry.CurrentNumber == 0 {
			removal = true
		}
	}
	if !removal {
		t.Fatal("a committed wire rename is a removal against the base " +
			"revision, and stage 64 did not report one")
	}

	// And the consequence at the verdict: the stage refuses the wire break.
	outcome := checkCompatibility(declaration, derived)
	if outcome.Held {
		t.Fatalf("stage 64 holds over a committed wire break: %s", outcome.Detail)
	}
}

// headRevisionOf resolves a fixture worktree's HEAD.
func headRevisionOf(t *testing.T, worktree string) string {
	t.Helper()
	command := exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD")
	command.Dir = worktree
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git rev-parse HEAD: %v\n%s", err, output)
	}
	return strings.TrimSpace(string(output))
}

// TestPIPE163j_TheAPISurfaceMinimalityClaimIsScopedToTheRun is the repaired
// form of this lane's two-populations pin (closed in the closeout round).
//
// The stage makes two claims and scoped them differently. The UNBROKEN claim
// is base-versus-candidate, properly scoped to a comparison. The MINIMAL
// claim -- nothing exported is referenced from nowhere -- was computed over
// every Go file in the module, with no reference to what this run produced,
// so a symbol the run never opened was named as the reason it failed. That is
// the defect PIPE-115 removed from the coverage gate, and it was sharp enough
// that a run changing NOTHING failed for a pre-existing unused export.
//
// The repair scopes the RESULT and never the input: ComputeUnusedExports
// still sees every file, because a symbol is unused only when nothing
// anywhere references it, and hiding the unchanged files would make every
// cross-package caller invisible. What is narrowed is which unused symbols
// this run may be failed for.
func TestPIPE163j_TheAPISurfaceMinimalityClaimIsScopedToTheRun(t *testing.T) {
	// One file, one exported symbol nothing references. Base and candidate
	// are the same value: this run changed nothing at all.
	unchanged := []pipeline.APISurfaceFile{
		{Package: "example.com/a", Path: "a.go", Content: apiSurfaceFileA},
	}

	// Attribution established a changed set that does NOT include the file
	// declaring the unused symbol: the run is no longer answerable for it.
	scoped := checkAPISurface(apiSurfaceInput{
		Base: unchanged, Candidate: unchanged,
		Scope:   pipeline.APISurfaceScopeExistingCode,
		Changed: []pipeline.APISurfaceFile{},
	}, true)
	_ = scoped

	elsewhere := []pipeline.APISurfaceFile{
		{Package: "example.com/b", Path: "b.go", Content: "package b\n"},
	}
	narrowed := checkAPISurface(apiSurfaceInput{
		Base: unchanged, Candidate: unchanged,
		Scope:   pipeline.APISurfaceScopeExistingCode,
		Changed: elsewhere,
	}, true)
	if !narrowed.Held {
		t.Fatalf("stage 63 still fails a run for an unused export in a file "+
			"it never touched: %s", narrowed.Detail)
	}

	// And the honest default: attribution that established nothing leaves the
	// claim unscoped rather than silently narrowing it to nothing.
	unscoped := checkAPISurface(apiSurfaceInput{
		Base: unchanged, Candidate: unchanged,
		Scope: pipeline.APISurfaceScopeExistingCode,
	}, true)
	if unscoped.Held {
		t.Fatal("with no changed set established, the minimality claim must " +
			"examine everything rather than nothing")
	}
	if !strings.Contains(unscoped.Detail, "referenced from nowhere") {
		t.Fatalf("the failure is not the minimality claim: %q", unscoped.Detail)
	}
	if names, _ := unscoped.Evidence["unused"].([]string); len(names) == 0 {
		t.Fatal("the failure names no symbol")
	}
	if scope, _ := unscoped.Evidence["minimality_scope"].(string); !strings.Contains(
		scope, "whole module") {
		t.Errorf("the unscoped verdict does not say it was unscoped: %q", scope)
	}
}

func TestPIPE163j_TheAuditTailSkipsMustStayBareBecauseTheyAreNotEmptyPopulations(t *testing.T) {
	worktree, _ := newAttributionFixture(t, map[string]string{})
	unadvanced := checkRegressionWithRunner(t.Context(), worktree, "",
		pipeline.PreChangeSuiteResult{}, directVerificationStageRunner)

	for _, skip := range []struct {
		stage   string
		outcome stageOutcome
	}{
		{"61 (no base captured)", unadvanced},
		{"63 (surface not captured)", checkAPISurface(apiSurfaceInput{}, false)},
		{"64 (declaration not derived)",
			checkCompatibility(pipeline.CompatibilityDeclaration{}, false)},
		{"65 (no round runner)", checkIndependentReview(independentReviewer(), nil)},
	} {
		if !skip.outcome.Skipped {
			t.Fatalf("stage %s no longer skips here: %+v", skip.stage, skip.outcome)
		}
		if authority := skip.outcome.Evidence["skip_authority"]; authority != nil {
			t.Errorf("stage %s now claims skip authority %q for a skip that "+
				"means nothing looked; the evidence bundle must keep failing "+
				"closed on it", skip.stage, authority)
		}
	}
}

// TestPIPE164c_MigratedPerformersRoundTripThroughTheEnvelope is wave 164c's
// own conformance pin, over the performers this wave migrated.
//
// The envelope's contract is that Flatten and ParseStageEvidence are
// inverses: a performer's evidence must parse back into StageEvidence without
// losing a key, because the parser's real job is reading rows written before
// the envelope existed. A performer that builds its evidence by hand beside
// the constructors is exactly what breaks that, and it breaks silently -- the
// row still writes, it just stops being classifiable.
//
// The registry in pipe164a_* is maintained centrally and this does not
// duplicate it; this pins the five verdicts THIS lane migrated, driven
// through their real performers rather than over a literal map.
func TestPIPE164c_MigratedPerformersRoundTripThroughTheEnvelope(t *testing.T) {
	files := apiSurfaceUsedPair()
	run := func(round int) (pipeline.IndependentReviewRoundResult, error) {
		if round == 1 {
			return pipeline.IndependentReviewRoundResult{StillOpen: 1, Raised: 1}, nil
		}
		return pipeline.IndependentReviewRoundResult{StillOpen: 0, Raised: 0}, nil
	}

	for _, performer := range []struct {
		name    string
		outcome stageOutcome
	}{
		{"checkAPISurface/greenfield", checkAPISurface(apiSurfaceInput{
			Candidate: files, Scope: pipeline.APISurfaceScopeGreenfield}, true)},
		{"checkAPISurface/compared", checkAPISurface(apiSurfaceInput{
			Base: files, Candidate: files,
			Scope: pipeline.APISurfaceScopeExistingCode}, true)},
		{"checkAPISurface/undeclared", checkAPISurface(apiSurfaceInput{}, false)},
		{"checkCompatibility/held", checkCompatibility(
			pipeline.CompatibilityDeclaration{
				FieldSurface: []pipeline.FieldSurfaceEntry{
					{Message: "Run", Field: "id", PreviousNumber: 1, CurrentNumber: 1},
				}}, true)},
		{"checkIndependentReview/held", checkIndependentReview(
			independentReviewer(), run)},
		{"checkIndependentReview/undriven", checkIndependentReview(
			independentReviewer(), nil)},
	} {
		t.Run(performer.name, func(t *testing.T) {
			parsed, violations := pipeline.ParseStageEvidence(performer.outcome.Evidence)
			for _, violation := range violations {
				t.Errorf("writes %q, breaking %q: %s",
					violation.Key, violation.Rule, violation.Detail)
			}
			for _, problem := range parsed.Valid() {
				t.Errorf("the parsed envelope is not structurally sound: %s", problem)
			}
			reflattened := parsed.Flatten()
			if len(reflattened) != len(performer.outcome.Evidence) {
				t.Fatalf("round trip changed the key set: %d keys in, %d out "+
					"(in=%v out=%v)", len(performer.outcome.Evidence),
					len(reflattened), keysOf(performer.outcome.Evidence),
					keysOf(reflattened))
			}
			for key := range performer.outcome.Evidence {
				if _, survived := reflattened[key]; !survived {
					t.Errorf("round trip dropped %q", key)
				}
			}
		})
	}
}

// TestPIPE164c_TheAuditTailSkipsSurviveTheMigrationStillBare is the
// migration's own guard on the decision the last round recorded.
//
// The envelope makes a skip authority one field away, which is precisely why
// this is worth re-asserting after the migration rather than trusting the
// earlier pin: writing pipeline.NewEmptyPopulationSkip instead of an Extra
// map is a one-line change that would silently convert four unwired gates
// into vacuously-satisfied ones. The 163o decision owns whether a third
// authority should exist; until then these stay bare.
func TestPIPE164c_TheAuditTailSkipsSurviveTheMigrationStillBare(t *testing.T) {
	worktree, _ := newAttributionFixture(t, map[string]string{})
	for _, skip := range []struct {
		stage   string
		outcome stageOutcome
	}{
		{"61", checkRegressionWithRunner(t.Context(), worktree, "",
			pipeline.PreChangeSuiteResult{}, directVerificationStageRunner)},
		{"63", checkAPISurface(apiSurfaceInput{}, false)},
		{"64", checkCompatibility(pipeline.CompatibilityDeclaration{}, false)},
		{"65", checkIndependentReview(independentReviewer(), nil)},
	} {
		parsed, _ := pipeline.ParseStageEvidence(skip.outcome.Evidence)
		if !skip.outcome.Skipped {
			t.Fatalf("stage %s no longer skips here: %+v", skip.stage, skip.outcome)
		}
		if parsed.Skip != nil {
			t.Errorf("stage %s now carries skip authority %q after the "+
				"envelope migration; an unwired gate has been laundered into "+
				"an accepted decline", skip.stage, parsed.Skip.Authority)
		}
	}
}

// TestPIPE164c_TheMoleculePropertySatisfiedCollisionIsFixed pins lane D's
// finding closed.
//
// checkMoleculePropertyTests wrote "satisfied" as a per-molecule LIST while
// the evidence bundle (agent_stage_delivery.go, skip_audit.go) writes
// "satisfied" as an integer stage count. A reader joining the two joined
// names to a number. pipeline.AdoptedKeyReader returns empty for "satisfied"
// -- no cross-run durable reader pins the molecule-side spelling -- so the
// writer-local side renamed, which is the rename rule working as designed.
func TestPIPE164c_TheMoleculePropertySatisfiedCollisionIsFixed(t *testing.T) {
	if reader := pipeline.AdoptedKeyReader("satisfied"); reader != "" {
		t.Fatalf("\"satisfied\" is now adopted by %q, so the molecule-side "+
			"rename was not the writer-local case and this needs revisiting",
			reader)
	}
	worktree := auditReviewProgramFixture(t)
	outcome := checkMoleculePropertyTests(worktree)
	if _, collided := outcome.Evidence["satisfied"]; collided {
		t.Error("checkMoleculePropertyTests still writes the colliding " +
			"\"satisfied\" key")
	}
	for _, violation := range pipeline.CheckVocabulary(outcome.Evidence) {
		t.Errorf("still writes %q, breaking %q: %s",
			violation.Key, violation.Rule, violation.Detail)
	}
}
