package coordinator

import (
	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/pipeline"
)

// implementationRungForUnit is PIPE-018a's per-unit generalisation of
// implementationStartingRung (agent_planning.go).
//
// implementationStartingRung takes one planningRoute computed once, by
// choosePlanningRoute over the run's whole requirement text, and
// agent_execution.go's Run applies that single rung to every step of the
// plan: it builds exactly one ExecutionLoop on exactly one fixed model
// (buildLoop, implementationRung) and calls loop.Run once over the whole
// steps slice. A requirement naming one genuinely hard file and five
// trivial ones scores as hard on every signal choosePlanningRoute reads —
// acceptance-criteria/file/symbol/command counts and
// semanticConstructionDifficulty's phrase matching — because all of them
// are counted over the same blob of text, so the run starts every step,
// easy or hard, on the rung only the hardest unit would have justified.
// That is the defect PIPE-018a names: "select a rung per unit rather than
// per run ... today the run's starting rung comes from the hardest unit."
//
// The fix needs a unit's own text, independent of its siblings', to score
// against — and that text already exists without waiting on the
// difficulty-rating stage PIPE-085-089 owns. attachPlannerFileGuidance
// (agent_planning.go) already narrows each step's SummaryRedacted, behind
// fileResponsibilityMarker, to the specific behaviours that one file alone
// owns; plannedFileResponsibility (planned_layout.go) is the existing
// accessor for it, already used to feed per-file context elsewhere. Running
// that same bounded, per-unit text through choosePlanningRoute — instead of
// the whole requirement — is what stops an easy unit's rung from inheriting
// a hard sibling's score. When a step predates that guidance (an older
// compiled-adaptive-plan step, or a plan the deterministic parser produced
// with no behaviour narrowing), plannedFileResponsibility falls back to the
// step's own first line, which is still that step's own text rather than
// the whole run's.
//
// This is the seam PIPE-089 is waiting on. PIPE-089's own scope is naming
// which units are hard once the rating stage exists; until it does, the
// text-based signal choosePlanningRoute already computes is what scores
// each unit here, narrowed to that unit's own responsibility text rather
// than the run's whole requirement. When the rating stage lands, its
// verdict is the natural per-unit input to fold in here alongside, or in
// place of, the text score — the per-unit call site already exists.
//
// NOT WIRED INTO Run(). Actually assigning a different rung per unit needs
// units built independently — a separate ExecutionLoop (and, when the rung
// differs from the run's floor, a separate execution.escalate(rung) model)
// per unit rather than the one loop.Run call the whole plan shares today.
// That is a materially larger change than this scoring seam, and it lands
// in agent_execution.go, which is mid-edit by another session for the
// duration of this ticket. The two call sites it touches, unchanged here:
//   - buildLoop / implementationRung, around agent_execution.go:820-856,
//     which builds one ExecutionLoop on one implementationStartingRung
//     result for the whole run;
//   - the single loop.Run(ctx, agentloop.LoopInput{...}) call, around
//     agent_execution.go:1446, which hands that one loop the whole steps
//     slice at once.
//
// Wiring this in means replacing that single rung with
// implementationRungsForUnits(execution.settings, steps), building one loop
// per distinct rung the plan needs (escalating with execution.escalate the
// same way implementationModel already does), and running each unit's
// steps against its own loop instead of one loop for all of them.
func implementationRungForUnit(
	settings pipeline.Settings,
	step agentloop.PlanStep,
) string {
	unitText := plannedFileResponsibility(step.SummaryRedacted)
	route := choosePlanningRoute(settings, unitText)
	return implementationStartingRung(settings, route)
}

// implementationRungsForUnits computes implementationRungForUnit across a
// whole plan's steps and returns each one's rung keyed by step ID, so a
// caller can build one model per unit instead of one model for the whole
// run once agent_execution.go is free to take the loop-independence half of
// this wiring (see implementationRungForUnit's doc comment).
func implementationRungsForUnits(
	settings pipeline.Settings,
	steps []agentloop.PlanStep,
) map[string]string {
	rungs := make(map[string]string, len(steps))
	for _, step := range steps {
		rungs[step.ID] = implementationRungForUnit(settings, step)
	}
	return rungs
}
