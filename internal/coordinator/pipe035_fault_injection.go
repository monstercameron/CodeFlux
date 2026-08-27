package coordinator

import (
	"codeflux.dev/codeflux/internal/pipeline"
)

// checkFaultInjection is stage 57's (fault-injection, PIPE-035) coordinator
// performer.
//
// pipeline.EvaluateFaultInjection is real, directly tested, and pure over a
// caller-supplied pipeline.FaultInjectionReport already assembled from the
// four real scenario probes named in pipeline/pipe035_fault_injection.go's
// own doc comment (full disk and timeout in internal/storage; failing
// dependency in internal/executor; partition unwired per AUDIT-027). This
// wrapper closes the same narrow gap the stage-44/45/46/47/48 wrappers
// above do: the Performer named the pipeline-package decision function
// itself, which does not resolve against internal/coordinator's own
// declarations.
//
// assembled distinguishes a run whose report was actually built from the
// four scenarios from one where nothing has assembled it yet. A zero-value
// FaultInjectionReport is not an honest "no faults" answer the way an empty
// DependencyBudget is -- MissingFaultScenarios would report all four
// required scenarios missing, which is a real failure signal, not an
// absence signal -- so calling EvaluateFaultInjection on an unassembled
// report and reporting the stage failed (rather than skipped) would
// misrepresent "we never checked" as "we checked and it broke".
//
// The call site that assembles a FaultInjectionReport from a real run
// remains Unestablished (PIPE-035's own checks.go entry): agent_execution.go
// is reserved for the single wiring packet and is not touched here.
// Interface (PIPE-163l).
//
// Population: the four required FaultScenarioNames -- full-disk, timeout,
// partition, failing-dependency -- assembled by assembleFaultInjectionReport
// against internal/storage's and internal/executor's real fault points.
// Upstream facts: that assembled report and the explicit assembled flag,
// because a zero-value FaultInjectionReport reads as four MISSING scenarios,
// which is a failure signal rather than an absence signal. Outputs: held
// (every scenario reported its fault and held its own post-condition), broke
// (a missing scenario, or one that reported while leaving state torn), or an
// untyped skip when nothing assembled a report -- correctly unmeasured, not
// an empty population. Evidence (PIPE-164e envelope): population
// fault_scenarios_examined with established_by; claims_measured naming each
// scenario that reached a production boundary and claims_unmeasured naming
// each that reached only a simulated seam; Extra keeps simulated_scenarios.
//
// SIMULATION IS RECORDED, AND IT IS NOT DECISIVE. partition has no wired
// production boundary on this host (AUDIT-027), so it is armed against a fake
// seam whose Check returns the error it was constructed to return, and its
// StateIntact is asserted rather than observed. That reaches
// simulated_scenarios and the detail sentence; it does not reach the state,
// so a report whose scenarios are ALL simulated still records SATISFIED, and
// nothing counts how many reached a production boundary. Today's honest claim
// is pinned in pipe163i_interface_test.go; separating production from
// simulated evidence in the verdict is its own ticket, not this round's.
func checkFaultInjection(report pipeline.FaultInjectionReport, assembled bool) stageOutcome {
	if !assembled {
		// PIPE-164e: an envelope with no Skip. "Nothing assembled a report" is
		// not an empty population and not a profile decline, so it carries
		// NEITHER accepted authority and correctly fails the bundle closed.
		// Giving it one would be inventing authority; what to call this class
		// is PIPE-164f's decision, not this wave's.
		return skippedEnvelope(
			"stage 57's fault-injection report has not been assembled for "+
				"this run yet: nothing has gathered the full-disk, "+
				"timeout, failing-dependency, and partition scenario "+
				"results into a pipeline.FaultInjectionReport, so there is "+
				"nothing pipeline.EvaluateFaultInjection can honestly "+
				"evaluate",
			pipeline.StageEvidence{Extra: map[string]any{
				"reason": "no fault injection report was supplied",
			}})
	}
	state, detail := pipeline.EvaluateFaultInjection(report)

	// PIPE-164e: the simulated/production split, as the claims ledger.
	//
	// PIPE-163i pinned the gap this closes: simulated_scenarios reached the
	// evidence and the detail sentence and never the state, so a report whose
	// scenarios were ALL armed against fake seams recorded SATISFIED and
	// nothing counted how many reached a production boundary. The verdict
	// still does not read this -- separating the two in the STATE is
	// ticketed, not this wave's -- but the count now exists as data on the
	// same axis every other stage discloses on, which is what the eventual
	// fix reads.
	claims := &pipeline.StageClaims{}
	for _, scenario := range report.Scenarios {
		name := string(scenario.Scenario)
		if scenario.Simulated {
			claims.Unmeasured = append(claims.Unmeasured,
				name+": reached only a simulated seam, not a production "+
					"boundary -- "+scenario.Detail)
			continue
		}
		claims.Measured = append(claims.Measured,
			name+": "+scenario.PostCondition)
	}
	envelope := pipeline.StageEvidence{
		Population: &pipeline.StagePopulation{
			Subject: "fault_scenarios", Examined: len(report.Scenarios),
			Derivation: pipeline.DerivationDerived,
			EstablishedBy: "the four required scenarios armed against " +
				"internal/storage's and internal/executor's fault points",
		},
		Claims: claims,
		Extra: map[string]any{
			"simulated_scenarios": report.SimulatedScenarios(),
		},
	}
	if state == pipeline.StateSatisfied {
		return heldEnvelope(detail, envelope)
	}
	return brokeEnvelope(detail, envelope)
}
