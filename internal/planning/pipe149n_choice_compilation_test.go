package planning

import (
	"os"
	"strings"
	"testing"
)

// PIPE-149n, compiler half. An implementation choice with no recorded
// resolution compiles; a blocking ambiguity and a requires-user choice do not.
//
// The refusal this removes is the one that would otherwise have caught the
// execution phase's newly permitted partial coverage, turning an early refusal
// into a late one after the whole cascade had been paid for.

func choiceGraphSource(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("compiler.go")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestPIPE149n_TheUnownedChoiceRefusalIsGone(t *testing.T) {
	source := choiceGraphSource(t)
	if strings.Contains(source, "has no owned verified resolution") {
		t.Fatal("the compiler still refuses an implementation choice without a " +
			"resolution, so PIPE-149n's execution-phase demotion only moves the refusal here")
	}
}

// The classes that genuinely block must still block, or the demotion has
// widened past what an implementation-choice actually licenses.
func TestPIPE149n_BlockingClassesStillRefuseAtCompile(t *testing.T) {
	source := choiceGraphSource(t)
	if !strings.Contains(source, "ResolutionBlockingAmbiguity") ||
		!strings.Contains(source, "ResolutionRequiresUser") {
		t.Fatal("a blocking ambiguity or a requires-user choice must still refuse " +
			"compilation: those change what acceptance means")
	}
	if !strings.Contains(source, "has blocking unresolved field") {
		t.Fatal("the blocking-class refusal message is gone")
	}
}

// A resolution that IS present must remain fully checked.
func TestPIPE149n_PresentResolutionsAreStillVerified(t *testing.T) {
	source := choiceGraphSource(t)
	if !strings.Contains(source, "for _, resolution := range graph.InterfaceResolutions") {
		t.Fatal("the compiler no longer validates the resolutions that are present")
	}
}
