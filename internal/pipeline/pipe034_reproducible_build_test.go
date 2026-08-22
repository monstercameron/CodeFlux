package pipeline

import (
	"strings"
	"testing"
)

// TestPIPE034_ReproducibleBuildStageIsInTheFlow proves the vocabulary got
// wired everywhere a stage has to be: Flow, Checks, Requirements,
// ResourceClasses, and the capture index all agree it exists exactly once,
// at exactly stage 56, following the pattern
// TestPIPE085_DifficultyRatingIsAStageOfTheFlow (pipe085_stage_position_
// test.go) already established for a stage appended additively at the
// numeric end of the flow.
func TestPIPE034_ReproducibleBuildStageIsInTheFlow(t *testing.T) {
	stage, found := StageByName("reproducible-build")
	if !found {
		t.Fatal("no stage named reproducible-build is in Flow")
	}
	if stage.Number != StageReproducibleBuild {
		t.Fatalf("reproducible-build is stage %d, want %d", stage.Number, StageReproducibleBuild)
	}
	if StageReproducibleBuild != 56 {
		t.Fatalf("StageReproducibleBuild = %d, want 56 (the assigned stage number)", StageReproducibleBuild)
	}
	if stage.Gate == "" {
		t.Fatal("reproducible-build states no gate")
	}

	check, bound := CheckFor(StageReproducibleBuild)
	if !bound {
		t.Fatal("reproducible-build has no entry in Checks")
	}
	if check.Performer == "" {
		t.Fatal("reproducible-build's Checks entry names no performer")
	}
	if !check.MaySatisfy {
		t.Fatal("reproducible-build's Checks entry must be allowed to record satisfied")
	}

	requirement, bound := RequirementFor(StageReproducibleBuild)
	if !bound {
		t.Fatal("reproducible-build has no entry in Requirements")
	}
	if len(requirement.Requires) == 0 {
		t.Fatal("reproducible-build declares no requirement; it needs a built artifact to hash")
	}
	for _, dependency := range requirement.Requires {
		if dependency >= StageReproducibleBuild {
			t.Fatalf("reproducible-build requires stage %d, which is not strictly lower-numbered", dependency)
		}
	}

	class, bound := ResourceClassFor(StageReproducibleBuild)
	if !bound {
		t.Fatal("reproducible-build has no entry in ResourceClasses")
	}
	if !class.Valid() {
		t.Fatalf("reproducible-build's resource class %q is not one of the declared classes", class)
	}

	if _, bound := CaptureClassFor(StageReproducibleBuild); !bound {
		t.Fatal("reproducible-build has no entry in the capture index")
	}

	phase, phased := PhaseOf(StageReproducibleBuild)
	if !phased {
		t.Fatal("reproducible-build has no phase attribution")
	}
	if phase != PhaseVerification {
		t.Fatalf("reproducible-build files under phase %q, want %q", phase, PhaseVerification)
	}

	// The four Validate* calls below check the WHOLE table, not just this
	// stage: during this wave, up to eighteen sibling packets are adding
	// their own stages to these same tables concurrently, and a sibling's
	// stage can legitimately land in Flow before its own Checks/Requirements/
	// ResourceClasses entry does. Failing this test on a finding that names
	// a different stage number would make it flaky against work this ticket
	// does not own, so only a finding that names stage 56 or
	// "reproducible-build" is this test's business.
	assertNoFindingNamesThisStage(t, "ValidateChecks", ValidateChecks())
	assertNoFindingNamesThisStage(t, "ValidateRequirements", ValidateRequirements())
	assertNoFindingNamesThisStage(t, "ValidateResourceClasses", ValidateResourceClasses())
	assertNoFindingNamesThisStage(t, "ValidateDescriptors", ValidateDescriptors())
}

func assertNoFindingNamesThisStage(t *testing.T, validator string, findings []string) {
	t.Helper()
	for _, finding := range findings {
		if strings.Contains(finding, "reproducible-build") ||
			strings.Contains(finding, "stage 56") ||
			strings.Contains(finding, "checkReproducibleBuild") {
			t.Fatalf("%s findings involving reproducible-build: %v", validator, finding)
		}
	}
}
