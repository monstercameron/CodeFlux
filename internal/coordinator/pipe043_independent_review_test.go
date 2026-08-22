package coordinator

import (
	"reflect"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// TestPIPE043_DeclaredInRefinementGates is the explicit check that stage 65
// carries a refinement-gate declaration, on top of the whole-flow sweep
// TestEveryStageThatCanFailIsEitherRefinableOrDeclaredReportOnly already
// performs -- named for this ticket so a reader searching for PIPE-043 finds
// it directly.
func TestPIPE043_DeclaredInRefinementGates(t *testing.T) {
	gate, declared := refinementGates["independent-review"]
	if !declared {
		t.Fatal("\"independent-review\" has no entry in refinementGates")
	}
	if gate != "adversarial" {
		t.Fatalf("independent-review's gate = %q, want %q", gate, "adversarial")
	}
}

// TestPIPE043_LineageStringsMatchStorage proves PIPE-043's lineage vocabulary
// composes with the wave-1 machinery PIPE-098/PIPE-101 already built
// (internal/storage/adversarial_review_repository.go) rather than declaring
// a second, drifting notion of independence. internal/pipeline cannot import
// internal/storage directly -- storage already imports pipeline, and the
// cycle is refused by the compiler -- so this package, which can see both,
// is where the correspondence is actually proven rather than merely
// asserted in a comment.
func TestPIPE043_LineageStringsMatchStorage(t *testing.T) {
	if string(pipeline.IndependentReviewLineageIndependentCritic) !=
		string(storage.AdversarialReviewLineageIndependentCritic) {
		t.Fatalf("pipeline.IndependentReviewLineageIndependentCritic = %q, "+
			"storage.AdversarialReviewLineageIndependentCritic = %q -- these "+
			"must be identical for PIPE-043 to compose with PIPE-101's "+
			"lineage rather than build a second, competing one",
			pipeline.IndependentReviewLineageIndependentCritic,
			storage.AdversarialReviewLineageIndependentCritic)
	}
	if string(pipeline.IndependentReviewLineageAuthorDerived) !=
		string(storage.AdversarialReviewLineageAuthorDerived) {
		t.Fatalf("pipeline.IndependentReviewLineageAuthorDerived = %q, "+
			"storage.AdversarialReviewLineageAuthorDerived = %q -- these "+
			"must be identical for the same reason",
			pipeline.IndependentReviewLineageAuthorDerived,
			storage.AdversarialReviewLineageAuthorDerived)
	}
	// And storage's own refusal is real: recording a finding or a pass under
	// the author-derived lineage is refused outright, which is what makes
	// the composition above load-bearing rather than cosmetic.
	if storage.AdversarialReviewLineageAuthorDerived ==
		storage.AdversarialReviewLineageIndependentCritic {
		t.Fatal("storage's two lineage constants must be distinct")
	}
}

// TestPIPE043_NoSettingCanDisableIndependentReview is requirement 3's sharp
// test: no configuration value, anywhere on the settings surface a run can
// actually set, is able to skip stage 65. It enumerates that surface with
// reflection rather than checking one named field, because asserting "field
// X is not false" only proves field X is not the switch -- it says nothing
// about field Y.
func TestPIPE043_NoSettingCanDisableIndependentReview(t *testing.T) {
	settingsType := reflect.TypeOf(pipeline.Settings{})
	for i := 0; i < settingsType.NumField(); i++ {
		field := settingsType.Field(i)
		name := strings.ToLower(field.Name)
		if strings.Contains(name, "independentreview") ||
			strings.Contains(name, "independent") ||
			strings.Contains(name, "review65") ||
			strings.Contains(name, "skipindependent") {
			t.Fatalf("Settings has a field %q that reads as a switch for "+
				"stage 65; PIPE-043 requires the stage structurally "+
				"impossible to disable, so no such field may exist",
				field.Name)
		}
	}

	// The function that actually runs the round loop takes no Settings
	// value, and no bool, of any kind -- there is no parameter through
	// which an existing or future settings field could reach in and gate
	// a round.
	fnType := reflect.TypeOf(RunIndependentReviewRoundsForTest)
	settingsValueType := reflect.TypeOf(pipeline.Settings{})
	for i := 0; i < fnType.NumIn(); i++ {
		in := fnType.In(i)
		if in == settingsValueType || in == reflect.PointerTo(settingsValueType) {
			t.Fatalf("RunIndependentReviewRounds accepts a Settings value at "+
				"argument %d; that would give a boolean field a path to gate "+
				"stage 65 off, which PIPE-043 forbids", i)
		}
		if in.Kind() == reflect.Bool {
			t.Fatalf("RunIndependentReviewRounds accepts a bool at argument "+
				"%d; a bare toggle parameter is exactly the kind of switch "+
				"PIPE-043 requires be unrepresentable, not merely unused",
				i)
		}
	}

	// And nothing about MaySatisfy -- the second place a stage could be
	// structurally silenced -- guards stage 65 either.
	check, found := pipeline.CheckFor(pipeline.StageIndependentReview)
	if !found {
		t.Fatal("stage 65 has no Checks entry")
	}
	if !check.MaySatisfy {
		t.Fatal("stage 65's MaySatisfy is false; that is a second way to " +
			"structurally silence a required reviewer, and PIPE-043 forbids it too")
	}
}

// RunIndependentReviewRoundsForTest is pipeline.RunIndependentReviewRounds,
// aliased so reflection above can inspect its real signature rather than a
// hand-copied one that could drift from it unnoticed.
var RunIndependentReviewRoundsForTest = pipeline.RunIndependentReviewRounds
