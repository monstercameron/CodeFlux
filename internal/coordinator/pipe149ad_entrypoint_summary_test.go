package coordinator

import (
	"strings"
	"testing"
)

// PIPE-149ad. The entrypoint's plan step says what running the program must
// do, because under a degraded plan nothing else does.

const acceptanceTail = "\n<<<ACCEPTANCE\nexpected:\n201 pending\n>>>\n"

func TestPIPE149ad_TheEntrypointStepCarriesTheAcceptanceDuty(t *testing.T) {
	requirement := "Write a program in the module codeflux.test/workspace. The layout is yours." + acceptanceTail
	for _, file := range []string{"main.go", "cmd/generated/main.go"} {
		summary := writeStepSummary(file, requirement)
		if !strings.Contains(summary, "print the example's expected lines") {
			t.Fatalf("%s: the entrypoint step must state the program's runtime duty, got %q", file, summary)
		}
	}
}

func TestPIPE149ad_NonEntrypointStepsAreUnchanged(t *testing.T) {
	requirement := "Write a program." + acceptanceTail
	for _, file := range []string{"domain/domain.go", "store/store.go", "web/main_helpers.go", "main_test.go"} {
		summary := writeStepSummary(file, requirement)
		if strings.Contains(summary, "expected lines") {
			t.Fatalf("%s: only the entrypoint carries the duty, got %q", file, summary)
		}
	}
}

// A requirement with no acceptance examples adds nothing: the duty is a
// restatement of what the harness judges, and without an example there is
// nothing to restate.
func TestPIPE149ad_NoAcceptanceMeansNoAddition(t *testing.T) {
	summary := writeStepSummary("main.go", "Write a small library helper.")
	if strings.Contains(summary, "expected lines") {
		t.Fatalf("without acceptance examples the step must stay plain, got %q", summary)
	}
}
