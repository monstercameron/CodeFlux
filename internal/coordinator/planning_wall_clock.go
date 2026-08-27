package coordinator

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

// The planning wall-clock partition (PIPE-149c).
//
// WHY ROUNDS ARE NOT ENOUGH. planning_budget_firewall.go partitions an
// attempt's ROUNDS between planning and delivery, with a six-round floor for
// planning. That bounds how many times the cascade may dispatch a phase. It
// does not bound how long a dispatch takes, and the two came apart as soon as
// the cascade started working: a high-effort phase generation, an independent
// hostile review, and a canonical repair epoch is minutes of wall clock inside
// ONE round. Six rounds is therefore comfortably satisfiable by a run that has
// already spent an hour.
//
// Every retained rung-151 pass from 2026-08-20 and 2026-08-21 ended the same
// way: a person watching the trace killed it, at 4m30s, 8m48s, 9m02s, 10m47s,
// 13m15s, 14m45s. The operator ceiling was real and it was enforced by hand.
// This makes it a property of the run.
//
// WHAT IT DOES. It bounds the cascade only. Reaching it abandons the adaptive
// frontier unpromoted and lets the requirement planner take the task to
// coding, which is the same degradation PIPE-149b applies to a hard cascade
// failure -- not a run failure, and never a silent one. Coding and
// verification keep the whole reservation the partition already protects for
// them, which is the point: the ceiling exists so that delivery gets time, not
// so that the run gets shorter.
//
// It is off unless configured. A bound nobody set should not start truncating
// runs on upgrade, and every existing test that drives the cascade to
// completion must keep doing so.
const planningWallClockEnvironment = "CODEFLUX_PLANNING_WALL_CLOCK"

// adaptivePlanningWallClockBudget reads the configured ceiling.
//
// An unparseable or non-positive value disables the bound rather than
// refusing the run. This is read once per attempt on the planning path; a typo
// that stopped every run would be a worse failure than a typo that plans
// unbounded, and the disabled state is visible in the same place the enabled
// state would be.
func adaptivePlanningWallClockBudget() time.Duration {
	raw := strings.TrimSpace(os.Getenv(planningWallClockEnvironment))
	if raw == "" {
		return 0
	}
	budget, err := time.ParseDuration(raw)
	if err != nil || budget <= 0 {
		return 0
	}
	return budget
}

// adaptivePlanningWallClockDeadline turns the budget into the instant the
// cascade loop compares against. A zero result means unbounded.
func adaptivePlanningWallClockDeadline(start time.Time) time.Time {
	budget := adaptivePlanningWallClockBudget()
	if budget <= 0 {
		return time.Time{}
	}
	return start.Add(budget)
}

// adaptivePlanningWallClockDiagnostic names the bound rather than saying the
// cascade "timed out", for the same reason admitPlanningRound prints its
// numbers: a run report that cannot say what the ceiling was cannot be argued
// with.
func adaptivePlanningWallClockDiagnostic() string {
	return fmt.Sprintf(
		"Adaptive planning reached its %s wall-clock share of this attempt and was "+
			"abandoned unpromoted, so the reservation for coding and verification "+
			"is spent on delivery rather than on further planning.",
		adaptivePlanningWallClockBudget())
}

// digitFreePlanningRejection normalizes a retry report for the
// identical-rejection circuit breaker (PIPE-149ab). Attempt counters are the
// only part of an unchanged rejection that changes, so digits are removed
// before comparing; everything else is preserved so two genuinely different
// rejections never collapse into one.
func digitFreePlanningRejection(report string) string {
	// PIPE-174n. A lease refusal is one rejection class regardless of WHICH
	// artifact was out of bounds: rung 6's post-seal repair alternated
	// between refusals naming "unit-main" and "unit-main-test", each quoted
	// name held its own count under the identical-rejection breaker, and
	// ten turns were paid for a mutation the host had ruled out on turn
	// one (2026-08-27). Quoted identifiers are collapsed for THIS class
	// only -- for every other rejection a different quoted subject can be
	// genuine progress (one field fixed, the next surfaced).
	if strings.Contains(report, "outside its lease") {
		report = quotedIdentifierPattern.ReplaceAllString(report, `"..."`)
	}
	var builder strings.Builder
	builder.Grow(len(report))
	for _, character := range report {
		if character < '0' || character > '9' {
			builder.WriteRune(character)
		}
	}
	return builder.String()
}

var quotedIdentifierPattern = regexp.MustCompile(`"[^"]*"`)
