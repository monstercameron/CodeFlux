package coordinator

import (
	"strings"
	"testing"
)

// PIPE-149ab. Three identical planning rejections in a row abandon the
// cascade: an unchanged rejection is a diagnostic the model cannot act on.
// Measured: the resumed rung-151 run of 2026-08-22 spent seventeen paid
// verification-repair turns on one byte-identical rejection.

func TestPIPE149ab_AttemptCountersDoNotDefeatTheComparison(t *testing.T) {
	first := digitFreePlanningRejection(
		`Adaptive planning verification attempt 15 was rejected: added assertion "verify-module-path" outside scheduled authority`)
	second := digitFreePlanningRejection(
		`Adaptive planning verification attempt 16 was rejected: added assertion "verify-module-path" outside scheduled authority`)
	if first != second {
		t.Fatal("the same rejection at two attempt numbers must compare equal")
	}
	different := digitFreePlanningRejection(
		`Adaptive planning verification attempt 17 was rejected: added assertion "verify-store-schema" outside scheduled authority`)
	if first == different {
		t.Fatal("two genuinely different rejections must not collapse into one")
	}
}

func TestPIPE149ab_TheBreakerIsWiredIntoTheRetryBranch(t *testing.T) {
	source := readCoordinatorSource(t, "agent_execution.go")
	// PIPE-151aq widened the breaker to BOTH loop branches: the
	// repair-progress branch used to continue above the streak counter, so
	// a repair loop emitting the same report each round was invisible to it
	// — rung 154 spent eight planning provider turns re-failing one
	// interface validation. Both occurrences are pinned: one inside the
	// repair-progress branch, one inside the retry branch.
	progress := strings.Index(source, "var repairProgress *adaptivePlanningRepairProgressError")
	retry := strings.Index(source, "var retry *adaptivePlanningRetryError")
	first := strings.Index(source, "identicalRetries >= 3")
	if first < 0 {
		t.Fatal("the identical-rejection breaker is gone; an unactionable rejection loops again")
	}
	second := strings.Index(source[first+1:], "identicalRetries >= 3")
	if second < 0 {
		t.Fatal("the breaker must fire in both the repair-progress and retry branches (PIPE-151aq)")
	}
	second += first + 1
	if progress < 0 || retry < 0 || first < progress || second < retry {
		t.Fatal("the breakers must live inside the repair-progress and retry branches respectively")
	}
	if !strings.Contains(source, "cascadeDegradation = diagnostic") {
		t.Fatal("tripping the breaker must degrade the cascade, not end the run")
	}
	// A tripped breaker must count as terminal for the adaptive movement.
	for _, at := range []int{first, second} {
		region := source[at:min(at+900, len(source))]
		if !strings.Contains(region, "diagnostic, true)") {
			t.Fatal("the breaker's attempt death must be recorded as terminal")
		}
	}
}
