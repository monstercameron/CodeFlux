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
func checkFaultInjection(report pipeline.FaultInjectionReport, assembled bool) stageOutcome {
	if !assembled {
		return skippedWith(
			"stage 57's fault-injection report has not been assembled for "+
				"this run yet: nothing has gathered the full-disk, "+
				"timeout, failing-dependency, and partition scenario "+
				"results into a pipeline.FaultInjectionReport, so there is "+
				"nothing pipeline.EvaluateFaultInjection can honestly "+
				"evaluate",
			map[string]any{"reason": "no fault injection report was supplied"})
	}
	state, detail := pipeline.EvaluateFaultInjection(report)
	evidence := map[string]any{
		"simulated_scenarios": report.SimulatedScenarios(),
	}
	if state == pipeline.StateSatisfied {
		return held(detail, evidence)
	}
	return broke(detail, evidence)
}
