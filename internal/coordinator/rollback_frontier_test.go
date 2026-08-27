package coordinator

import (
	"strings"
	"testing"
)

func TestRollbackResumesTheSurvivingFrontierNotTheVanishedRegression(t *testing.T) {
	best := outstanding{
		gate: "path-coverage", instruction: "cover main.go:245",
	}
	gate, instruction, because := resumeAfterRejectedRefinement(
		best, true, `tests printed an extra "PASS" line`,
		"\ncheckpoint restored", "integration-tests", "fix tests", "tests failed")
	if gate != "path-coverage" {
		t.Fatalf("gate = %q", gate)
	}
	// "regression is gone" was deliberately removed from the instruction:
	// discard_refinement.go's own comment records that phrase inviting the
	// same approach again (rung 145, attempts 11-14 cycling), and the text
	// now carries the negative evidence -- the code is gone, what it
	// ESTABLISHED is not.
	for _, wanted := range []string{
		"extra", "checkpoint restored", "That code is gone",
		"do not repair the regression itself", "cover main.go:245",
	} {
		if !strings.Contains(instruction, wanted) {
			t.Errorf("instruction omitted %q: %s", wanted, instruction)
		}
	}
	if !strings.Contains(because, "verified checkpoint") {
		t.Fatalf("routing rationale = %q", because)
	}
}

func TestRollbackRoutesACombinedRestoredFrontierAsCombinedWork(t *testing.T) {
	best := outstanding{
		gate:                  "path-coverage",
		instruction:           "fix failure handling and cover main.go:245",
		blockingCategories:    2,
		blockingCategoryNames: []string{"failure-handling", "path-coverage"},
	}
	gate, _, _ := resumeAfterRejectedRefinement(
		best, true, "candidate reopened adversarial behavior", "\ncheckpoint restored",
		"adversarial", "fix hostile input", "hostile input failed")
	if gate != "deterministic-refinement" {
		t.Fatalf("combined restored frontier gate = %q, want deterministic-refinement", gate)
	}
}

func TestRollbackWithoutCheckpointKeepsTheConcreteFailureActive(t *testing.T) {
	gate, instruction, because := resumeAfterRejectedRefinement(
		outstanding{}, false, "compile regression", "", "assembly",
		"fix compile regression", "it did not compile")
	if gate != "assembly" || instruction != "fix compile regression" ||
		because != "it did not compile" {
		t.Fatalf("fallback = %q, %q, %q", gate, instruction, because)
	}
}
